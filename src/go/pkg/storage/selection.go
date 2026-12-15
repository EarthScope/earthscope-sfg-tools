package storage

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/apache/iceberg-go"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// Selection picks the rows to read. Scope.Network is required; Station and
// Campaign narrow it, and Campaign needs Station.
//
// Tables are the tables to read (empty: all the Reader has). LogSources pick
// streams (see fileid.Stream) and need the full scope: a LogSource with a
// LogType is one stream, one with only a FileType all that file type's
// streams; empty means every stream of the scope. In a derived table (Level
// 1/2) the FileType is the product, e.g. PRIDE, and there is no LogType (see
// fileid.Product). Scope and LogSources both match a prefix of stream_edid,
// the table's only identity column, which it is partitioned on.
//
// Window bounds the table's TimeColumn, both ends inclusive; nil is
// unbounded, and Min of math.MinInt64 or Max of math.MaxInt64 leaves that
// end open. For gnss_observations the time column is time_gpst, GPS time.
// Columns are the columns to read, in this order; all, in table order, when
// empty. FileNames picks rows whose file_name (FileNameColumn) is one of
// these (empty: any), e.g. a RINEX file's rows in rinex_qc; a table without
// a file_name column is an error.
//
// A Reader that cannot serve a field refuses a selection that sets it (see
// Check); it never ignores one.
type Selection struct {
	Scope      fileid.Scope
	Tables     []schema.TableRef
	LogSources []fileid.LogSource
	Columns    []string
	Window     *Window
	FileNames  []string
}

// FileNameColumn is the column Selection.FileNames matches.
const FileNameColumn = "file_name"

// ErrSelection is wrapped by the error of a backend that cannot serve a
// selection: a Reader refusing a field it does not serve (Check), or a
// Writer given rows it cannot hold together (e.g. two streams in one RINEX
// file). It is the caller's selection to narrow, not a failure of the data.
var ErrSelection = errors.New("selection not served")

// A Field is a part of a Selection that not every Reader serves.
type Field int

const (
	FieldWindow    Field = iota // Window
	FieldColumns                // Columns
	FieldFileNames              // FileNames
	FieldFileType               // a LogSource with a FileType and no LogType
)

// selectionError is a refusal: its text is msg, and it is an ErrSelection.
type selectionError struct{ msg string }

func (e *selectionError) Error() string        { return e.msg }
func (e *selectionError) Is(target error) bool { return target == ErrSelection }

// Check returns an error wrapping ErrSelection, naming reader, if s sets a
// field that serves does not list (the first such, in Field order); nil if
// the reader serves everything s sets. Scope, Tables and LogSources with a
// LogType every Reader serves.
func (s Selection) Check(reader string, serves ...Field) error {
	refuse := func(f Field) bool {
		for _, ok := range serves {
			if ok == f {
				return false
			}
		}
		return true
	}
	switch {
	case s.Window != nil && refuse(FieldWindow):
		return &selectionError{reader + " reader: a selection by time window is not supported"}
	case len(s.Columns) > 0 && refuse(FieldColumns):
		return &selectionError{reader + " reader: a selection of columns is not supported"}
	case len(s.FileNames) > 0 && refuse(FieldFileNames):
		return &selectionError{reader + " reader: a selection by file name is not supported"}
	}
	if refuse(FieldFileType) {
		for _, ls := range s.LogSources {
			if ls.LogType == "" {
				return &selectionError{fmt.Sprintf("%s reader: log source %q has no name: select one stream (file type and name)", reader, ls.FileType)}
			}
		}
	}
	return nil
}

// streamTerm is one stream_edid test of a Selection: a prefix (ending in
// fileid.Sep) or, with exact, one whole stream.
type streamTerm struct {
	value string
	exact bool
}

