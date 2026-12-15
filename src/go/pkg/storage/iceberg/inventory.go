package iceberg

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apache/iceberg-go/table"
)

// NamespaceInfo is one namespace (database) a catalog holds, as Inventory
// found it.
type NamespaceInfo struct {
	Name   string
	Props  map[string]string // the namespace's properties, e.g. location, comment
	Tables []TableInfo       // by name
}

// TableInfo is one Iceberg table of a namespace, as Inventory found it:
// where it lives and its current snapshot.
type TableInfo struct {
	Name             string
	Location         string // the table's base location
	MetadataLocation string // its current metadata file, what an engine opens directly
	FormatVersion    int
	SnapshotID       int64 // 0 with no snapshot
	Updated          time.Time
	Records          int64 // from the snapshot summary; 0 with no snapshot
	DataFiles        int64
	Bytes            int64
	Err              error // the table could not be loaded; the rest is empty
}

// Inventory lists the namespaces of the catalog cfg names that keep
// accepts, each with its Iceberg tables. For Glue with a Warehouse, only
// the namespaces under it are the catalog's (see byWarehouse): one whose
// location (its own, else its first table's) is elsewhere or unknown is
// left out. It only reads: it creates nothing, and a Local warehouse with
// no catalog.db is an error. A table that cannot be loaded is listed with
// its Err.
func Inventory(ctx context.Context, cfg Config, keep func(namespace string) bool) ([]NamespaceInfo, error) {
	if err := cfg.exists(); err != nil {
		return nil, err
	}
	cat, err := cfg.open(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = (&Iceberg{cat: cat}).Close() }()
	ids, err := cat.ListNamespaces(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing databases of %s: %w", cfg, err)
	}
	var out []NamespaceInfo
	for _, id := range ids {
		name := strings.Join(id, ".")
		if !keep(name) {
			continue
		}
		if cfg.Kind == Glue && cfg.Warehouse != "" {
			loc, err := namespaceLocation(ctx, cat, id)
			if err != nil {
				return nil, fmt.Errorf("database %s: %w", name, err)
			}
			if in, err := underWarehouse(loc, cfg.Warehouse); loc == "" || err != nil || !in {
				continue
			}
		}
		ns := NamespaceInfo{Name: name, Props: map[string]string{}}
		if props, err := cat.LoadNamespaceProperties(ctx, id); err == nil {
			for k, v := range props {
				ns.Props[k] = v
			}
		}
		for tid, err := range cat.ListTables(ctx, id) {
			if err != nil {
				return nil, fmt.Errorf("listing tables of %s: %w", name, err)
			}
			ns.Tables = append(ns.Tables, tableInfo(ctx, cat.LoadTable, tid))
		}
		slices.SortFunc(ns.Tables, func(a, b TableInfo) int { return strings.Compare(a.Name, b.Name) })
		out = append(out, ns)
	}
	slices.SortFunc(out, func(a, b NamespaceInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func tableInfo(ctx context.Context, load func(context.Context, table.Identifier) (*table.Table, error), id table.Identifier) TableInfo {
	info := TableInfo{Name: id[len(id)-1]}
	tbl, err := load(ctx, id)
	if err != nil {
		info.Err = err
		return info
	}
	md := tbl.Metadata()
	info.Location, info.MetadataLocation, info.FormatVersion = tbl.Location(), tbl.MetadataLocation(), md.Version()
	info.Updated = time.UnixMilli(md.LastUpdatedMillis()).UTC()
	if snap := tbl.CurrentSnapshot(); snap != nil {
		info.SnapshotID = snap.SnapshotID
		if snap.Summary != nil {
			num := func(k string) int64 { n, _ := strconv.ParseInt(snap.Summary.Properties[k], 10, 64); return n }
			info.Records, info.DataFiles, info.Bytes = num("total-records"), num("total-data-files"), num("total-files-size")
		}
	}
	return info
}
