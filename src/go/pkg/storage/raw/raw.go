// Package raw is the Reader of the files sfg ingest takes: raw
// instrument files and Level 1 processing outputs, each parsed once through
// the parser registry (registry.Parsers) and hashed once, and yielded as one
// Batch per table its type feeds (registry.Tables); or the Parquet or CSV
// files of one table (Table), each one Batch, or its rows as one Arrow IPC
// stream (Stdin). Every row must be of the Selection's scope: parsers stamp
// it, and a table file with a row of another scope fails. With SourceStream,
// the product rows' streams also name the Level 0 stream they came from.
package raw

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/registry"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
)

// isTableFile reports whether path is a Parquet or CSV file by its extension.
func isTableFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".parquet" || ext == ".csv"
}

func fileTypes() []string {
	types := slices.Sorted(maps.Keys(registry.Parsers))
	out := make([]string, len(types))
	for i, fileType := range types {
		out[i] = string(fileType)
	}
	return out
}

// Reader reads the raw files at its inputs.
type Reader struct {
	inputs   []string
	types    []string         // upper-case file types to read; nil: all
	asGiven  bool             // named files are of the one type in types, whatever their name
	table    *schema.TableRef // read only Parquet or CSV files of this table
	input    fileid.LogSource // the products' source stream; zero for none
	stdin    io.Reader        // what the input "-" reads; nil for none
	stream   *ipc.Reader      // stdin's Arrow stream, its schema checked
	maxFiles int
	workers  int
}

// StdinPath is the input that names the Stdin stream.
const StdinPath = "-"

// Option changes how a Reader reads.
type Option func(*Reader)

// Types limits the Reader to the files of these file types (case-insensitive
// names, e.g. "DFOP00"): a directory input yields only their files, and a
// named file or glob match is read only if its name matches one of them.
func Types(types ...string) Option {
	return func(r *Reader) {
		for _, t := range types {
			r.types = append(r.types, strings.ToUpper(t))
		}
	}
}

// AsGiven makes a named file or glob match (not a directory's) of the one
// file type given with Types, whatever its name.
func AsGiven() Option { return func(r *Reader) { r.asGiven = true } }

// Table makes the Reader read only Parquet and CSV files of ref, as they
// are: every named file, and a directory's *.parquet and *.csv files.
func Table(ref schema.TableRef) Option { return func(r *Reader) { r.table = &ref } }

// Stdin makes the one input StdinPath the Table's rows as one Arrow IPC
// stream read from in, one Batch. NewReader reads the stream's schema and
// fails unless it has exactly the table's columns, each of its type, in any
// order.
func Stdin(in io.Reader) Option { return func(r *Reader) { r.stdin = in } }

// SourceStream records in every product row's stream EDID the Level 0 stream
// ls it was made from: network.station.campaign.product.file_type.log_source.
func SourceStream(ls fileid.LogSource) Option { return func(r *Reader) { r.input = ls } }

// MaxFiles reads at most n files of each type, in sorted order; 0 is all.
func MaxFiles(n int) Option { return func(r *Reader) { r.maxFiles = n } }

// Workers parses n files at once; 0 is one per CPU.
func Workers(n int) Option { return func(r *Reader) { r.workers = n } }

