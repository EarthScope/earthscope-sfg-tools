package iceberg

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/iceberg-go"
	icecat "github.com/apache/iceberg-go/catalog"
	"github.com/apache/iceberg-go/table"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

// LiveTable is one open Iceberg table and the definition it was opened
// with. Commits through it (replace) move it to the new snapshot. It is not
// safe for concurrent use; different tables are.
type LiveTable struct {
	def      schema.TableDef
	tbl      *table.Table
	updating *sync.Mutex // the connection's (Iceberg.updating)
}

// appendBatchRows is the row count per write batch.
const appendBatchRows = 1 << 20

// create creates def's table at id with its schema, partition spec, sort
// order and properties.
func create(ctx context.Context, cat icecat.Catalog, id table.Identifier, def schema.TableDef, location string) (*table.Table, error) {
	spec, err := def.PartitionSpec()
	if err != nil {
		return nil, err
	}
	order, err := def.SortOrder()
	if err != nil {
		return nil, err
	}
	sc, err := def.IcebergSchema()
	if err != nil {
		return nil, err
	}
	props, err := def.Properties()
	if err != nil {
		return nil, err
	}
	opts := []icecat.CreateTableOpt{
		icecat.WithPartitionSpec(&spec),
		icecat.WithSortOrder(order),
		icecat.WithProperties(props),
	}
	if location != "" {
		opts = append(opts, icecat.WithLocation(location))
	}
	return cat.CreateTable(ctx, id, sc, opts...)
}

// evolve adds to tbl the columns def has and tbl lacks, so a table created by
// an earlier version of def takes new optional columns; existing rows read
// them as null. A missing required column is an error: old rows would
// violate it. Columns def no longer has are left alone. Tables defined by
// another library (def.External) are not evolved.
//
// A commit that loses to a concurrent writer (e.g. another worker evolving
// the same table) is retried from the table's new metadata, so concurrent
// Builds all succeed.
func evolve(ctx context.Context, tbl *table.Table, def schema.TableDef) (*table.Table, error) {
	if def.External != nil {
		return tbl, nil
	}
	const attempts = 3
	for i := 1; ; i++ {
		updated, err := addMissingColumns(ctx, tbl, def)
		if err == nil || !errors.Is(err, table.ErrCommitFailed) || i == attempts {
			return updated, err
		}
		if err := tbl.Refresh(ctx); err != nil {
			return nil, fmt.Errorf("reloading after a conflicting commit: %w", err)
		}
	}
}

// addMissingColumns commits one schema update adding def's columns tbl lacks.
func addMissingColumns(ctx context.Context, tbl *table.Table, def schema.TableDef) (*table.Table, error) {
	var missing []iceberg.NestedField
	for _, col := range def.Schema.Fields() {
		if _, ok := tbl.Schema().FindFieldByName(col.Name); !ok {
			missing = append(missing, col)
		}
	}
	if len(missing) == 0 {
		return tbl, nil
	}
	tx := tbl.NewTransaction()
	update := tx.UpdateSchema(true, false)
	for _, col := range missing {
		if col.Required {
			return nil, fmt.Errorf("table lacks required column %q; it cannot be added to existing rows", col.Name)
		}
		update = update.AddColumn([]string{col.Name}, col.Type, col.Doc, false, nil)
	}
	if err := update.Commit(); err != nil {
		return nil, fmt.Errorf("adding columns: %w", err)
	}
	return tx.Commit(ctx)
}

// Def is the definition the table was opened with.
func (t *LiveTable) Def() schema.TableDef { return t.def }

// Location is where the table's data and metadata live.
func (t *LiveTable) Location() string { return t.tbl.Location() }

// Snapshot is the table's current snapshot, as of the connection's last
// read or commit of it: its ID and a copy of its summary properties (e.g.
// the raw files a Write recorded). ok is false when it has none.
func (t *LiveTable) Snapshot() (id int64, summary map[string]string, ok bool) {
	snap := t.tbl.CurrentSnapshot()
	if snap == nil {
		return 0, nil, false
	}
	if snap.Summary != nil {
		summary = maps.Clone(snap.Summary.Properties)
	}
	return snap.SnapshotID, summary, true
}

