// Package iceberg reads and writes the tables of an Iceberg catalog: one
// *Iceberg is a connection to the tables of one catalog definition.
//
// Where the catalog lives is a Config (Local, Glue, REST or SQL), so the
// same definitions build and serve a local SQLite warehouse, AWS Glue, or a
// REST catalog; iceberg-go does the catalog, Parquet and S3 work. On top of
// it, this package makes the catalog hold a schema.CatalogDef (New with
// Create: create missing databases and tables, evolve older ones), writes
// rows by Append or idempotently by Replace (replace the rows' streams over
// their time span), reads them by storage.Selection (Scan), and guards a
// warehouse against tables of another catalog.
//
// Tables are named by their mapped database namespace and table name.
//
// Layering: storage/iceberg imports schema and edid, not convert or cmd.
package iceberg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/iceberg-go"
	icecat "github.com/apache/iceberg-go/catalog"
	"github.com/apache/iceberg-go/table"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

type options struct {
	create bool
	props  map[string]string
}

// tableKey names a table of the definition: its database (without
// DatabasePrefix) and name.
type tableKey struct{ database, name string }

func keyOf(ref schema.TableRef) tableKey { return tableKey{ref.Database, ref.Def.Name} }

// checkDef rejects a definition declaring a database, or a table of one
// database, twice (the second would shadow the first).
func checkDef(def schema.CatalogDef) error {
	dbs := map[string]bool{}
	for _, db := range def.Databases {
		if dbs[db.Name] {
			return fmt.Errorf("catalog %s declares database %s twice", def.Name, db.Name)
		}
		dbs[db.Name] = true
		tables := map[string]bool{}
		for _, t := range db.Tables {
			if tables[t.Name] {
				return fmt.Errorf("database %s declares table %s twice", db.Name, t.Name)
			}
			tables[t.Name] = true
		}
	}
	return nil
}

// load opens the tables of the definition the catalog holds; it creates
// nothing, not even a namespace.
func (i *Iceberg) load(ctx context.Context) error {
	for _, ref := range i.def.Refs() {
		ns := i.cfg.Namespace(ref.Database)
		tbl, err := i.cat.LoadTable(ctx, table.Identifier{ns, ref.Def.Name})
		if errors.Is(err, icecat.ErrNoSuchTable) || errors.Is(err, icecat.ErrNoSuchNamespace) {
			continue
		}
		if err != nil {
			return fmt.Errorf("loading %s.%s: %w", ns, ref.Def.Name, err)
		}
		i.tables[keyOf(ref)] = &LiveTable{def: ref.Def, tbl: tbl, updating: &i.updating}
	}
	return nil
}

// build makes the catalog hold everything the definition declares: it
// creates each missing namespace, with its database's Doc as its
// description ("comment"; Glue's Description), and each missing table, and
// evolves every table to its definition. A database's configured location
// overrides the warehouse for new tables.
func (i *Iceberg) build(ctx context.Context) error {
	for _, db := range i.def.Databases {
		ns := i.cfg.Namespace(db.Name)
		props := iceberg.Properties{}
		if db.Doc != "" {
			props["comment"] = db.Doc
		}
		location := i.cfg.Databases[db.Name].Location
		if location != "" {
			props["location"] = location
		} else if i.cfg.Kind == Glue && i.cfg.Warehouse != "" {
			// Anchor the database under the root, where it is found.
			root, err := i.cfg.namespaceRoot(ns)
			if err != nil {
				return err
			}
			props["location"] = root
		}
		if err := i.cat.CreateNamespace(ctx, table.Identifier{ns}, props); err != nil && !errors.Is(err, icecat.ErrNamespaceAlreadyExists) {
			return fmt.Errorf("creating database %s: %w", ns, err)
		}
		for _, tdef := range db.Tables {
			key := tableKey{db.Name, tdef.Name}
			id := table.Identifier{ns, tdef.Name}
			var (
				tbl *table.Table
				err error
			)
			if lt, ok := i.tables[key]; ok {
				tbl = lt.tbl
			} else {
				tableLocation := ""
				if location != "" {
					tableLocation = strings.TrimRight(location, "/") + "/" + tdef.Name
				}
				tbl, err = create(ctx, i.cat, id, tdef, tableLocation)
				if errors.Is(err, icecat.ErrTableAlreadyExists) {
					// Another writer created it since; use theirs.
					tbl, err = i.cat.LoadTable(ctx, id)
				}
			}
			if err == nil {
				tbl, err = evolve(ctx, tbl, tdef)
			}
			if err != nil {
				return fmt.Errorf("%s.%s: %w", ns, tdef.Name, err)
			}
			i.tables[key] = &LiveTable{def: tdef, tbl: tbl, updating: &i.updating}
		}
	}
	return nil
}