// NewReader makes a Reader of inputs: files, globs or directories. A
// directory yields the files anywhere under it (searched recursively,
// symlinked directories not followed) matching a file type's name pattern
// (registry.Patterns); other files there are ignored, and nothing outside the
// inputs is read. A file
// or glob match is of the file type its name matches (see
// fileparse.For), and a file of none is yielded as a Batch with
// storage.ErrSkipped. Files are read in sorted order, each once however
// often it is named, skipping the "._" files macOS writes on non-Mac
// volumes. It fails on no inputs, an invalid glob, or an Option naming a
// file type without parsers; the files themselves are found by Read.
func NewReader(inputs []string, opts ...Option) (*Reader, error) {
	if len(inputs) == 0 {
		return nil, errors.New("raw reader needs at least one input")
	}
	r := &Reader{inputs: inputs}
	for _, o := range opts {
		o(r)
	}
	if r.maxFiles < 0 {
		return nil, fmt.Errorf("max files %d: want 0 (all) or more", r.maxFiles)
	}
	if r.workers < 0 {
		return nil, fmt.Errorf("workers %d: want 0 (one per CPU) or more", r.workers)
	}
	if r.workers == 0 {
		r.workers = runtime.NumCPU()
	}
	for _, t := range r.types {
		if _, ok := registry.Parsers[fileid.InputFileType(t)]; !ok || len(registry.Tables(fileid.InputFileType(t))) == 0 {
			return nil, fmt.Errorf("file type %q: no parsers", t)
		}
	}
	if r.asGiven && len(r.types) != 1 {
		return nil, errors.New("AsGiven needs exactly one file type")
	}
	for _, in := range inputs {
		if _, err := filepath.Match(in, ""); err != nil {
			return nil, fmt.Errorf("input %s: %w", in, err)
		}
	}
	if r.stdin != nil {
		if r.table == nil || len(inputs) != 1 || inputs[0] != StdinPath {
			return nil, fmt.Errorf("Stdin needs a Table and the one input %q", StdinPath)
		}
		stream, err := ipc.NewReader(r.stdin)
		if err != nil {
			return nil, fmt.Errorf("standard input is not an Arrow IPC stream: %w", err)
		}
		if _, err := streamOrder(stream.Schema(), *r.table); err != nil {
			stream.Release()
			return nil, err
		}
		r.stream = stream
	}
	return r, nil
}

