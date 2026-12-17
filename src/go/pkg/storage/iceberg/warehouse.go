package iceberg

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	icecat "github.com/apache/iceberg-go/catalog"
	"github.com/apache/iceberg-go/table"
)

// A Glue catalog is one per AWS account and region, holding every
// database of every project. What makes a set of its databases one SFG
// catalog is where they live: under the Config's Warehouse, an S3 root such
// as s3://bucket/sfg-dev/. So for Glue with a Warehouse (and no configured
// database mappings), each SFG database is the namespace,
// named after it with any prefix (dev_gnssa_l0), that lies under the root.

// byWarehouse reports whether cfg's databases are found by their location
// under its Warehouse.
func (cfg Config) byWarehouse() bool {
	return cfg.Kind == Glue && cfg.Warehouse != "" && len(cfg.Databases) == 0
}

// namespaceLocation is where namespace id lives: its location property
// (Glue's LocationUri), else the location of its first table; "" if it has
// neither.
func namespaceLocation(ctx context.Context, cat icecat.Catalog, id table.Identifier) (string, error) {
	props, err := cat.LoadNamespaceProperties(ctx, id)
	if err != nil {
		return "", err
	}
	if loc := props.Get("location", ""); loc != "" {
		return loc, nil
	}
	for tid, err := range cat.ListTables(ctx, id) {
		if err != nil {
			return "", err
		}
		tbl, err := cat.LoadTable(ctx, tid)
		if err != nil {
			return "", err
		}
		return tbl.Location(), nil
	}
	return "", nil
}

// underWarehouse reports whether loc lies within warehouse.
func underWarehouse(loc, warehouse string) (bool, error) {
	locs, err := normLocation(loc)
	if err != nil {
		return false, err
	}
	whs, err := normLocation(warehouse)
	if err != nil {
		return false, err
	}
	return under(locs, whs), nil
}

// resolveByWarehouse maps each of the database names to the one namespace
// named after it (name, or a prefix and name) that lies under warehouse. A
// name with no such namespace is left out, so it keeps its own name and is
// created there by a build, unless a namespace of that very name lives
// elsewhere: that is another catalog's, an error. Several is an error.
func resolveByWarehouse(ctx context.Context, cat icecat.Catalog, warehouse string, names []string) (map[string]Database, error) {
	ids, err := cat.ListNamespaces(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("listing databases: %w", err)
	}
	out := map[string]Database{}
	for _, name := range names {
		var found []string
		elsewhere := ""
		for _, id := range ids {
			ns := strings.Join(id, ".")
			if !strings.HasSuffix(ns, name) {
				continue
			}
			loc, err := namespaceLocation(ctx, cat, id)
			if err != nil {
				return nil, fmt.Errorf("database %s: %w", ns, err)
			}
			in := false
			if loc != "" {
				if in, err = underWarehouse(loc, warehouse); err != nil {
					return nil, err
				}
			}
			switch {
			case in:
				found = append(found, ns)
			case ns == name:
				elsewhere = loc
				if elsewhere == "" {
					elsewhere = "no location"
				}
			}
		}
		switch len(found) {
		case 1:
			out[name] = Database{Namespace: found[0]}
		case 0:
			if elsewhere != "" {
				return nil, fmt.Errorf("no %s database lies under the warehouse %s, and database %s is another catalog's (%s): "+
					"name this catalog's databases under databases: in the SFG configuration, e.g. dev_%[1]s", name, warehouse, name, elsewhere)
			}
		default:
			return nil, fmt.Errorf("several %s databases lie under the warehouse %s (%s): name the one to use under databases: in the SFG configuration",
				name, warehouse, strings.Join(found, ", "))
		}
	}
	return out, nil
}

// namespaceRoot is where a new namespace ns of a Glue catalog with a
// Warehouse is placed, so that it is found under the root even while it has
// no tables.
func (cfg Config) namespaceRoot(ns string) (string, error) {
	return url.JoinPath(cfg.Warehouse, ns+".db")
}