// append writes a full-row Arrow table (a file parser's output for the
// table's definition) as one snapshot with summary props, adding to what is
// already there: appending the same rows twice duplicates them (replace is
// the idempotent write). Rows are checked against the definition, then
// matched to the table's columns by name (see inTableOrder), so a table
// evolved since its definition was written is filled correctly. It returns
// the number of rows written.
func (t *LiveTable) append(ctx context.Context, rows arrow.Table, props iceberg.Properties) (int64, error) {
	n := rows.NumRows()
	if n == 0 {
		return 0, nil
	}
	if err := t.def.Validate(rows); err != nil {
		return 0, err
	}
	// Write with the table's own column order and field IDs, not the
	// definition's: they differ once the table has evolved.
	ordered, err := inTableOrder(t.tbl, rows)
	if err != nil {
		return 0, fmt.Errorf("appending to %s: %w", t.def.Name, err)
	}
	defer ordered.Release()
	tx := t.tbl.NewTransaction()
	if err := tx.AppendTable(ctx, ordered, appendBatchRows, props); err != nil {
		return 0, fmt.Errorf("appending to %s: %w", t.def.Name, err)
	}
	tbl, err := tx.Commit(ctx)
	if err != nil {
		return 0, fmt.Errorf("committing to %s: %w", t.def.Name, err)
	}
	t.tbl = tbl
	return n, nil
}

// replace writes full-row Arrow tables (file parsers' outputs for the
// table's definition), parts, as one snapshot with summary props, replacing
// rather than adding to what is already there: for each stream_edid in a
// part, existing rows of that stream whose TimeColumn falls within the
// stream's time range in that part are deleted in the same commit.
// Re-writing a file therefore leaves the table as one copy of its rows, and
// re-writing it with a fixed parser replaces the old output. It returns the
// number of rows written.
//
// Each part is replaced over its own time range, not the range of all of
// them, so rows already in the table between two parts stay. The parts are
// all written: where two of them overlap in time for one stream, both
// parts' rows are kept (the Adapter commits such parts apart).
//
// This assumes files of one stream do not overlap in time: a file whose
// range overlaps another file of the same stream replaces that file's rows
// in the overlap. Only the new rows' range is replaced, so if a re-parse
// covers a narrower range than before, the old rows outside it remain.
func (t *LiveTable) replace(ctx context.Context, parts []arrow.Table, props iceberg.Properties) (int64, error) {
	var (
		windows []map[string]storage.Window
		filled  []arrow.Table
	)
	for _, rows := range parts {
		if rows.NumRows() == 0 {
			continue
		}
		w, err := t.windows(rows)
		if err != nil {
			return 0, err
		}
		windows, filled = append(windows, w), append(filled, rows)
	}
	if len(filled) == 0 {
		return 0, nil
	}
	filter, err := windowFilter(t.def, windows)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", t.def.Name, err)
	}
	rows := concat(filled)
	defer rows.Release()
	// A commit that finds the table changed since it was read (another
	// writer got there first) is rebuilt on the table as it is now. The
	// table is reloaded after every failed commit, so one conflict does
	// not fail the commits that follow it.
	const attempts = 3
	for i := 1; ; i++ {
		tbl, err := t.overwrite(ctx, rows, filter, props)
		if err == nil {
			t.tbl = tbl
			return rows.NumRows(), nil
		}
		before := currentSnapshotID(t.tbl)
		if rerr := t.tbl.Refresh(ctx); rerr != nil {
			return 0, errors.Join(err, fmt.Errorf("reloading %s: %w", t.def.Name, rerr))
		}
		if currentSnapshotID(t.tbl) == before || i == attempts {
			return 0, err
		}
	}
}

// overwrite commits rows to the table as it is now, deleting what matches
// filter, and returns the table after the commit.
func (t *LiveTable) overwrite(ctx context.Context, rows arrow.Table, filter iceberg.BooleanExpression, props iceberg.Properties) (*table.Table, error) {
	ordered, err := inTableOrder(t.tbl, rows)
	if err != nil {
		return nil, fmt.Errorf("replacing in %s: %w", t.def.Name, err)
	}
	defer ordered.Release()
	tx := t.tbl.NewTransaction()
	if err := tx.OverwriteTable(ctx, ordered, appendBatchRows, props, table.WithOverwriteFilter(filter)); err != nil {
		return nil, fmt.Errorf("replacing in %s: %w", t.def.Name, err)
	}
	t.updating.Lock()
	defer t.updating.Unlock()
	tbl, err := tx.Commit(ctx)
	if err != nil {
		return nil, fmt.Errorf("committing to %s: %w", t.def.Name, err)
	}
	return tbl, nil
}

// currentSnapshotID is tbl's current snapshot, 0 when it has none.
func currentSnapshotID(tbl *table.Table) int64 {
	if snap := tbl.CurrentSnapshot(); snap != nil {
		return snap.SnapshotID
	}
	return 0
}