// streamOrder checks an Arrow stream's schema against ref's: the same
// columns, each of the same type, in any order. It returns, for each of
// ref's columns, the stream's column index.
func streamOrder(got *arrow.Schema, ref schema.TableRef) (order []int, err error) {
	want, err := ref.Def.ArrowSchema()
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, f := range want.Fields() {
		idx := got.FieldIndices(f.Name)
		switch {
		case len(idx) == 0:
			errs = append(errs, fmt.Errorf("missing column %s (%s)", f.Name, f.Type))
		case len(idx) > 1:
			errs = append(errs, fmt.Errorf("column %s is given %d times", f.Name, len(idx)))
		case !arrow.TypeEqual(got.Field(idx[0]).Type, f.Type):
			errs = append(errs, fmt.Errorf("column %s is %s, want %s", f.Name, got.Field(idx[0]).Type, f.Type))
		default:
			order = append(order, idx[0])
		}
	}
	for _, f := range got.Fields() {
		if len(want.FieldIndices(f.Name)) == 0 {
			errs = append(errs, fmt.Errorf("column %s is not a column of the table", f.Name))
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("the stream's schema is not %s's: %w", ref, errors.Join(errs...))
	}
	return order, nil
}

// readStream reads the rest of r's Arrow stream as one table of ref's
// schema.
func (r *Reader) readStream() (arrow.Table, error) {
	want, err := r.table.Def.ArrowSchema()
	if err != nil {
		return nil, err
	}
	order, err := streamOrder(r.stream.Schema(), *r.table)
	if err != nil {
		return nil, err
	}
	var recs []arrow.RecordBatch
	defer func() {
		for _, rec := range recs {
			rec.Release()
		}
	}()
	for r.stream.Next() {
		rec := r.stream.RecordBatch()
		cols := make([]arrow.Array, len(order))
		for i, j := range order {
			cols[i] = rec.Column(j)
		}
		recs = append(recs, array.NewRecordBatch(want, cols, rec.NumRows()))
	}
	if err := r.stream.Err(); err != nil {
		return nil, fmt.Errorf("reading the Arrow stream: %w", err)
	}
	return array.NewTableFromRecords(want, recs), nil
}

// Tables are the tables the Reader's file types feed, in declaration
// order, or its Table.
func (r *Reader) Tables() []schema.TableRef {
	if r.table != nil {
		return []schema.TableRef{*r.table}
	}
	var out []schema.TableRef
	for _, ref := range earthscope.SFG.Refs() {
		for _, ft := range slices.Sorted(maps.Keys(registry.Parsers)) {
			if r.reads(string(ft)) && slices.ContainsFunc(registry.Tables(ft), func(t schema.TableRef) bool { return sameRef(t, ref) }) {
				out = append(out, ref)
				break
			}
		}
	}
	return out
}

func sameRef(a, b schema.TableRef) bool { return a.Database == b.Database && a.Def.Name == b.Def.Name }

func (r *Reader) reads(fileType string) bool {
	return r.types == nil || slices.Contains(r.types, fileType)
}

type file struct{ path, fileType string }

// files expands the inputs: the files to parse by type then path, or (with
// Table) the table files by path, with the qualified name of the table as
// file type; and the named files of no type.
func (r *Reader) files() (found []file, skipped []string, err error) {
	byType := map[string][]string{}
	var tables []string
	types := r.types
	if types == nil {
		types = fileTypes()
	}
	isTable := func(path string) bool { return r.table != nil && isTableFile(path) }
	for _, in := range r.inputs {
		info, serr := os.Stat(in)
		var named []string
		switch {
		case r.stream != nil:
			named = []string{in} // StdinPath, not a file
		case serr == nil && info.IsDir():
			werr := filepath.WalkDir(in, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				if r.table != nil {
					if isTable(path) {
						tables = append(tables, path)
					}
					return nil
				}
				for _, ft := range types {
					pat := registry.Patterns[fileid.InputFileType(ft)]
					if ok, _ := filepath.Match(pat, d.Name()); ok && pat != "" {
						byType[ft] = append(byType[ft], path)
						break
					}
				}
				return nil
			})
			if werr != nil {
				return nil, nil, fmt.Errorf("input %s: %w", in, werr)
			}
			continue
		case strings.ContainsAny(in, "*?["):
			if named, err = filepath.Glob(in); err != nil {
				return nil, nil, fmt.Errorf("input %s: %w", in, err)
			}
		case serr != nil:
			return nil, nil, serr
		default:
			named = []string{in}
		}
		for _, path := range named {
			ft := ""
			switch {
			case r.table != nil:
				tables = append(tables, path) // as given, whatever its name
				continue
			case r.asGiven:
				ft = r.types[0]
			default:
				if t, err := registry.For(path); err == nil && slices.Contains(types, string(t)) {
					ft = string(t)
				}
			}
			if ft == "" {
				skipped = append(skipped, path)
				continue
			}
			byType[ft] = append(byType[ft], path)
		}
	}
	// Directories and the "._" AppleDouble files macOS writes beside files
	// on non-Mac volumes are not files to parse.
	drop := func(p string) bool {
		fi, err := os.Stat(p)
		return strings.HasPrefix(filepath.Base(p), "._") || (err == nil && fi.IsDir())
	}
	for _, ft := range types {
		paths := slices.DeleteFunc(byType[ft], drop)
		slices.Sort(paths)
		paths = slices.Compact(paths)
		if r.maxFiles > 0 && len(paths) > r.maxFiles {
			paths = paths[:r.maxFiles]
		}
		for _, p := range paths {
			found = append(found, file{p, ft})
		}
	}
	tables = slices.DeleteFunc(tables, drop)
	slices.Sort(tables)
	for _, p := range slices.Compact(tables) {
		found = append(found, file{p, r.table.String()})
	}
	skipped = slices.DeleteFunc(skipped, drop)
	slices.Sort(skipped)
	skipped = slices.Compact(skipped)
	if len(found) == 0 && len(skipped) == 0 {
		what := strings.Join(types, ", ")
		if r.table != nil {
			what = "Parquet or CSV"
		}
		return nil, nil, fmt.Errorf("no %s files at %s", what, strings.Join(r.inputs, " "))
	}
	return found, skipped, nil
}

