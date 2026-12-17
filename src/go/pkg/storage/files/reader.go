package files

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/compute"
	arrowcsv "github.com/apache/arrow-go/v18/arrow/csv"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet/file"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

type Reader struct {
	dir    string
	format Format
	tables []schema.TableRef
}

func NewReader(dir string, format Format) (*Reader, error) {
	if format != CSV && format != Parquet {
		return nil, fmt.Errorf("cannot read table format %q (want %s or %s)", format, Parquet, CSV)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	r := &Reader{dir: dir, format: format}
	databases, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, database := range databases {
		if !database.IsDir() {
			continue
		}
		tables, err := os.ReadDir(filepath.Join(dir, database.Name()))
		if err != nil {
			return nil, err
		}
		for _, table := range tables {
			if !table.IsDir() {
				continue
			}
			ref, err := earthscope.SFG.Find(database.Name() + "." + table.Name())
			if err != nil {
				slog.Warn("ignoring a directory that is not a table", "path",
					filepath.Join(dir, database.Name(), table.Name()), "error", err)
				continue
			}
			if len(r.filesOf(ref)) > 0 {
				r.tables = append(r.tables, ref)
			}
		}
	}
	return r, nil
}

func (r *Reader) Tables() []schema.TableRef { return slices.Clone(r.tables) }

func (r *Reader) filesOf(ref schema.TableRef) []string {
	paths, _ := filepath.Glob(filepath.Join(r.dir, ref.Database, ref.Def.Name, "*."+r.format.Ext()))
	slices.Sort(paths)
	return paths
}

// Read yields each file of the selected tables (all when sel.Tables is
// empty) as one Batch, keeping the rows of sel's scope and log sources and,
// when set, only sel.Columns; a file left with no rows is not yielded. It
// refuses a Window or FileNames (storage.Selection.Check).
func (r *Reader) Read(ctx context.Context, sel storage.Selection, yield func(storage.Batch) error) error {
	if err := sel.Check("files", storage.FieldColumns, storage.FieldFileType); err != nil {
		return err
	}
	match, err := sel.StreamMatcher()
	if err != nil {
		return err
	}
	refs := sel.Tables
	if len(refs) == 0 {
		refs = r.tables
	}
	for _, ref := range refs {
		for _, path := range r.filesOf(ref) {
			if err := ctx.Err(); err != nil {
				return err
			}
			b := r.readFile(ctx, ref, path, sel.Columns, match)
			if b.Err == nil && b.Table.NumRows() == 0 {
				b.Table.Release()
				continue
			}
			if err := yield(b); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Reader) readFile(
	ctx context.Context,
	ref schema.TableRef,
	path string,
	columns []string,
	match func(string) bool,
) storage.Batch {
	fail := func(err error) storage.Batch {
		return storage.Batch{Ref: ref, Err: fmt.Errorf("%s: %w", path, err)}
	}
	var (
		table  arrow.Table
		source *storage.SourceFile
		err    error
	)
	if r.format == CSV {
		table, err = readCSV(path, ref.Def)
	} else {
		table, source, err = readParquet(ctx, path)
	}
	if err != nil {
		return fail(err)
	}
	table, err = filterTable(table, match, columns)
	if err != nil {
		return fail(err)
	}
	return storage.Batch{Ref: ref, Table: table, Source: source}
}

func readCSV(path string, def schema.TableDef) (arrow.Table, error) {
	full, err := def.ArrowSchema()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	header, err := csv.NewReader(f).Read()
	if err != nil {
		if err == io.EOF {
			return nil, fmt.Errorf("no header row")
		}
		return nil, err
	}
	fields := make([]arrow.Field, len(header))
	for i, name := range header {
		indices := full.FieldIndices(name)
		if len(indices) != 1 {
			return nil, fmt.Errorf("column %q is not a column of %s", name, def.Name)
		}
		fields[i] = full.Field(indices[0])
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	reader := arrowcsv.NewReader(f, arrow.NewSchema(fields, nil),
		arrowcsv.WithHeader(true), arrowcsv.WithNullReader(true, ""), arrowcsv.WithChunk(65536),
		arrowcsv.WithAllocator(memory.DefaultAllocator))
	defer reader.Release()
	var records []arrow.RecordBatch
	for reader.Next() {
		record := reader.RecordBatch()
		record.Retain()
		records = append(records, record)
	}
	if err := reader.Err(); err != nil {
		for _, record := range records {
			record.Release()
		}
		return nil, err
	}
	table := array.NewTableFromRecords(arrow.NewSchema(fields, nil), records)
	for _, record := range records {
		record.Release()
	}
	return table, nil
}

func readParquet(ctx context.Context, path string) (arrow.Table, *storage.SourceFile, error) {
	pf, err := file.OpenParquetFile(path, false)
	if err != nil {
		return nil, nil, err
	}
	defer pf.Close()
	metadata := pf.MetaData().KeyValueMetadata()
	sources, err := storage.SourcesOf(func(key string) (string, bool) {
		value := metadata.FindValue(key)
		if value == nil {
			return "", false
		}
		return *value, true
	})
	if err != nil {
		return nil, nil, err
	}
	var source *storage.SourceFile
	if len(sources) == 1 {
		source = &sources[0]
	}
	reader, err := pqarrow.NewFileReader(pf, pqarrow.ArrowReadProperties{}, memory.DefaultAllocator)
	if err != nil {
		return nil, nil, err
	}
	table, err := reader.ReadTable(ctx)
	return table, source, err
}

func filterTable(
	table arrow.Table,
	match func(string) bool,
	columns []string,
) (arrow.Table, error) {
	defer table.Release()
	indices := table.Schema().FieldIndices(schema.StreamEDID)
	mask := make([]bool, 0, table.NumRows())
	keep := 0
	if len(indices) == 1 {
		for _, chunk := range table.Column(indices[0]).Data().Chunks() {
			values, ok := chunk.(*array.String)
			if !ok {
				return nil, fmt.Errorf("%s is not a string column", schema.StreamEDID)
			}
			for row := range values.Len() {
				accepted := values.IsValid(row) && match(values.Value(row))
				mask = append(mask, accepted)
				if accepted {
					keep++
				}
			}
		}
	}
	filtered := table
	filtered.Retain()
	if len(mask) > 0 && keep < len(mask) {
		builder := array.NewBooleanBuilder(memory.DefaultAllocator)
		builder.AppendValues(mask, nil)
		arrayMask := builder.NewArray()
		builder.Release()
		filtered.Release()
		result, err := compute.FilterTable(
			context.Background(), table, compute.NewDatum(arrayMask),
			compute.DefaultFilterOptions(),
		)
		arrayMask.Release()
		if err != nil {
			return nil, err
		}
		filtered = result
	}
	return projectTable(filtered, columns)
}

func projectTable(table arrow.Table, columns []string) (arrow.Table, error) {
	if len(columns) == 0 {
		return table, nil
	}
	defer table.Release()
	fields := make([]arrow.Field, len(columns))
	cols := make([]arrow.Column, len(columns))
	for i, name := range columns {
		indices := table.Schema().FieldIndices(name)
		if len(indices) != 1 {
			return nil, fmt.Errorf("no column %q", name)
		}
		fields[i] = table.Schema().Field(indices[0])
		cols[i] = *table.Column(indices[0])
	}
	return array.NewTable(arrow.NewSchema(fields, nil), cols, table.NumRows()), nil
}

// ReadTableFile reads one table file at path, a Parquet or CSV file of ref
// (told by its extension), whole: the rows, typed by ref's schema for a
// CSV. The caller releases the table.
func ReadTableFile(ctx context.Context, path string, ref schema.TableRef) (arrow.Table, error) {
	switch Format(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case CSV:
		return readCSV(path, ref.Def)
	case Parquet:
		table, _, err := readParquet(ctx, path)
		return table, err
	}
	return nil, fmt.Errorf("%s: not a %s or %s file", path, Parquet, CSV)
}
