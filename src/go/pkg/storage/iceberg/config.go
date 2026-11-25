package iceberg

import (
	"maps"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg/internal/catalog"
)

// CatalogKind is the kind of Iceberg catalog a Config connects to.
type CatalogKind string

const (
	// Local is a warehouse directory on this machine: an SQLite catalog in
	// <Warehouse>/catalog.db and the table data beside it. No server, no
	// credentials; for development, tests and one-off conversions.
	Local = CatalogKind(catalog.Local)
	// Glue is the AWS Glue Data Catalog of the account the AWS default
	// credential chain resolves (env, profile, SSO, instance role), with
	// table data on S3 under Warehouse. A "glue" catalog of the iceberg-go
	// configuration file, if there is one, supplies defaults (its warehouse).
	Glue = CatalogKind(catalog.Glue)
	// Configured is a catalog of the iceberg-go configuration file,
	// .iceberg-go.yaml in $GOICEBERG_HOME or the home directory, which gives
	// its type (rest, glue, sql, hadoop), URI, credential and warehouse.
	// Use it for REST catalogs and anything Local and Glue don't cover.
	Configured = CatalogKind(catalog.Configured)
)

// Config says how to connect to one Iceberg catalog. Build one with
// LocalConfig, GlueConfig or ConfiguredConfig, or from a --catalog flag with
// ParseConfig:
//
//	iceberg.LocalConfig("./warehouse")
//	iceberg.GlueConfig("s3://bucket/sfg").WithRegion("us-east-2")
//	iceberg.ConfiguredConfig("prod-rest") // a catalog of .iceberg-go.yaml
//
// Fields not used by the Kind must be empty (see Validate).
type Config struct {
	Kind CatalogKind

	// Warehouse is where table data lives.
	//   Local: the directory, created if needed (required).
	//   Glue: the S3 prefix new tables are placed under, e.g.
	//     s3://bucket/sfg (required to build; loading reads each table's
	//     own location).
	//   Configured: overrides the configured warehouse; "" keeps it.
	Warehouse string

	// Region is the AWS region of a Glue catalog and its S3 data; "" takes
	// the default chain's (AWS_REGION, the profile). Glue only.
	Region string
	// CatalogID is the AWS account ID owning a Glue catalog; "" is the
	// caller's own account. Glue only.
	CatalogID string

	// Name is the catalog of the iceberg-go configuration file; "" is its
	// default-catalog. Configured only.
	Name string

	// DatabasePrefix is prepended to the name of every database (Iceberg
	// namespace) the catalog reads or builds: with "dev_", the definition's
	// gnssa_l0 lives in the namespace dev_gnssa_l0. It lets development and
	// tests share a Glue account or REST catalog with production without
	// touching its databases. Valid for every Kind; "" is no prefix.
	DatabasePrefix string

	// Props are extra catalog and FileIO properties, applied last so they
	// override everything above, e.g. glue.endpoint or s3.endpoint for a
	// local AWS emulator.
	Props map[string]string
}

// LocalConfig is the Local catalog in warehouse directory dir.
func LocalConfig(dir string) Config { return fromInternal(catalog.LocalConfig(dir)) }

// GlueConfig is the Glue catalog placing new tables under warehouse, an
// S3 prefix such as s3://bucket/sfg ("" to only load).
func GlueConfig(warehouse string) Config { return fromInternal(catalog.GlueConfig(warehouse)) }

// ConfiguredConfig is catalog name of the iceberg-go configuration file
// ("" for its default-catalog).
func ConfiguredConfig(name string) Config { return fromInternal(catalog.ConfiguredConfig(name)) }

// ParseConfig is the Config of a --catalog flag and an optional
// --warehouse: "local" is Local (warehouse required), "glue" is Glue, and
// any other name, or "", is that catalog of the iceberg-go configuration.
// The error is Validate's.
func ParseConfig(name, warehouse string) (Config, error) {
	cfg, err := catalog.ParseConfig(name, warehouse)
	return fromInternal(cfg), err
}

// WithRegion is cfg in AWS region region (Glue).
func (cfg Config) WithRegion(region string) Config { cfg.Region = region; return cfg }

// WithDatabasePrefix is cfg with DatabasePrefix prefix.
func (cfg Config) WithDatabasePrefix(prefix string) Config {
	cfg.DatabasePrefix = prefix
	return cfg
}

// Namespace is the Iceberg namespace of the database named name in the
// catalog cfg connects to: DatabasePrefix + name.
func (cfg Config) Namespace(name string) string { return cfg.internal().Namespace(name) }

// Validate reports a Config that cannot connect: an unknown Kind, a Local
// catalog without a directory, fields of another Kind, or a Configured
// catalog the iceberg-go configuration does not have. It does no I/O.
func (cfg Config) Validate() error { return cfg.internal().Validate() }

// DefaultWarehouse is cfg's Warehouse, or for a Glue or Configured catalog
// without one, the warehouse the iceberg-go configuration gives it ("" if
// none).
func (cfg Config) DefaultWarehouse() string { return cfg.internal().DefaultWarehouse() }

// String describes the catalog for messages: kind[:name][:warehouse].
func (cfg Config) String() string { return cfg.internal().String() }

// internal is cfg as the internal catalog's Config.
func (cfg Config) internal() catalog.Config {
	return catalog.Config{
		Kind:           catalog.Kind(cfg.Kind),
		Warehouse:      cfg.Warehouse,
		Region:         cfg.Region,
		CatalogID:      cfg.CatalogID,
		Name:           cfg.Name,
		DatabasePrefix: cfg.DatabasePrefix,
		Props:          maps.Clone(cfg.Props),
	}
}

// fromInternal is the Config of the internal catalog's c.
func fromInternal(c catalog.Config) Config {
	return Config{
		Kind:           CatalogKind(c.Kind),
		Warehouse:      c.Warehouse,
		Region:         c.Region,
		CatalogID:      c.CatalogID,
		Name:           c.Name,
		DatabasePrefix: c.DatabasePrefix,
		Props:          maps.Clone(c.Props),
	}
}
