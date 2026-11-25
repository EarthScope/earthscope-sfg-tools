// Package parsed holds ParseResults, what a format package's Parse returns:
// every row parsed from one raw file, partitioned by row type and then by
// log source. It knows nothing of Arrow, Iceberg or tables.
package parsed

import (
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
)

// Row is a parsed row: one that knows its log source. Every earthscope row
// type is one, through its embedded schema.Row.
type Row interface {
	Source() edid.LogSource
}

// ParseResults is everything parsed from one file, partitioned by row type
// and then by log source ({NOV770, RANGECMP5B_1}, {NOV000, INSPVAA}). Fill it
// with Add and read it with Get or Rows.
type ParseResults struct {
	Path     string
	FileType string // e.g. NOV770

	// data[reflect.TypeFor[R]()][src] is a []R.
	data map[reflect.Type]map[edid.LogSource]any
}

// New is an empty ParseResults for the file at path, of fileType.
func New(path, fileType string) ParseResults {
	return ParseResults{Path: path, FileType: fileType}
}

// Add appends rows to res under R, each under its own log source, keeping
// their order within a log source.
func Add[R Row](res *ParseResults, rows ...R) {
	if len(rows) == 0 {
		return
	}
	if res.data == nil {
		res.data = map[reflect.Type]map[edid.LogSource]any{}
	}
	t := reflect.TypeFor[R]()
	bySource := res.data[t]
	if bySource == nil {
		bySource = map[edid.LogSource]any{}
		res.data[t] = bySource
	}
	for _, r := range rows {
		src := r.Source()
		prev, _ := bySource[src].([]R)
		bySource[src] = append(prev, r)
	}
}

// Merge appends every row of src to dst, under the same row type and log
// source, after dst's rows. dst's Path is kept; its FileType is set to src's
// when empty. dst never shares a backing array with src, so later Adds to
// either leave the other alone.
func Merge(dst *ParseResults, src ParseResults) {
	if dst.FileType == "" {
		dst.FileType = src.FileType
	}
	if len(src.data) == 0 {
		return
	}
	if dst.data == nil {
		dst.data = map[reflect.Type]map[edid.LogSource]any{}
	}
	for t, bySource := range src.data {
		into := dst.data[t]
		if into == nil {
			into = map[edid.LogSource]any{}
			dst.data[t] = into
		}
		for ls, rows := range bySource {
			v := reflect.ValueOf(rows)
			if prev, ok := into[ls]; ok {
				into[ls] = reflect.AppendSlice(reflect.ValueOf(prev), v).Interface()
				continue
			}
			// Cap at length: dst's next append copies instead of writing
			// into src's spare capacity.
			into[ls] = v.Slice3(0, v.Len(), v.Len()).Interface()
		}
	}
}

// Get is the rows of type R in res, by log source; nil if res holds none.
func Get[R Row](res ParseResults) map[edid.LogSource][]R {
	bySource := res.data[reflect.TypeFor[R]()]
	if bySource == nil {
		return nil
	}
	out := make(map[edid.LogSource][]R, len(bySource))
	for src, rows := range bySource {
		out[src] = rows.([]R)
	}
	return out
}

// Rows is the rows of type R in res of log source src, or of every log
// source (in Sources order) when src is edid.AllLogSources.
func Rows[R Row](res ParseResults, src edid.LogSource) []R {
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
func Sources[R Row](res ParseResults) []edid.LogSource {
	return sortedSources(Get[R](res))
}

func sortedSources[V any](m map[edid.LogSource]V) []edid.LogSource {
	return slices.SortedFunc(maps.Keys(m), func(a, b edid.LogSource) int {
		if c := strings.Compare(a.FileType, b.FileType); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
}
