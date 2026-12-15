package iceberg

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/apache/iceberg-go"
	icecat "github.com/apache/iceberg-go/catalog"
	"github.com/apache/iceberg-go/catalog/glue"
	_ "github.com/apache/iceberg-go/catalog/hadoop"
	_ "github.com/apache/iceberg-go/catalog/rest"
	sqlcat "github.com/apache/iceberg-go/catalog/sql"
	icebergio "github.com/apache/iceberg-go/io"
	_ "github.com/apache/iceberg-go/io/gocloud" // s3://, gs:// and abfs[s]:// table IO
	"github.com/uptrace/bun/driver/sqliteshim"
)

// CatalogKind is the kind of Iceberg catalog a Config connects to.
type CatalogKind string

const (
	// Local is a warehouse directory on this machine: an SQLite catalog in
	// <Warehouse>/catalog.db and the table data beside it. No server, no
	// credentials; for development, tests and one-off conversions.
	Local CatalogKind = "local"
	// Glue is the AWS Glue Data Catalog of the account the AWS default
	// credential chain resolves (env, profile, SSO, instance role), with
	// table data on S3 under Warehouse.
	Glue CatalogKind = "glue"
	REST CatalogKind = "rest"
	SQL  CatalogKind = "sql"
)

// Config says how to connect to one Iceberg catalog. Build one with
// LocalConfig or GlueConfig:
//
//	iceberg.LocalConfig("./warehouse")
//	iceberg.GlueConfig("s3://bucket/sfg").WithRegion("us-east-2")
//
// Fields not used by the Kind must be empty (see Validate).
type Config struct {
	Kind CatalogKind

	// Warehouse is where table data lives.
	//   Local: the directory, created if needed (required).
	//   Glue: the S3 prefix new tables are placed under, e.g.
	//     s3://bucket/sfg (required with Create; without it, each table's
	//     own location is read).
	Warehouse string
	URI       string

	// Region is the AWS region of a Glue catalog and its S3 data; "" takes
	// the default chain's (AWS_REGION, the profile). Glue only.
	Region string
	// CatalogID is the AWS account ID owning a Glue catalog; "" is the
	// caller's own account. Glue only.
	CatalogID string

	// Name identifies a SQL or REST catalog.
	Name string
	// Databases maps a declared SFG schema name to its catalog namespace;
	// a schema not in it lives in the namespace of its own name. Mapping
	// gnssa_l0 to dev_gnssa_l0 lets development and tests share a Glue
	// account or REST catalog with production without touching its
	// databases.
	Databases map[string]Database

	// Props are extra catalog and FileIO properties, applied last so they
	// override everything above, e.g. glue.endpoint or s3.endpoint for a
	// local AWS emulator.
	Props map[string]string
}

// Database identifies the namespace and optional data location for a schema.
type Database struct {
	Namespace string
	Location  string
}

// LocalConfig is the Local catalog in warehouse directory dir.
func LocalConfig(dir string) Config { return Config{Kind: Local, Warehouse: dir} }

// GlueConfig is the Glue catalog placing new tables under warehouse, an
// S3 prefix such as s3://bucket/sfg ("" to only load).
func GlueConfig(warehouse string) Config { return Config{Kind: Glue, Warehouse: warehouse} }

// WithRegion is cfg in AWS region region (Glue).
func (cfg Config) WithRegion(region string) Config { cfg.Region = region; return cfg }

// Namespace is the configured namespace of the schema name, or name itself.
func (cfg Config) Namespace(name string) string {
	if db, ok := cfg.Databases[name]; ok {
		return db.Namespace
	}
	return name
}