// checkLocations is an error unless every open table lies under the
// Config's Warehouse. Building with a warehouse writes there, so a table
// found elsewhere belongs to another catalog sharing the same database
// names: e.g. a development warehouse given without its database names finds
// production's gnssa_l0. Trailing slashes are ignored, and a Local warehouse
// matches both its absolute path and its file:// URI.
func (i *Iceberg) checkLocations() error {
	for _, ref := range i.def.Refs() {
		lt, ok := i.tables[keyOf(ref)]
		if !ok {
			continue
		}
		loc := lt.tbl.Location()
		base := i.cfg.Warehouse
		if db := i.cfg.Databases[ref.Database]; db.Location != "" {
			base = db.Location
		} else if i.cfg.Kind == REST && !strings.Contains(base, "://") && !filepath.IsAbs(base) {
			// A REST warehouse may be a server-side identifier, not a path.
			continue
		}
		if base == "" {
			continue
		}
		whs, err := normLocation(base)
		if err != nil {
			return err
		}
		ats, err := normLocation(loc)
		if err != nil {
			return err
		}
		if !under(ats, whs) {
			return fmt.Errorf("table %s is at %s, outside the warehouse %s: it belongs to another catalog with the same database names; "+
				"name this warehouse's databases under databases: in the SFG configuration (e.g. dev_gnssa_l0), or give the warehouse the table lives in",
				i.cfg.Namespace(ref.Database)+"."+ref.Def.Name, loc, base)
		}
	}
	return nil
}

// under reports whether some form of a location is within some form of a
// warehouse.
func under(locs, warehouses []string) bool {
	for _, at := range locs {
		for _, wh := range warehouses {
			if at == wh || strings.HasPrefix(at, strings.TrimRight(wh, "/")+"/") {
				return true
			}
		}
	}
	return false
}

// normLocation is the forms of a warehouse or table location to compare:
// without trailing slashes, and for a local path (with or without file://)
// its clean absolute path and, if it differs, that path with symlinks
// resolved (macOS reaches its temporary directories through /var).
func normLocation(loc string) ([]string, error) {
	if rest, ok := strings.CutPrefix(loc, "file://"); ok {
		loc = rest
	} else if strings.Contains(loc, "://") {
		return []string{strings.TrimRight(loc, "/")}, nil
	}
	abs, err := filepath.Abs(loc)
	if err != nil {
		return nil, err
	}
	out := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		out = append(out, real)
	}
	return out, nil
}

// span is one stream's first and last time.
type span struct {
	edid       string
	start, end time.Time
}