// job is one file to parse, building the tables of tables (each of src, one
// log source or fileid.AllLogSources), or one table file to read (table
// set).
type job struct {
	path     string
	fileType fileid.InputFileType
	tables   []tableSel       // what to build from the one parse, in order
	table    *schema.TableRef // the table file's table; tables is unused
	input    fileid.LogSource // the products' source stream; zero for none
	// stream reads the table from the Reader's Arrow stream instead of a
	// file at path.
	stream func() (arrow.Table, error)
}

// tableSel is one Batch a parse makes: ref's rows of src.
type tableSel struct {
	ref schema.TableRef
	src fileid.LogSource
}

// refs are the tables of the Batches j makes, in order.
func (j job) refs() []schema.TableRef {
	if j.table != nil {
		return []schema.TableRef{*j.table}
	}
	out := make([]schema.TableRef, len(j.tables))
	for i, t := range j.tables {
		out[i] = t.ref
	}
	return out
}

// jobs lists what to parse for found: each file once, building each table of
// its type (registry.Tables) that is in sel.Tables (all when empty). Per file
// type, the entries of sel.LogSources of that type with a name pick the log
// sources: a table is built once per entry its Sources list, and not at all if
// none is. With no such entry it is built once from every log source. A file
// with nothing to build is not parsed.
func (r *Reader) jobs(found []file, sel storage.Selection) []job {
	var out []job
	for _, f := range found {
		if r.table != nil {
			if len(sel.Tables) == 0 || slices.ContainsFunc(sel.Tables, func(t schema.TableRef) bool { return sameRef(t, *r.table) }) {
				j := job{path: f.path, fileType: fileid.InputFileType(f.fileType), table: r.table, input: r.input}
				if r.stream != nil {
					j.stream = r.readStream
				}
				out = append(out, j)
			}
			continue
		}
		ft := fileid.InputFileType(f.fileType)
		var named []fileid.LogSource
		for _, ls := range sel.LogSources {
			if ls.FileType == ft && ls.LogType != "" {
				named = append(named, ls)
			}
		}
		j := job{path: f.path, fileType: ft, input: r.input}
		for _, ref := range registry.Tables(ft) {
			if len(sel.Tables) > 0 && !slices.ContainsFunc(sel.Tables, func(t schema.TableRef) bool { return sameRef(t, ref) }) {
				continue
			}
			if len(named) == 0 {
				j.tables = append(j.tables, tableSel{ref, fileid.AllLogSources})
				continue
			}
			for _, ls := range named {
				if slices.Contains(ref.Def.Sources, ls) {
					j.tables = append(j.tables, tableSel{ref, ls})
				}
			}
		}
		if len(j.tables) > 0 {
			out = append(out, j)
		}
	}
	return out
}

