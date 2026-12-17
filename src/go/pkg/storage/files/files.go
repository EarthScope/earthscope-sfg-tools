// Package files writes tables of rows to CSV, Parquet or Arrow IPC files
// (WriteFile).
package files

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/csv"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

// Format is a file format.
type Format string

// The formats. Parquet is zstd-compressed with the Arrow schema stored; CSV
// has a header row, RFC 3339 UTC times and empty nulls; Arrow is an Arrow
// IPC file.
const (
	CSV     Format = "csv"
	Parquet Format = "parquet"
	Arrow   Format = "arrow"
)

// Ext is the file extension of f, without the dot.
func (f Format) Ext() string { return string(f) }

// WriteFile writes tables, which must share one schema, to one file at path
// in format, in order, and creates path's directory if needed. The file is
// written under a temporary name and renamed into place, so a failed write
// leaves nothing partial and an existing file at path is replaced only by a
// complete one. Writing no tables, or tables of different schemas, is an
// error; tables with no rows are fine (the file then has a header or schema
// only).
//
// A Parquet file records sources, the raw files its rows were parsed from
// (path and SHA-256), in its key-value metadata under the keys of
// storage.SourceProps. CSV and Arrow files carry no such metadata.
func WriteFile(path string, format Format, tables []arrow.Table, sources ...storage.SourceFile) (err error) {
	if len(tables) == 0 {
		return fmt.Errorf("writing %s: no tables", path)
	}
	sc := tables[0].Schema()
	for i, t := range tables[1:] {
		if !t.Schema().Equal(sc) {
			return fmt.Errorf("writing %s: table %d's schema differs from the first's", path, i+1)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			err = fmt.Errorf("writing %s: %w", path, err)
		}
	}()
	bw := bufio.NewWriterSize(tmp, 1<<20)
	enc, err := newBatchWriter(bw, sc, format)
	if err != nil {
		return err
	}
	for _, t := range tables {
		if err := writeTable(enc, t); err != nil {
			enc.Close()
			return err
		}
	}
	if err := recordSources(enc, sources); err != nil {
		enc.Close()
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil { // CreateTemp makes it private
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// recordSources puts srcs in a Parquet file's key-value metadata; other
// formats have none.
func recordSources(enc encoder, srcs []storage.SourceFile) error {
	pw, ok := enc.(*pqarrow.FileWriter)
	if !ok {
		return nil
	}
	props := storage.SourceProps(srcs...)
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if err := pw.AppendKeyValueMetadata(k, props[k]); err != nil {
			return err
		}
	}
	return nil
}

// encoder is the part of the Arrow csv, IPC and Parquet writers used.
type encoder interface {
	Write(arrow.RecordBatch) error
	Close() error
}

func writeTable(out encoder, tbl arrow.Table) error {
	rdr := array.NewTableReader(tbl, -1)
	defer rdr.Release()
	for rdr.Next() {
		if err := out.Write(rdr.RecordBatch()); err != nil {
			return err
		}
	}
	return rdr.Err()
}

func newBatchWriter(w io.Writer, schema *arrow.Schema, format Format) (encoder, error) {
	switch format {
	case Parquet:
		return pqarrow.NewFileWriter(schema, w,
			parquet.NewWriterProperties(parquet.WithCompression(compress.Codecs.Zstd)),
			pqarrow.NewArrowWriterProperties(pqarrow.WithStoreSchema()))
	case CSV:
		return csvWriter{csv.NewWriter(w, schema, csv.WithHeader(true), csv.WithNullWriter(""),
			csv.WithCustomTypeConverter(rfc3339))}, nil
	case Arrow:
		return ipc.NewFileWriter(w, ipc.WithSchema(schema))
	default:
		return nil, fmt.Errorf("unknown table format %q (want %s, %s or %s)", format, Parquet, CSV, Arrow)
	}
}

// rfc3339 writes timestamp columns as RFC 3339 UTC times, which pandas,
// DuckDB and Excel all read; the Arrow default separates date and time
// with a space.
func rfc3339(typ arrow.DataType, col arrow.Array) ([]string, bool) {
	ts, ok := typ.(*arrow.TimestampType)
	if !ok {
		return nil, false
	}
	toTime, err := ts.GetToTimeFunc()
	if err != nil {
		return nil, false
	}
	vals := col.(*array.Timestamp)
	out := make([]string, vals.Len())
	for i := range out {
		if vals.IsValid(i) {
			out[i] = toTime(vals.Value(i)).UTC().Format(time.RFC3339Nano)
		}
	}
	return out, true
}

// csvWriter flushes on Close: the Arrow csv writer has no Close of its own.
type csvWriter struct{ *csv.Writer }

func (c csvWriter) Close() error { c.Flush(); return c.Error() }