// streamSpans is the streams q selects from tbl with their time spans,
// ordered by stream_edid. It reads only stream_edid and the time column,
// whatever q.Columns says.
func streamSpans(ctx context.Context, tbl *LiveTable, q storage.Selection) ([]span, error) {
	def := tbl.def
	filter, err := q.Filter(def)
	if err != nil {
		return nil, err
	}
	sc, batches, err := tbl.scan(ctx, filter, []string{schema.StreamEDID, def.TimeColumn})
	if err != nil {
		return nil, err
	}
	ei, ti := sc.FieldIndices(schema.StreamEDID), sc.FieldIndices(def.TimeColumn)
	if len(ei) != 1 || len(ti) != 1 {
		return nil, fmt.Errorf("%s: want one %s and one %s column", def.Name, schema.StreamEDID, def.TimeColumn)
	}
	tt, ok := sc.Field(ti[0]).Type.(*arrow.TimestampType)
	if !ok {
		return nil, fmt.Errorf("%s: %s is not a timestamp column", def.Name, def.TimeColumn)
	}
	toTime, err := tt.GetToTimeFunc()
	if err != nil {
		return nil, err
	}
	byEDID := map[string]*span{}
	for rec, err := range batches {
		if err != nil {
			return nil, err
		}
		edids, ok1 := rec.Column(ei[0]).(*array.String)
		times, ok2 := rec.Column(ti[0]).(*array.Timestamp)
		if !ok1 || !ok2 {
			rec.Release()
			return nil, fmt.Errorf("%s: unexpected column types", def.Name)
		}
		for r := range int(rec.NumRows()) {
			if !edids.IsValid(r) || !times.IsValid(r) {
				continue
			}
			e, ts := edids.Value(r), toTime(times.Value(r)).UTC()
			s, ok := byEDID[e]
			if !ok {
				s = &span{edid: e, start: ts, end: ts}
				byEDID[e] = s
			}
			if ts.Before(s.start) {
				s.start = ts
			}
			if ts.After(s.end) {
				s.end = ts
			}
		}
		rec.Release()
	}
	out := make([]span, 0, len(byEDID))
	for _, s := range byEDID {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b span) int {
		switch {
		case a.edid < b.edid:
			return -1
		case a.edid > b.edid:
			return 1
		}
		return 0
	})
	return out, nil
}

// KindIceberg is the Kind of the Outputs the Writer reports.
const KindIceberg = "iceberg"

// Option changes how New connects or how the Writer writes. Where the
// catalog is (region, account, database prefix) is the Config's.
type Option func(*options)

// Create makes New build the catalog: missing databases and tables are
// created and older tables evolved to their definitions (see evolve). It
// never drops or rewrites data, so building again changes nothing. Without
// it New only opens the tables the catalog holds and creates nothing.
func Create() Option { return func(o *options) { o.create = true } }

// Properties adds props to the summary of every snapshot the Writer commits,
// e.g. where a copy came from.
func Properties(props map[string]string) Option {
	return func(o *options) {
		if o.props == nil {
			o.props = map[string]string{}
		}
		maps.Copy(o.props, props)
	}
}

// ErrNotInCatalog is the error for a table the definition declares but the
// catalog does not hold (opened without Create).
var ErrNotInCatalog = errors.New("not in the catalog")

// Iceberg is a connection to a catalog, both a storage.Reader and a
// storage.Writer of the tables of the definition it was opened with. It is
// not safe for concurrent use.
type Iceberg struct {
	cfg    Config
	def    schema.CatalogDef
	cat    icecat.Catalog
	tables map[tableKey]*LiveTable // the tables of def the catalog holds
	props  map[string]string

	// updating is held while a table's new snapshot is recorded in the
	// catalog: tables write their data files at the same time, but a local
	// catalog (SQLite) takes one update at a time.
	updating sync.Mutex

	closeOnce sync.Once
	closeErr  error
}

// New connects to the catalog cfg names and opens the tables of def it
// holds, at their latest snapshots. Without Create it creates nothing (a
// Local warehouse with no catalog.db is an error); with Create it builds
// them (see Create). The connection is opened here, so errors in cfg or
// the connection are New's. Close it.
//
// With Create and a cfg.Warehouse, every table of def the catalog already
// holds must lie under that warehouse; one that does not is an error naming
// it, before anything is created or evolved. It stops a development
// warehouse given without its database names from evolving and writing
// production's tables of the same names.
func New(ctx context.Context, cfg Config, def schema.CatalogDef, opts ...Option) (*Iceberg, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := checkDef(def); err != nil {
		return nil, err
	}
	if len(cfg.Databases) > 0 {
		for _, db := range def.Databases {
			if _, ok := cfg.Databases[db.Name]; !ok {
				return nil, fmt.Errorf("catalog %s has no database mapped to schema %s", cfg.Name, db.Name)
			}
		}
	}
	if !o.create {
		if err := cfg.exists(); err != nil {
			return nil, err
		}
	}
	cat, err := cfg.open(ctx)
	if err != nil {
		return nil, err
	}
	i := &Iceberg{cfg: cfg, def: def, cat: cat, tables: map[tableKey]*LiveTable{}, props: o.props}
	if cfg.byWarehouse() {
		names := make([]string, len(def.Databases))
		for k, db := range def.Databases {
			names[k] = db.Name
		}
		dbs, err := resolveByWarehouse(ctx, cat, cfg.Warehouse, names)
		if err != nil {
			i.Close()
			return nil, fmt.Errorf("catalog %s: %w", cfg, err)
		}
		i.cfg.Databases = dbs
	}
	if err := i.load(ctx); err != nil {
		i.Close()
		return nil, err
	}
	if o.create {
		guard := cfg.Warehouse != "" || len(cfg.Databases) > 0
		if guard {
			// Check the tables that exist before build evolves any of them.
			if err := i.checkLocations(); err != nil {
				i.Close()
				return nil, err
			}
		}
		if err := i.build(ctx); err != nil {
			i.Close()
			return nil, err
		}
		if guard {
			if err := i.checkLocations(); err != nil {
				i.Close()
				return nil, err
			}
		}
	}
	return i, nil
}