// Validate reports a Config that cannot connect: an unknown Kind, a Local
// catalog without a directory, fields of another Kind, or a catalog
// with missing connection details. It does no I/O.
func (cfg Config) Validate() error {
	switch cfg.Kind {
	case Local:
		if cfg.Warehouse == "" {
			return errors.New("a local catalog needs a warehouse directory")
		}
	case Glue:
	case REST, SQL:
		if cfg.URI == "" {
			return fmt.Errorf("%s catalog needs a URI", cfg.Kind)
		}
	default:
		return fmt.Errorf("unknown catalog kind %q: want local, glue, rest or sql", cfg.Kind)
	}
	if cfg.Kind != Glue && (cfg.Region != "" || cfg.CatalogID != "") {
		return fmt.Errorf("%s catalog: Region and CatalogID are for %s", cfg.Kind, Glue)
	}
	if (cfg.Kind == Local || cfg.Kind == Glue) && cfg.URI != "" {
		return fmt.Errorf("%s catalog does not take a URI", cfg.Kind)
	}
	return nil
}

// DefaultWarehouse is cfg's configured warehouse.
func (cfg Config) DefaultWarehouse() string {
	return cfg.Warehouse
}

// String describes the catalog for messages: kind[:name][:warehouse].
func (cfg Config) String() string {
	s := string(cfg.Kind)
	if cfg.Name != "" {
		s += ":" + cfg.Name
	}
	if cfg.Warehouse != "" {
		s += ":" + cfg.Warehouse
	}
	return s
}

// exists reports an error when cfg is a Local warehouse with no catalog.db,
// so that loading does not create one (open would).
func (cfg Config) exists() error {
	if cfg.Kind != Local {
		return nil
	}
	db := filepath.Join(cfg.Warehouse, "catalog.db")
	if _, err := os.Stat(db); err != nil {
		return fmt.Errorf("local warehouse %s: no catalog.db: %w", cfg.Warehouse, err)
	}
	return nil
}

// open connects to the catalog, creating a Local warehouse if needed.
func (cfg Config) open(ctx context.Context) (icecat.Catalog, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	var (
		name  string
		props iceberg.Properties
		err   error
	)
	switch cfg.Kind {
	case Local:
		// The sql catalog keys its rows by catalog name; existing local
		// warehouses and pyiceberg's load_catalog("default", ...) use "default".
		name = "default"
		props, err = localProps(cfg.Warehouse)
		if err != nil {
			return nil, err
		}
	case Glue:
		name = "glue"
		props = glueProps(cfg)
	case REST, SQL:
		name = cfg.Name
		props = iceberg.Properties{"type": string(cfg.Kind), "uri": cfg.URI, "warehouse": cfg.Warehouse}
	}
	maps.Copy(props, cfg.Props)
	// Load's registry also accepts iceberg-go file defaults. Explicitly supply
	// every field it would otherwise inherit so only SFG configuration applies.
	for _, key := range []string{"uri", "credential", "warehouse"} {
		if _, ok := props[key]; !ok {
			props[key] = ""
		}
	}
	cat, err := icecat.Load(ctx, name, props)
	if err != nil {
		return nil, fmt.Errorf("opening catalog %s: %w", cfg, err)
	}
	return cat, nil
}

// localProps are the sql catalog properties of a Local warehouse directory,
// which is created if needed.
func localProps(dir string) (iceberg.Properties, error) {
	warehouse, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(warehouse, 0o755); err != nil {
		return nil, err
	}
	return iceberg.Properties{
		"type":            "sql",
		sqlcat.DriverKey:  sqliteshim.ShimName,
		sqlcat.DialectKey: string(sqlcat.SQLite),
		"uri":             filepath.Join(warehouse, "catalog.db"),
		"warehouse":       "file://" + warehouse,
	}, nil
}

// glueProps are the glue catalog properties of cfg. Credentials come from
// the AWS default chain, or from Props (glue.access-key-id, ...).
func glueProps(cfg Config) iceberg.Properties {
	props := iceberg.Properties{"type": "glue"}
	if cfg.Warehouse != "" {
		props["warehouse"] = cfg.Warehouse
	}
	if cfg.Region != "" {
		props[glue.Region] = cfg.Region
		props[icebergio.S3Region] = cfg.Region
	}
	if cfg.CatalogID != "" {
		props[glue.CatalogIdKey] = cfg.CatalogID
	}
	return props
}