// Read parses the files, up to the Reader's workers at once and at most
// twice that many parsed files waiting to be taken, and yields each file's
// Batches (one per table it feeds) in file order. Files of no known type come
// first, as Batches with ErrSkipped; a file that fails to parse is one Batch
// per table with its error, and the run goes on.
//
// Of sel it honours Tables (the tables built), LogSources with a Name (the
// streams built; see jobs) and Scope, which stamps every row and is not
// checked against the files. It refuses, before reading, what it cannot
// honour (storage.Selection.Check): a Window, Columns, FileNames, or a
// LogSource without a Name.
func (r *Reader) Read(ctx context.Context, sel storage.Selection, yield func(storage.Batch) error) error {
	if err := sel.Check("raw"); err != nil {
		return err
	}
	found, skipped, err := r.files()
	if err != nil {
		return err
	}
	for _, path := range skipped {
		if err := yield(storage.Batch{Source: &storage.SourceFile{Path: path}, Err: storage.ErrSkipped}); err != nil {
			return err
		}
	}
	js := r.jobs(found, sel)

	ctx, cancel := context.WithCancel(ctx)
	results := make([]chan []storage.Batch, len(js))
	for i := range results {
		results[i] = make(chan []storage.Batch, 1)
	}
	ahead := make(chan struct{}, 2*r.workers) // parsing or parsed, not yet taken
	busy := make(chan struct{}, r.workers)    // parsing
	var wg sync.WaitGroup
	dispatched := make(chan struct{})
	go func() {
		defer close(dispatched)
		for i, j := range js {
			select {
			case ahead <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				busy <- struct{}{}
				var bs []storage.Batch
				if err := ctx.Err(); err != nil {
					for _, ref := range j.refs() {
						bs = append(bs, storage.Batch{Ref: ref, Err: err})
					}
				} else {
					bs = j.run(ctx, sel.Scope)
				}
				<-busy
				results[i] <- bs
			}()
		}
	}()
	// pending are the Batches of the file being yielded that yield has not
	// taken yet.
	var pending []storage.Batch
	// On return, stop dispatching, wait for the parses under way and release
	// what nobody took.
	defer func() {
		cancel()
		<-dispatched
		wg.Wait()
		release(pending)
		for _, ch := range results {
			select {
			case bs := <-ch:
				release(bs)
			default:
			}
		}
	}()
	for i := range js {
		select {
		case pending = <-results[i]:
		case <-ctx.Done():
			return ctx.Err()
		}
		<-ahead
		for len(pending) > 0 {
			b := pending[0]
			if b.Err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
			pending = pending[1:]
			if err := yield(b); err != nil {
				return err // yield owns b.Table, whatever it returns
			}
		}
	}
	return nil
}

// release releases the tables of bs.
func release(bs []storage.Batch) {
	for _, b := range bs {
		if b.Table != nil {
			b.Table.Release()
		}
	}
}

// run parses j's file once and builds each of its tables, or reads its
// table file and checks every row is of scope; and hashes the file once. A
// file that fails to parse or hash is one failed Batch per table.
func (j job) run(ctx context.Context, scope fileid.Scope) []storage.Batch {
	fail := func(ref schema.TableRef, err error) storage.Batch {
		return storage.Batch{Ref: ref, Source: &storage.SourceFile{Path: j.path, FileType: string(j.fileType)},
			Err: fmt.Errorf("%s: %w", ref.Def.Name, err)}
	}
	if j.table != nil {
		var tbl arrow.Table
		var err error
		if j.stream != nil {
			tbl, err = j.stream()
		} else {
			tbl, err = files.ReadTableFile(ctx, j.path, *j.table)
		}
		if err == nil {
			if err = inScope(tbl, scope); err != nil {
				tbl.Release()
			}
		}
		if err == nil {
			tbl, err = j.stamp(tbl, scope)
		}
		if err != nil {
			return []storage.Batch{fail(*j.table, err)}
		}
		src := storage.SourceFile{Path: j.path} // a stream has no file to hash
		if j.stream == nil {
			if src, err = storage.HashFile(j.path); err != nil {
				tbl.Release()
				return []storage.Batch{fail(*j.table, err)}
			}
		}
		src.FileType = string(j.fileType)
		return []storage.Batch{{Ref: *j.table, Table: tbl, Source: &src}}
	}

	out := make([]storage.Batch, 0, len(j.tables))
	res, err := registry.Parsers[j.fileType](j.path)
	if err != nil {
		for _, t := range j.tables {
			out = append(out, fail(t.ref, err))
		}
		return out
	}
	src, hashErr := storage.HashFile(j.path)
	src.FileType = string(j.fileType)
	for _, t := range j.tables {
		tbl, err := registry.Build(res, t.ref, t.src, scope)
		if err == nil {
			tbl, err = j.stamp(tbl, scope)
		}
		if err == nil && hashErr != nil {
			tbl.Release()
			err = hashErr
		}
		if err != nil {
			out = append(out, fail(t.ref, err))
			continue
		}
		s := src
		out = append(out, storage.Batch{Ref: t.ref, Table: tbl, Source: &s})
	}
	return out
}