// NewLocal connects to the local catalog in warehouse directory dir.
func NewLocal(ctx context.Context, dir string, def schema.CatalogDef, opts ...Option) (*Iceberg, error) {
	return New(ctx, LocalConfig(dir), def, opts...)
}

// NewGlue connects to the AWS Glue catalog placing tables under the S3
// prefix warehouse.
func NewGlue(ctx context.Context, warehouse string, def schema.CatalogDef, opts ...Option) (*Iceberg, error) {
	return New(ctx, GlueConfig(warehouse), def, opts...)
}

// Close closes the catalog's connections. It may be called more than once.
func (i *Iceberg) Close() error {
	i.closeOnce.Do(func() {
		if c, ok := i.cat.(io.Closer); ok {
			i.closeErr = c.Close()
		}
	})
	return i.closeErr
}

func (i *Iceberg) Namespace(database string) string { return i.cfg.Namespace(database) }

func (i *Iceberg) SnapshotProperties(_ context.Context, ref schema.TableRef) (map[string]string, error) {
	live, err := i.lookup(ref.Database, ref.Def.Name)
	if err != nil {
		return nil, err
	}
	_, summary, ok := live.Snapshot()
	if !ok {
		return nil, fmt.Errorf("%s: no current snapshot", ref)
	}
	return summary, nil
}

func (i *Iceberg) StreamRows(ctx context.Context, ref schema.TableRef) (map[string]int64, error) {
	live, err := i.lookup(ref.Database, ref.Def.Name)
	if err != nil {
		return nil, err
	}
	sc, batches, err := live.scan(ctx, nil, []string{schema.StreamEDID})
	if err != nil {
		return nil, err
	}
	if sc.NumFields() != 1 {
		return nil, fmt.Errorf("%s: want one %s column", ref, schema.StreamEDID)
	}
	out := map[string]int64{}
	for record, err := range batches {
		if err != nil {
			return nil, err
		}
		edids, ok := record.Column(0).(*array.String)
		if !ok {
			record.Release()
			return nil, fmt.Errorf("%s: %s is %s, want a string",
				ref, schema.StreamEDID, record.Column(0).DataType())
		}
		for row := range edids.Len() {
			if edids.IsValid(row) {
				out[edids.Value(row)]++
			}
		}
		record.Release()
	}
	return out, nil
}

// // Write replaces b's streams over b's time span in b's table, as one
// // snapshot recording b.Source (path and SHA-256) when set. A Batch with no
// // rows writes nothing.
// func (i *Iceberg) Write(ctx context.Context, b storage.Batch) ([]storage.Output, error) {
// 	if b.Table == nil {
// 		return nil, fmt.Errorf("%s: batch has no table", b.Ref)
// 	}
// 	if !i.has(b.Ref) {
// 		return nil, fmt.Errorf("%s: not in the catalog definition", b.Ref)
// 	}
// 	if b.Table.NumRows() == 0 {
// 		return nil, nil
// 	}
// 	tbl, err := i.tableOf(b.Ref)
// 	if err != nil {
// 		return nil, err
// 	}
// 	props := iceberg.Properties{}
// 	maps.Copy(props, i.props)
// 	if b.Source != nil {
// 		// The raw file the rows were parsed from (storage.SourceProps).
// 		maps.Copy(props, storage.SourceProps(*b.Source))
// 	}
// 	n, err := tbl.replace(ctx, b.Table, props)
// 	if err != nil {
// 		return nil, err
// 	}
// 	return []storage.Output{{
// 		Ref: b.Ref, Kind: KindIceberg, Rows: n,
// 		Path: i.cfg.Namespace(b.Ref.Database) + "." + b.Ref.Def.Name,
// 	}}, nil
// }

