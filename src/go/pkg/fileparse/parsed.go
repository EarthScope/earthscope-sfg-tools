package fileparse

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// Row is a parsed row: one that knows its log source. Every earthscope row
// type is one, through its embedded schema.Row.
type Row interface {
	Source() fileid.LogSource
}

// ParseResults is everything parsed from one or more raw files (Paths),
// partitioned by row type and then by log source ({NOV770, RANGECMP5B_1},
// {NOV000, INSPVAA}). Fill it with Add or AddAll, and read it with Rows,
// Get, Sources or GetRows, or by row type with RowTypes, RowsOf and
// SourcesOf.
type ParseResults struct {
	// Paths are the raw files the rows were parsed from: one for a parse,
	// every file merged in (once each) for a Merge.
	Paths    []string
	FileType fileid.InputFileType

	// data[row type][src] holds the rows of that type and log source.
	data map[reflect.Type]map[fileid.LogSource][]Row
}

// NewParseResults is an empty ParseResults for the file at path, of
// fileType.
func NewParseResults(path string, fileType fileid.InputFileType) ParseResults {
	res := ParseResults{FileType: fileType}
	if path != "" {
		res.Paths = []string{path}
	}
	return res
}

// Add appends rows to res, each under its own (dynamic) type and log source,
// keeping their order within a log source.
func (res *ParseResults) Add(rows ...Row) {
	if len(rows) == 0 {
		return
	}
	if res.data == nil {
		res.data = map[reflect.Type]map[fileid.LogSource][]Row{}
	}
	for _, r := range rows {
		t := reflect.TypeOf(r)
		bySource := res.data[t]
		if bySource == nil {
			bySource = map[fileid.LogSource][]Row{}
			res.data[t] = bySource
		}
		src := r.Source()
		bySource[src] = append(bySource[src], r)
	}
}

// AddAll is Add for a slice of one row type, which Go cannot pass as
// ...Row directly.
func AddAll[R Row](res *ParseResults, rows []R) {
	boxed := make([]Row, len(rows))
	for i, r := range rows {
		boxed[i] = r
	}
	res.Add(boxed...)
}

// Merge appends every row of src to dst, under the same row type and log
// source, after dst's rows, and src's Paths that dst lacks to dst's Paths.
// dst's FileType is set to src's when empty. dst never shares a backing
// array with src, so later Adds to either leave the other alone.
func Merge(dst *ParseResults, src ParseResults) {
	if dst.FileType == "" {
		dst.FileType = src.FileType
	}
	for _, p := range src.Paths {
		if !slices.Contains(dst.Paths, p) {
			dst.Paths = append(dst.Paths, p)
		}
	}
	if len(src.data) == 0 {
		return
	}
	if dst.data == nil {
		dst.data = map[reflect.Type]map[fileid.LogSource][]Row{}
	}
	for t, bySource := range src.data {
		into := dst.data[t]
		if into == nil {
			into = map[fileid.LogSource][]Row{}
			dst.data[t] = into
		}
		for ls, rows := range bySource {
			// Clip dst's slice so its next append copies instead of writing
			// into src's spare capacity.
			into[ls] = append(slices.Clip(into[ls]), rows...)
		}
	}
}

// GetRows returns the rows of every type for the given log source, or an
// error if there are none.
func (res ParseResults) GetRows(logsource fileid.LogSource) (err error, rows []Row) {
	var out []Row
	for _, sourceMap := range res.data {
		out = append(out, sourceMap[logsource]...)
	}
	if len(out) == 0 {
		return fmt.Errorf("no rows found for log source %v", logsource), nil
	}
	return nil, out
}

// RowTypes are the row types res holds rows of, sorted by name.
func (res ParseResults) RowTypes() []reflect.Type {
	return slices.SortedFunc(maps.Keys(res.data), func(a, b reflect.Type) int {
		return strings.Compare(a.String(), b.String())
	})
}

// RowsOf is the rows of type t in res of log source src, or of every log
// source (in SourcesOf order) when src is fileid.AllLogSources, each
// source's rows in the order they were added; nil when res holds none. It is
// Rows for a caller that knows t only at run time.
func (res ParseResults) RowsOf(t reflect.Type, src fileid.LogSource) []Row {
	bySource := res.data[t]
	if !src.IsAll() {
		return bySource[src]
	}
	var out []Row
	for _, s := range sortedSources(bySource) {
		out = append(out, bySource[s]...)
	}
	return out
}

// SourcesOf are the log sources res holds rows of type t for, sorted. It is
// Sources for a caller that knows t only at run time.
func (res ParseResults) SourcesOf(t reflect.Type) []fileid.LogSource {
	return sortedSources(res.data[t])
}

// Get is the rows of type R in res, by log source; nil if res holds none.
func Get[R Row](res ParseResults) map[fileid.LogSource][]R {
	bySource := res.data[reflect.TypeFor[R]()]
	if bySource == nil {
		return nil
	}
	out := make(map[fileid.LogSource][]R, len(bySource))
	for src, rows := range bySource {
		typed := make([]R, len(rows))
		for i, r := range rows {
			typed[i] = r.(R)
		}
		out[src] = typed
	}
	return out
}

// Rows is the rows of type R in res of log source src, or of every log
// source (in Sources order) when src is fileid.AllLogSources.
func Rows[R Row](res ParseResults, src fileid.LogSource) []R {
	bySource := Get[R](res)
	if !src.IsAll() {
		return bySource[src]
	}
	var out []R
	for _, s := range sortedSources(bySource) {
		out = append(out, bySource[s]...)
	}
	return out
}

// Sources are the log sources res holds rows of type R for, sorted.
func Sources[R Row](res ParseResults) []fileid.LogSource {
	return sortedSources(Get[R](res))
}

func sortedSources[V any](m map[fileid.LogSource]V) []fileid.LogSource {
	return slices.SortedFunc(maps.Keys(m), func(a, b fileid.LogSource) int {
		if c := strings.Compare(string(a.FileType), string(b.FileType)); c != 0 {
			return c
		}
		return strings.Compare(string(a.LogType), string(b.LogType))
	})
}
