package files

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

type pendingFile struct {
	ref     schema.TableRef
	tables  []arrow.Table
	sources []storage.SourceFile
	path    string
}

// Writer buffers batches and writes them as files at Close: by default one
// file per table and source, <dir>/<database>/<table>/<source name>.<ext>
// (part-00000 with no source), the layout the Reader reads; with Named, one
// file per table, directly in dir, named for what it holds.
type Writer struct {
	dir    string
	format Format
	named  bool
	scope  fileid.Scope
	prefix string

	mu      sync.Mutex
	pending map[string]*pendingFile
	order   []string // pending's keys, in first-written order
	used    map[string]bool
	outputs []storage.Output
	closed  bool
}

// A WriterOption changes how a Writer names its files.
type WriterOption func(*Writer)

// Named makes the Writer write one file per table, directly in its
// directory, named
//
//	[<prefix>_]<NET>[.<STA>[.<CAMP>]].<table>.<first>-<last>.<ext>
//
// with scope's parts as given, the table's name without its database, and
// the span of the rows written by the table's time column, in UTC to the
// minute (20250601T0000Z). A file already there is replaced, and logged.
func Named(scope fileid.Scope, prefix string) WriterOption {
	return func(w *Writer) { w.named, w.scope, w.prefix = true, scope, prefix }
}

func NewWriter(dir string, format Format, opts ...WriterOption) (*Writer, error) {
	switch format {
	case CSV, Parquet, Arrow:
	default:
		return nil, fmt.Errorf("unknown table format %q (want %s, %s or %s)", format, Parquet, CSV, Arrow)
	}
	if dir == "" {
		return nil, fmt.Errorf("files writer needs a directory")
	}
	w := &Writer{dir: dir, format: format, pending: map[string]*pendingFile{}, used: map[string]bool{}}
	for _, o := range opts {
		o(w)
	}
	return w, nil
}

// spanName is the name of a Named file of ref holding tables.
func (w *Writer) spanName(ref schema.TableRef, tables []arrow.Table) (string, error) {
	var first, last time.Time
	for _, tbl := range tables {
		idx := tbl.Schema().FieldIndices(ref.Def.TimeColumn)
		if len(idx) != 1 {
			return "", fmt.Errorf("%s: no time column %q to name the file by", ref, ref.Def.TimeColumn)
		}
		typ, ok := tbl.Schema().Field(idx[0]).Type.(*arrow.TimestampType)
		if !ok {
			return "", fmt.Errorf("%s: time column %q is %s, not a timestamp", ref, ref.Def.TimeColumn, tbl.Schema().Field(idx[0]).Type)
		}
		toTime, err := typ.GetToTimeFunc()
		if err != nil {
			return "", err
		}
		for _, chunk := range tbl.Column(idx[0]).Data().Chunks() {
			col := chunk.(*array.Timestamp)
			for i := range col.Len() {
				if col.IsNull(i) {
					continue
				}
				t := toTime(col.Value(i)).UTC()
				if first.IsZero() || t.Before(first) {
					first = t
				}
				if last.IsZero() || t.After(last) {
					last = t
				}
			}
		}
	}
	if first.IsZero() {
		return "", fmt.Errorf("%s: no row has a %s to name the file by", ref, ref.Def.TimeColumn)
	}
	const minute = "20060102T1504Z"
	parts := []string{w.scope.Network}
	for _, p := range []string{w.scope.Station, w.scope.Campaign} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	parts = append(parts, ref.Def.Name, first.Format(minute)+"-"+last.Format(minute), w.format.Ext())
	name := strings.Join(parts, fileid.Sep)
	if w.prefix != "" {
		name = w.prefix + "_" + name
	}
	return name, nil
}

func (*Writer) Accepts(schema.TableRef) bool { return true }

func (w *Writer) Write(_ context.Context, b storage.Batch) error {
	if b.Table == nil {
		return fmt.Errorf("%s: batch has no table", b.Ref)
	}
	if b.Table.NumRows() == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return fmt.Errorf("%s: write after close", b.Ref)
	}
	dir := filepath.Join(w.dir, b.Ref.Database, b.Ref.Def.Name)
	sourcePath := ""
	if b.Source != nil && !w.named {
		sourcePath = b.Source.Path
	}
	key := dir + "\x00" + sourcePath
	p := w.pending[key]
	if p == nil && w.named {
		p = &pendingFile{ref: b.Ref} // named at Close, by its rows' span
		w.pending[key] = p
		w.order = append(w.order, key)
	}
	if p == nil {
		stem := "part-00000"
		if sourcePath != "" {
			base := filepath.Base(sourcePath)
			stem = strings.TrimSuffix(base, filepath.Ext(base))
		}
		path := filepath.Join(dir, stem+"."+w.format.Ext())
		for i := 2; w.used[path]; i++ {
			path = filepath.Join(dir, fmt.Sprintf("%s-%d.%s", stem, i, w.format.Ext()))
		}
		w.used[path] = true
		p = &pendingFile{ref: b.Ref, path: path}
		w.pending[key] = p
		w.order = append(w.order, key)
	}
	b.Table.Retain()
	p.tables = append(p.tables, b.Table)
	if b.Source != nil {
		found := false
		for _, source := range p.sources {
			if source == *b.Source {
				found = true
				break
			}
		}
		if !found {
			p.sources = append(p.sources, *b.Source)
		}
	}
	return nil
}

// Close writes the pending files and returns them; a second Close returns
// the same files.
func (w *Writer) Close() ([]storage.Output, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return slices.Clone(w.outputs), nil
	}
	w.closed = true
	defer func() {
		for _, p := range w.pending {
			for _, table := range p.tables {
				table.Release()
			}
		}
		w.pending = nil
	}()
	for _, key := range w.order {
		p := w.pending[key]
		if w.named {
			name, err := w.spanName(p.ref, p.tables)
			if err != nil {
				return slices.Clone(w.outputs), err
			}
			p.path = filepath.Join(w.dir, name)
			if _, err := os.Stat(p.path); err == nil {
				slog.Info("replaced", "path", p.path)
			}
		}
		var rows int64
		for _, table := range p.tables {
			rows += table.NumRows()
		}
		if err := WriteFile(p.path, w.format, p.tables, p.sources...); err != nil {
			return slices.Clone(w.outputs), err
		}
		out := storage.Output{Ref: p.ref, Path: p.path, Rows: rows}
		if info, err := os.Stat(p.path); err == nil {
			out.Bytes = info.Size()
		}
		w.outputs = append(w.outputs, out)
	}
	return slices.Clone(w.outputs), nil
}