// lookup is the open table named table in the database the definition
// names database (its declared name): an error if the definition does
// not declare it or (ErrNotInCatalog) the catalog does not hold it.
func (i *Iceberg) lookup(database, table string) (*LiveTable, error) {
	if t, ok := i.tables[tableKey{database, table}]; ok {
		return t, nil
	}
	for _, ref := range i.def.Refs() {
		if ref.Database == database && ref.Def.Name == table {
			return nil, fmt.Errorf("%s.%s: %w", database, table, ErrNotInCatalog)
		}
	}
	return nil, fmt.Errorf("%s.%s: not in the catalog definition %s", database, table, i.def.Name)
}

// snapshotProps is the summary of a snapshot this connection commits: its
// Properties.
func (i *Iceberg) snapshotProps() iceberg.Properties {
	props := iceberg.Properties{}
	maps.Copy(props, i.props)
	return props
}

// Append adds data, full rows of the table, to database.table as one
// snapshot and returns the number of rows written. It only adds: appending
// the same rows twice duplicates them (Replace is the idempotent write).
// data is checked against the table's definition and written in the
// table's own column order. No rows writes nothing. The caller keeps
// ownership of data.
func (i *Iceberg) Append(ctx context.Context, database, table string, data arrow.Table) (int64, error) {
	t, err := i.lookup(database, table)
	if err != nil {
		return 0, err
	}
	return t.append(ctx, data, i.snapshotProps())
}

// Replace writes data, full rows of the table, to database.table as one
// snapshot, first deleting in the same commit the rows of each of data's
// streams (stream_edid) within that stream's time span in data. Writing the
// same rows again therefore leaves one copy of them, and re-writing a file
// with a fixed parser replaces its old rows. A time before EarliestTime or
// after now+FutureSlack is an error, so one bad time cannot widen the
// delete. It returns the number of rows written; no rows writes nothing.
// The caller keeps ownership of data.
func (i *Iceberg) Replace(ctx context.Context, database, table string, data arrow.Table) (int64, error) {
	t, err := i.lookup(database, table)
	if err != nil {
		return 0, err
	}
	return t.replace(ctx, []arrow.Table{data}, i.snapshotProps())
}

// Scan reads the rows of database.table that q selects (see
// storage.Selection; q.Tables is ignored), at the connection's current snapshot of the table, batch by
// batch, with q.Columns in that order (all, in table order, when empty). It
// returns the batches' schema and an iterator over them; the caller
// releases each batch. Nothing is read until the iterator is ranged over.
func (i *Iceberg) Scan(ctx context.Context, database, table string, q storage.Selection) (*arrow.Schema, iter.Seq2[arrow.RecordBatch, error], error) {
	t, err := i.lookup(database, table)
	if err != nil {
		return nil, nil, err
	}
	filter, err := q.Filter(t.def)
	if err != nil {
		return nil, nil, fmt.Errorf("%s.%s: %w", database, table, err)
	}
	return t.scan(ctx, filter, q.Columns)
}

// Tables are the open tables, by database (as the definition names it,
// its declared name) and table name. A table the definition declares
// but the catalog does not hold (opened without Create) is absent. The maps
// are new on each call; the tables are the connection's own.
func (i *Iceberg) Tables() map[string]map[string]*LiveTable {
	out := map[string]map[string]*LiveTable{}
	for key, t := range i.tables {
		if out[key.database] == nil {
			out[key.database] = map[string]*LiveTable{}
		}
		out[key.database][key.name] = t
	}
	return out
}