// windows checks rows against the table's definition and returns the time
// span of each of their streams (streamWindows).
func (t *LiveTable) windows(rows arrow.Table) (map[string]storage.Window, error) {
	if err := t.def.Validate(rows); err != nil {
		return nil, err
	}
	w, err := streamWindows(t.def, rows)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t.def.Name, err)
	}
	return w, nil
}

// concat is the rows of parts, which share a schema, as one table. The
// caller releases it.
func concat(parts []arrow.Table) arrow.Table {
	sc := parts[0].Schema()
	cols := make([]arrow.Column, sc.NumFields())
	var n int64
	for _, part := range parts {
		n += part.NumRows()
	}
	for i, f := range sc.Fields() {
		var chunks []arrow.Array
		for _, part := range parts {
			chunks = append(chunks, part.Column(i).Data().Chunks()...)
		}
		chunked := arrow.NewChunked(f.Type, chunks)
		cols[i] = *arrow.NewColumn(f, chunked)
		chunked.Release()
	}
	out := array.NewTable(sc, cols, n)
	for i := range cols {
		cols[i].Release()
	}
	return out
}

// EarliestTime is the earliest time a row may have: the start of GPS time,
// 1980-01-06T00:00:00Z. A row before it (e.g. a packet with no time, read
// as the Unix epoch), or more than FutureSlack after now, is not a real
// observation time.
var EarliestTime = time.Date(1980, 1, 6, 0, 0, 0, 0, time.UTC)

// FutureSlack is how far after now a row's time may be.
const FutureSlack = 24 * time.Hour

// streamWindows is the time span of each stream_edid's rows in rows. A time
// before EarliestTime or after now+FutureSlack is an error naming the
// stream, the column and the value: replace deletes each stream's existing
// rows over its window, so one bad time would widen the window back to 1970
// (or into the future) and delete the rows of every other file of the
// stream. The batch fails instead; its rows are not dropped silently.
func streamWindows(def schema.TableDef, rows arrow.Table) (map[string]storage.Window, error) {
	if def.TimeColumn == "" {
		return nil, fmt.Errorf("table has no TimeColumn")
	}
	sc := rows.Schema()
	edidIdx, timeIdx := sc.FieldIndices(schema.StreamEDID), sc.FieldIndices(def.TimeColumn)
	if len(edidIdx) != 1 || len(timeIdx) != 1 {
		return nil, fmt.Errorf("rows need one %s and one %s column", schema.StreamEDID, def.TimeColumn)
	}
	ts, ok := sc.Field(timeIdx[0]).Type.(*arrow.TimestampType)
	if !ok || ts.Unit != arrow.Microsecond {
		return nil, fmt.Errorf("%s is %s, want a microsecond timestamp", def.TimeColumn, sc.Field(timeIdx[0]).Type)
	}
	edidType := sc.Field(edidIdx[0]).Type
	if edidType.ID() != arrow.STRING {
		return nil, fmt.Errorf("%s is %s, want a string", schema.StreamEDID, edidType)
	}

	toTime, err := ts.GetToTimeFunc()
	if err != nil {
		return nil, err
	}
	earliest := arrow.Timestamp(EarliestTime.UnixMicro())
	latest := arrow.Timestamp(time.Now().Add(FutureSlack).UnixMicro())

	windows := map[string]storage.Window{}
	rdr := array.NewTableReader(rows, -1) // batches with aligned columns
	defer rdr.Release()
	for rdr.Next() {
		rec := rdr.RecordBatch()
		e := rec.Column(edidIdx[0]).(*array.String)
		tm := rec.Column(timeIdx[0]).(*array.Timestamp)
		for i := range e.Len() {
			if e.IsNull(i) || tm.IsNull(i) {
				return nil, fmt.Errorf("row has a null %s or %s; cannot replace it idempotently",
					schema.StreamEDID, def.TimeColumn)
			}
			id, t := e.Value(i), tm.Value(i)
			if t < earliest || t > latest {
				return nil, fmt.Errorf("stream %s: %s %s is outside %s to now+%s; refusing to replace the stream over that span",
					id, def.TimeColumn, toTime(t).UTC().Format(time.RFC3339Nano), EarliestTime.Format(time.RFC3339), FutureSlack)
			}
			w, ok := windows[id]
			if !ok {
				w = storage.Window{Min: t, Max: t}
			}
			w.Min, w.Max = min(w.Min, t), max(w.Max, t)
			windows[id] = w
		}
	}
	return windows, nil
}