// stamp is tbl with each product row's stream naming j's source stream
// (withSourceStream), or tbl itself when j has none. It releases tbl when it
// returns another table or an error.
func (j job) stamp(tbl arrow.Table, scope fileid.Scope) (arrow.Table, error) {
	if j.input.FileType == "" {
		return tbl, nil
	}
	stamped, err := withSourceStream(tbl, scope, j.input)
	tbl.Release()
	return stamped, err
}

// inScope fails unless every row of tbl has a stream_edid of scope's
// streams (network.station.campaign. followed by its own fields), naming the
// first stream that is not.
func inScope(tbl arrow.Table, scope fileid.Scope) error {
	idx := tbl.Schema().FieldIndices(schema.StreamEDID)
	if len(idx) != 1 {
		return fmt.Errorf("want one %s column, have %d", schema.StreamEDID, len(idx))
	}
	prefix := strings.Join([]string{scope.Network, scope.Station, scope.Campaign}, fileid.Sep) + fileid.Sep
	for _, chunk := range tbl.Column(idx[0]).Data().Chunks() {
		col, ok := chunk.(*array.String)
		if !ok {
			return fmt.Errorf("%s is %s, want a string column", schema.StreamEDID, chunk.DataType())
		}
		for i := range col.Len() {
			if col.IsNull(i) {
				return fmt.Errorf("a row has a null %s", schema.StreamEDID)
			}
			if v := col.Value(i); !strings.HasPrefix(v, prefix) {
				return fmt.Errorf("rows of stream %s are not of --scope %s/%s/%s", v, scope.Network, scope.Station, scope.Campaign)
			}
		}
	}
	return nil
}

// withSourceStream returns tbl with each row's product stream
// network.station.campaign.product extended by input's
// .file_type.log_source. A row already naming input is kept; one naming
// another source stream is an error.
func withSourceStream(tbl arrow.Table, scope fileid.Scope, input fileid.LogSource) (arrow.Table, error) {
	idx := tbl.Schema().FieldIndices(schema.StreamEDID)
	if len(idx) != 1 {
		return nil, fmt.Errorf("want one %s column, have %d", schema.StreamEDID, len(idx))
	}
	prefix := strings.Join([]string{scope.Network, scope.Station, scope.Campaign}, fileid.Sep) + fileid.Sep
	suffix := fileid.Sep + input.String()
	col := tbl.Column(idx[0])
	var chunks []arrow.Array
	defer func() {
		for _, c := range chunks {
			c.Release()
		}
	}()
	for _, chunk := range col.Data().Chunks() {
		in, ok := chunk.(*array.String)
		if !ok {
			return nil, fmt.Errorf("%s is %s, want a string column", schema.StreamEDID, chunk.DataType())
		}
		b := array.NewStringBuilder(memory.DefaultAllocator)
		for i := range in.Len() {
			v := in.Value(i)
			product, rest, _ := strings.Cut(strings.TrimPrefix(v, prefix), fileid.Sep)
			switch {
			case in.IsNull(i) || !strings.HasPrefix(v, prefix) || product == "":
				b.Release()
				return nil, fmt.Errorf("row stream %q is not a product stream of --scope %s/%s/%s", v, scope.Network, scope.Station, scope.Campaign)
			case rest == "":
				b.Append(v + suffix)
			case fileid.Sep+rest == suffix:
				b.Append(v)
			default:
				b.Release()
				return nil, fmt.Errorf("rows of stream %s name another source stream than %s", v, input)
			}
		}
		chunks = append(chunks, b.NewArray())
		b.Release()
	}
	stamped := arrow.NewChunked(col.DataType(), chunks)
	defer stamped.Release()
	cols := make([]arrow.Column, tbl.NumCols())
	for i := range cols {
		if i == idx[0] {
			cols[i] = *arrow.NewColumn(col.Field(), stamped)
		} else {
			cols[i] = *tbl.Column(i)
		}
	}
	out := array.NewTable(tbl.Schema(), cols, tbl.NumRows())
	for i := range cols {
		if i == idx[0] {
			cols[i].Release()
		}
	}
	return out, nil
}