// streamTerms checks the scope and log sources and returns the stream_edid
// tests they stand for, any one of which selects a row.
func (s Selection) streamTerms() ([]streamTerm, error) {
	sc := s.Scope
	switch {
	case sc.Network == "":
		return nil, errors.New("selection needs a network")
	case sc.Campaign != "" && sc.Station == "":
		return nil, errors.New("selection by campaign needs a station")
	case len(s.LogSources) > 0 && sc.Campaign == "":
		return nil, errors.New("selection by log source needs the full scope (network, station, campaign)")
	}
	if len(s.LogSources) == 0 {
		prefix := sc.Network + fileid.Sep
		for _, part := range []string{sc.Station, sc.Campaign} {
			if part != "" {
				prefix += part + fileid.Sep
			}
		}
		return []streamTerm{{value: prefix}}, nil
	}
	var terms []streamTerm
	for _, ls := range s.LogSources {
		switch {
		case ls.FileType == "":
			return nil, errors.New("selection by log source needs its file type")
		case ls.LogType == "":
			// Every log source of a file type, or a product's one stream.
			base := fileid.NewStream(sc, fileid.LogSource{FileType: ls.FileType}).String()
			terms = append(terms, streamTerm{value: base, exact: true}, streamTerm{value: base + fileid.Sep})
		default:
			terms = append(terms, streamTerm{value: fileid.NewStream(sc, ls).String(), exact: true})
		}
	}
	return terms, nil
}

// StreamMatcher is the Scope and LogSources of s as a test on a stream_edid,
// for a Reader that filters rows itself. It reports the same errors as
// Filter does.
func (s Selection) StreamMatcher() (func(stream string) bool, error) {
	terms, err := s.streamTerms()
	if err != nil {
		return nil, err
	}
	return func(stream string) bool {
		for _, term := range terms {
			if term.exact && stream == term.value || !term.exact && strings.HasPrefix(stream, term.value) {
				return true
			}
		}
		return false
	}, nil
}

// Filter is s (Scope, LogSources, FileNames and Window) as a row filter on
// the table def.
func (s Selection) Filter(def schema.TableDef) (iceberg.BooleanExpression, error) {
	terms, err := s.streamTerms()
	if err != nil {
		return nil, err
	}
	edid := iceberg.Reference(schema.StreamEDID)
	var ors []iceberg.BooleanExpression
	for _, term := range terms {
		if term.exact {
			ors = append(ors, iceberg.EqualTo(edid, term.value))
		} else {
			ors = append(ors, hasPrefix(edid, term.value))
		}
	}
	var predicates []iceberg.BooleanExpression
	switch len(ors) {
	case 1:
		predicates = append(predicates, ors[0])
	default:
		predicates = append(predicates, iceberg.NewOr(ors[0], ors[1], ors[2:]...))
	}
	if len(s.FileNames) > 0 {
		if _, ok := def.Schema.FindFieldByName(FileNameColumn); !ok {
			return nil, fmt.Errorf("%s has no %s column to select by file name", def.Name, FileNameColumn)
		}
		fn := iceberg.Reference(FileNameColumn)
		var names []iceberg.BooleanExpression
		for _, name := range s.FileNames {
			names = append(names, iceberg.EqualTo(fn, name))
		}
		if len(names) == 1 {
			predicates = append(predicates, names[0])
		} else {
			predicates = append(predicates, iceberg.NewOr(names[0], names[1], names[2:]...))
		}
	}
	if w := s.Window; w != nil {
		if w.Min != math.MinInt64 {
			predicates = append(predicates, iceberg.GreaterThanEqual(
				iceberg.Reference(def.TimeColumn), iceberg.Timestamp(w.Min)))
		}
		if w.Max != math.MaxInt64 {
			predicates = append(predicates, iceberg.LessThanEqual(
				iceberg.Reference(def.TimeColumn), iceberg.Timestamp(w.Max)))
		}
	}
	if len(predicates) == 1 {
		return predicates[0], nil
	}
	return iceberg.NewAnd(predicates[0], predicates[1], predicates[2:]...), nil
}

// hasPrefix matches strings starting with prefix, which ends in fileid.Sep.
// It is the range [prefix, prefix with its last byte raised by one), since
// iceberg-go scans do not implement starts_with; the range also prunes data
// files by their column bounds.
func hasPrefix(ref iceberg.UnboundTerm, prefix string) iceberg.BooleanExpression {
	upper := prefix[:len(prefix)-1] + string(prefix[len(prefix)-1]+1)
	return iceberg.NewAnd(iceberg.GreaterThanEqual(ref, prefix), iceberg.LessThan(ref, upper))
}