// windowFilter matches, for each of windows (one per part written), each
// stream's rows within the stream's window.
func windowFilter(def schema.TableDef, windows []map[string]storage.Window) (iceberg.BooleanExpression, error) {
	var preds []iceberg.BooleanExpression
	for _, part := range windows {
		for _, id := range slices.Sorted(maps.Keys(part)) {
			w := part[id]
			preds = append(preds, iceberg.NewAnd(
				iceberg.EqualTo(iceberg.Reference(schema.StreamEDID), id),
				iceberg.GreaterThanEqual(iceberg.Reference(def.TimeColumn), iceberg.Timestamp(w.Min)),
				iceberg.LessThanEqual(iceberg.Reference(def.TimeColumn), iceberg.Timestamp(w.Max)),
			))
		}
	}
	switch len(preds) {
	case 0:
		return nil, fmt.Errorf("no rows")
	case 1:
		return preds[0], nil
	default:
		return iceberg.NewOr(preds[0], preds[1], preds[2:]...), nil
	}
}

// scan reads the rows matching filter (nil: all) from the table, at the
// snapshot it last read or committed, batch by batch, with the columns in
// columns order (all, in table order, when empty). The caller releases each
// batch.
func (t *LiveTable) scan(ctx context.Context, filter iceberg.BooleanExpression, columns []string) (*arrow.Schema, iter.Seq2[arrow.RecordBatch, error], error) {
	var opts []table.ScanOption
	if filter != nil {
		opts = append(opts, table.WithRowFilter(filter))
	}
	if len(columns) > 0 {
		opts = append(opts, table.WithSelectedFields(columns...))
	}
	sc, batches, err := t.tbl.Scan(opts...).ToArrowRecords(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("scanning %s: %w", t.def.Name, err)
	}
	if len(columns) == 0 {
		return sc, batches, nil
	}
	// The scan returns columns in table order; return them in columns'.
	order := make([]int, len(columns))
	fields := make([]arrow.Field, len(columns))
	for i, name := range columns {
		idx := sc.FieldIndices(name)
		if len(idx) != 1 {
			return nil, nil, fmt.Errorf("%s has no column %q", t.def.Name, name)
		}
		order[i], fields[i] = idx[0], sc.Field(idx[0])
	}
	sc = arrow.NewSchema(fields, nil)
	reordered := func(yield func(arrow.RecordBatch, error) bool) {
		for rec, err := range batches {
			if err != nil {
				yield(nil, err)
				return
			}
			cols := make([]arrow.Array, len(order))
			for i, j := range order {
				cols[i] = rec.Column(j)
			}
			out := array.NewRecordBatch(sc, cols, rec.NumRows())
			rec.Release()
			if !yield(out, nil) {
				return
			}
		}
	}
	return sc, reordered, nil
}

// inTableOrder returns rows relabelled with tbl's own schema: its column
// order and field IDs, matched by name. Rows built from a TableDef carry the
// def's field IDs (declaration order) in their Arrow field metadata, and
// iceberg-go maps written columns by those IDs; an evolved table (see
// evolve) numbers its added columns after the ones it had, so def-labelled
// rows would land values in the wrong columns. A table column missing from
// rows is written as nulls if optional; a rows column the table lacks, or a
// type mismatch, is an error. The caller releases the result.
func inTableOrder(tbl *table.Table, rows arrow.Table) (arrow.Table, error) {
	n := rows.NumRows()
	tsc, err := table.SchemaToArrowSchema(tbl.Schema(), nil, true, false)
	if err != nil {
		return nil, err
	}
	outFields := tsc.Fields()
	cols := make([]arrow.Column, len(outFields))
	release := func() {
		for i := range cols {
			if cols[i].Data() != nil {
				cols[i].Release()
			}
		}
	}
	used := 0
	for i, f := range outFields {
		idx := rows.Schema().FieldIndices(f.Name)
		switch {
		case len(idx) == 1:
			data := rows.Column(idx[0]).Data()
			if !arrow.TypeEqual(data.DataType(), f.Type) {
				release()
				return nil, fmt.Errorf("column %q is %s, table has %s", f.Name, data.DataType(), f.Type)
			}
			cols[i] = *arrow.NewColumn(f, data)
			used++
		case !f.Nullable:
			release()
			return nil, fmt.Errorf("rows lack required column %q", f.Name)
		default:
			nulls := array.MakeArrayOfNull(memory.DefaultAllocator, f.Type, int(n))
			chunked := arrow.NewChunked(f.Type, []arrow.Array{nulls})
			nulls.Release()
			cols[i] = *arrow.NewColumn(f, chunked)
			chunked.Release()
		}
	}
	if used != int(rows.NumCols()) {
		release()
		return nil, fmt.Errorf("rows have columns the table lacks")
	}
	out := array.NewTable(tsc, cols, n)
	release()
	return out, nil
}
