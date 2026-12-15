package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

// catalogInventory is what a catalog was found to hold when last refreshed
// (sfg catalog refresh, or after sfg iceberg build): its SFG databases and
// their tables. It is a record, never read to connect: the connection is the
// catalog entry's own fields, and its databases map stays the configuration.
type catalogInventory struct {
	Refreshed time.Time                    `yaml:"refreshed" json:"refreshed"`
	Databases map[string]inventoryDatabase `yaml:"databases,omitempty" json:"databases,omitempty"`
}

// inventoryDatabase is one namespace of SFG schema Schema, named
// Prefix + Schema unless the configuration maps it.
type inventoryDatabase struct {
	Schema   string                    `yaml:"schema" json:"schema"`
	Prefix   string                    `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Location string                    `yaml:"location,omitempty" json:"location,omitempty"`
	Tables   map[string]inventoryTable `yaml:"tables,omitempty" json:"tables,omitempty"`
}

// inventoryTable is one Iceberg table: where it lives, the metadata file an
// engine opens (DuckDB iceberg_scan, pyiceberg StaticTable), and its current
// snapshot.
type inventoryTable struct {
	Location      string    `yaml:"location,omitempty" json:"location,omitempty"`
	Metadata      string    `yaml:"metadata,omitempty" json:"metadata,omitempty"`
	FormatVersion int       `yaml:"format_version,omitempty" json:"format_version,omitempty"`
	SnapshotID    int64     `yaml:"snapshot_id,omitempty" json:"snapshot_id,omitempty"`
	Updated       time.Time `yaml:"updated,omitempty" json:"updated,omitempty"`
	Rows          int64     `yaml:"rows" json:"rows"`
	DataFiles     int64     `yaml:"data_files,omitempty" json:"data_files,omitempty"`
	Bytes         int64     `yaml:"bytes,omitempty" json:"bytes,omitempty"`
	Undeclared    bool      `yaml:"undeclared,omitempty" json:"undeclared,omitempty"` // not a table of Schema
	Error         string    `yaml:"error,omitempty" json:"error,omitempty"`           // it could not be loaded
}

// sfgSchemaOf is the SFG schema namespace ns holds and its prefix: the one
// the configuration maps it to, else the schema it is named after (ns is
// the schema, or ends with it, e.g. dev_gnssa_l0). ok is false for other
// namespaces.
func sfgSchemaOf(entry catalogEntry, ns string) (schema, prefix string, ok bool) {
	if db, ok := entry.Databases[ns]; ok {
		return db.Schema, "", true
	}
	for _, db := range earthscope.SFG.Databases {
		if p, found := strings.CutSuffix(ns, db.Name); found {
			return db.Name, p, true
		}
	}
	return "", "", false
}

// takeInventory reads what the catalog of entry holds, connecting with cfg.
func takeInventory(ctx context.Context, entry catalogEntry, cfg iceberg.Config) (*catalogInventory, error) {
	keep := func(ns string) bool { _, _, ok := sfgSchemaOf(entry, ns); return ok }
	nss, err := iceberg.Inventory(ctx, cfg, keep)
	if err != nil {
		return nil, err
	}
	inv := &catalogInventory{Refreshed: time.Now().UTC().Truncate(time.Second), Databases: map[string]inventoryDatabase{}}
	for _, ns := range nss {
		schema, prefix, _ := sfgSchemaOf(entry, ns.Name)
		def, _ := earthscope.SFG.Database(schema)
		db := inventoryDatabase{Schema: schema, Prefix: prefix, Location: ns.Props["location"], Tables: map[string]inventoryTable{}}
		for _, t := range ns.Tables {
			_, declared := def.Table(t.Name)
			it := inventoryTable{Undeclared: !declared}
			if t.Err != nil {
				it.Error = t.Err.Error()
			} else {
				it.Location, it.Metadata, it.FormatVersion = t.Location, t.MetadataLocation, t.FormatVersion
				it.SnapshotID, it.Updated = t.SnapshotID, t.Updated
				it.Rows, it.DataFiles, it.Bytes = t.Records, t.DataFiles, t.Bytes
			}
			db.Tables[t.Name] = it
		}
		inv.Databases[ns.Name] = db
	}
	return inv, nil
}

// refreshInventory takes the inventory of configured catalog name and
// saves it in the configuration at path. It writes nothing to the catalog.
func refreshInventory(ctx context.Context, path, name string) (*catalogInventory, error) {
	file, err := loadCatalogFile(path, false)
	if err != nil {
		return nil, err
	}
	entry, ok := file.Catalogs[name]
	if !ok {
		return nil, fmt.Errorf("catalog %q not found", name)
	}
	cfg, err := entry.config(name, filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	inv, err := takeInventory(ctx, entry, cfg)
	if err != nil {
		return nil, err
	}
	// Re-read, so that a change made meanwhile is kept.
	if file, err = loadCatalogFile(path, false); err != nil {
		return nil, err
	}
	entry, ok = file.Catalogs[name]
	if !ok {
		return nil, fmt.Errorf("catalog %q was removed meanwhile", name)
	}
	entry.Inventory = inv
	file.Catalogs[name] = entry
	return inv, saveCatalogFile(path, file)
}

// printInventory writes one line per table: database, schema, table, rows,
// updated.
func printInventory(w io.Writer, inv *catalogInventory) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DATABASE\tSCHEMA\tTABLE\tROWS\tUPDATED")
	dbs := make([]string, 0, len(inv.Databases))
	for ns := range inv.Databases {
		dbs = append(dbs, ns)
	}
	sort.Strings(dbs)
	for _, ns := range dbs {
		db := inv.Databases[ns]
		if len(db.Tables) == 0 {
			fmt.Fprintf(tw, "%s\t%s\t-\t\t\n", ns, db.Schema)
		}
		names := make([]string, 0, len(db.Tables))
		for t := range db.Tables {
			names = append(names, t)
		}
		sort.Strings(names)
		for _, t := range names {
			it := db.Tables[t]
			rows, updated := fmt.Sprint(it.Rows), it.Updated.Format(time.RFC3339)
			switch {
			case it.Error != "":
				rows, updated = "error", it.Error
			case it.SnapshotID == 0:
				rows = "empty"
			}
			if it.Undeclared {
				t += " (not SFG)"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", ns, db.Schema, t, rows, updated)
		}
	}
	return tw.Flush()
}

// recordBuild refreshes the inventory of the catalog build used, when it is
// a configured catalog connected to as configured. A failure is logged: the
// build itself succeeded.
func recordBuild(ctx context.Context, path string, cfg iceberg.Config) {
	if path == "" || cfg.Name == "" {
		return
	}
	file, err := loadCatalogFile(path, false)
	if err != nil {
		return
	}
	entry, ok := file.Catalogs[cfg.Name]
	if !ok {
		return
	}
	own, err := entry.config(cfg.Name, filepath.Dir(path))
	if err != nil || !sameWarehouse(own.Warehouse, cfg.Warehouse) {
		return // built with another --warehouse: not this entry's catalog
	}
	if _, err := refreshInventory(ctx, path, cfg.Name); err != nil {
		slog.Warn("catalog inventory not recorded", "catalog", cfg.Name, "config", path, "err", err)
		return
	}
	slog.Info("recorded catalog inventory", "catalog", cfg.Name, "config", path)
}

func init() {
	refresh := &cobra.Command{
		Use:   "refresh [CAT]",
		Short: "Record the databases and tables a catalog holds in the configuration",
		Long: "Connect to catalog CAT (default: the default catalog), list its SFG databases (namespaces named " +
			"after an SFG schema, with any prefix such as dev_, or mapped in its databases) and their tables, " +
			"and record them under the catalog's inventory in the configuration file: each database's schema, " +
			"prefix and location, and each table's location, current metadata file, snapshot, row count and " +
			"last update. It only reads the catalog. sfg iceberg build records the inventory too. " +
			"Cloud credentials come from each cloud's default chain.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			name := file.Default
			if len(args) == 1 {
				name = args[0]
			}
			if name == "" {
				return fmt.Errorf("no default catalog; name one")
			}
			inv, err := refreshInventory(cmd.Context(), path, name)
			if err != nil {
				return err
			}
			return printInventory(cmd.OutOrStdout(), inv)
		},
	}
	catalogCmd.AddCommand(refresh)
	refresh.SilenceUsage = true
}
