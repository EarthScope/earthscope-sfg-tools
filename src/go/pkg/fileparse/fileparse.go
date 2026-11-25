// Package fileparse is the registry of the Level 0 parsers,
// Registry[file type][table name], and the detection of a raw file's type from
// its name (For).
//
// The parsing itself is in one subpackage per format (ahrs00, ctd, dfop00,
// gnss00, nov000, nov770, qcpin, tcvr00). Each reads one file, once, with a
// function of the form
//
//	func(path string) (parsed.ParseResults, error)
//
// returning every row the file holds, of every row type, by log source; each
// row carries its LogSource, and nothing touches Arrow. Rows pairs such a
// function with one table, whose Build stamps stream_edid =
// edid.Stream(scope, row.LogSource); Registry lists the pairs. Finding the
// files is the caller's job.
//
// The decoders shared by several formats are in novatel (NovAtel logs),
// internal/gpsa (Sonardyne GPSA packets), internal/sv3 (SV3 events, shared by
// DFOP00 and QCPIN) and internal/rowutil.
package fileparse

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ahrs00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ctd"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/dfop00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/gnss00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov000"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov770"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/parsed"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/qcpin"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/tcvr00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// ErrUnknownLogSource is wrapped by Parser.Parse when asked for a log source
// its table does not list for the parser's file type.
var ErrUnknownLogSource = errors.New("log source not produced by this parser")

// ParseFunc is one Registry entry: a format package's parse function paired
// with the table its rows are for. Make one with Rows.
type ParseFunc struct {
	table schema.TableDef
	parse func(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error)
}

// Rows pairs parse, a format package's Parse, with t, the table of R: its
// Arrow rows are t.Build of the parsed rows of type R (of src, or of every log
// source when src is edid.AllLogSources).
func Rows[R parsed.Row](t schema.Table[R], parse func(path string) (parsed.ParseResults, error)) ParseFunc {
	return ParseFunc{table: t.Def(), parse: func(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error) {
		res, err := parse(path)
		if err != nil {
			return nil, err
		}
		return t.Build(parsed.Rows[R](res, src), scope)
	}}
}

// Registry is every Level 0 parser: Registry[fileType][table] parses a raw
// file of fileType into rows of the gnssa_l0 table named table. CheckRegistry
// checks it against the tables' Sources.
var Registry = map[string]map[string]ParseFunc{
	earthscope.FileTypeAHRS00: {
		"attitude_ahrs": Rows(earthscope.AttitudeAHRSTable, ahrs00.Parse),
	},
	earthscope.FileTypeNOV000: {
		"gnss_observations": Rows(earthscope.GNSSObsTable, nov000.Parse),
		"inspva":            Rows(earthscope.INSPVATable, nov000.Parse),
		"insstdev":          Rows(earthscope.INSSTDEVTable, nov000.Parse),
	},
	earthscope.FileTypeNOV770: {
		"gnss_observations": Rows(earthscope.GNSSObsTable, nov770.Parse),
	},
	earthscope.FileTypeDFOP00: {
		"travel_times":             Rows(earthscope.TWTTTable, dfop00.Parse),
		"inspva":                   Rows(earthscope.INSPVATable, dfop00.Parse),
		"gnssa_community_standard": Rows(earthscope.CommunityStandardTable, dfop00.Parse),
	},
	earthscope.FileTypeGNSS00: {
		"gnss_antenna_positions":  Rows(earthscope.GNSSAntennaPositionsTable, gnss00.Parse),
		"gnss_satellites_in_view": Rows(earthscope.GNSSSatellitesInViewTable, gnss00.Parse),
		"gnss_dop":                Rows(earthscope.GNSSDOPTable, gnss00.Parse),
		"gnss_course_speed":       Rows(earthscope.GNSSCourseSpeedTable, gnss00.Parse),
	},
	earthscope.FileTypeTCVR00: {
		"transceiver_interrogations": Rows(earthscope.TransceiverInterrogationsTable, tcvr00.Parse),
		"transceiver_ranges":         Rows(earthscope.TransceiverRangesTable, tcvr00.Parse),
		"transceiver_settings":       Rows(earthscope.TransceiverSettingsTable, tcvr00.Parse),
	},
	earthscope.FileTypeQCPIN: {
		"travel_times":           Rows(earthscope.TWTTTable, qcpin.Parse),
		"attitude_ahrs":          Rows(earthscope.AttitudeAHRSTable, qcpin.Parse),
		"gnss_antenna_positions": Rows(earthscope.GNSSAntennaPositionsTable, qcpin.Parse),
		"gnss_observations":      Rows(earthscope.GNSSObsTable, qcpin.Parse),
	},
	earthscope.FileTypeCTD: {
		"sound_speed": Rows(earthscope.SoundSpeedTable, ctd.ParseCTD),
	},
	earthscope.FileTypeSEABIRD: {
		"sound_speed": Rows(earthscope.SoundSpeedTable, ctd.ParseSeabird),
	},
}

// Parser is one Registry entry resolved to its table: it parses raw files of
// FileType into rows of Ref, a gnssa_l0 table. Lookup, ForFileType and For
// return them.
type Parser struct {
	FileType string          // e.g. NOV000
	Ref      schema.TableRef // the gnssa_l0 table Parse produces
	parse    func(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error)
}

// Lookup is the parser of fileType (case-insensitive) for the gnssa_l0
// table named table, if Registry has one.
func Lookup(fileType, table string) (Parser, bool) {
	fileType = strings.ToUpper(fileType)
	f, ok := Registry[fileType][table]
	if !ok {
		return Parser{}, false
	}
	return Parser{FileType: fileType, Ref: earthscope.GNSSA_L0.Ref(f.table), parse: f.parse}, true
}

// FileTypes are the file types Registry has parsers for, sorted.
func FileTypes() []string { return slices.Sorted(maps.Keys(Registry)) }

// Sources are the log sources p produces: its table's Sources of p's file
// type.
func (p Parser) Sources() []edid.LogSource {
	var out []edid.LogSource
	for _, s := range p.Ref.Def.Sources {
		if s.FileType == p.FileType {
			out = append(out, s)
		}
	}
	return out
}

// Parse parses the file at path, of scope, into rows with the table's full
// schema: those of src, or of every log source of the file that feeds the
// table when src is edid.AllLogSources. A src that is not in Sources
// returns a wrapped ErrUnknownLogSource before the file is opened. The rows'
// stream EDIDs must all be of Sources (NOV770 builds its antenna-suffixed
// log sources at run time, and only the declared ones are accepted);
// otherwise Parse fails, naming the undeclared stream, rather than write
// rows no declaration accounts for. The caller releases the table.
func (p Parser) Parse(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error) {
	if !src.IsAll() && !slices.Contains(p.Sources(), src) {
		return nil, fmt.Errorf("%w: %s feeds %s from %v", ErrUnknownLogSource, src, p.Ref, p.Sources())
	}
	tbl, err := p.parse(path, src, scope)
	if err != nil {
		return nil, err
	}
	if err := p.checkStreams(tbl, scope); err != nil {
		tbl.Release()
		return nil, err
	}
	return tbl, nil
}

// checkStreams fails if a row of tbl has a stream_edid that is not the
// stream of one of p's Sources for scope.
func (p Parser) checkStreams(tbl arrow.Table, scope edid.Scope) error {
	idx := tbl.Schema().FieldIndices(schema.StreamEDID)
	if len(idx) != 1 {
		return fmt.Errorf("%s rows have %d %s columns, want 1", p.Ref, len(idx), schema.StreamEDID)
	}
	declared := map[string]bool{}
	for _, s := range p.Sources() {
		declared[edid.Stream(scope, s)] = true
	}
	last := ""
	for _, chunk := range tbl.Column(idx[0]).Data().Chunks() {
		col, ok := chunk.(*array.String)
		if !ok {
			return fmt.Errorf("%s: %s is not a string column", p.Ref, schema.StreamEDID)
		}
		for i := range col.Len() {
			if col.IsNull(i) {
				return fmt.Errorf("%s: null %s", p.Ref, schema.StreamEDID)
			}
			if v := col.Value(i); v != last {
				if !declared[v] {
					return fmt.Errorf("%s: %s parsed rows of undeclared log source %s: add it to the table's Sources in earthscope", p.Ref, p.FileType, v)
				}
				last = v
			}
		}
	}
	return nil
}

// CheckRegistry checks Registry against the declarations: each key names
// the table its entry builds, and that table is in gnssa_l0 and lists a log
// source of the file type; and every (file type, table) that a gnssa_l0
// table lists in Sources has a parser. (earthscope cannot import fileparse,
// so this is not in earthscope.CheckDefinitions; dev/gen_readme runs both.)
func CheckRegistry() error {
	var errs []string
	for _, ft := range FileTypes() {
		for table, f := range Registry[ft] {
			switch {
			case f.table.Name != table:
				errs = append(errs, fmt.Sprintf("Registry[%s][%q] builds table %s", ft, table, f.table.Name))
			case !earthscope.GNSSA_L0.Has(f.table):
				errs = append(errs, fmt.Sprintf("Registry[%s][%q]: not a %s table", ft, table, earthscope.GNSSA_L0.Name))
			default:
				p, _ := Lookup(ft, table)
				if len(p.Sources()) == 0 {
					errs = append(errs, fmt.Sprintf("Registry[%s][%q]: the table lists no %s log source", ft, table, ft))
				}
			}
		}
	}
	for _, ref := range earthscope.GNSSA_L0.Refs() {
		seen := map[string]bool{}
		for _, s := range ref.Def.Sources {
			if !seen[s.FileType] {
				seen[s.FileType] = true
				if _, ok := Registry[s.FileType][ref.Def.Name]; !ok {
					errs = append(errs, fmt.Sprintf("%s lists %s but Registry[%s] has no %q", ref, s, s.FileType, ref.Def.Name))
				}
			}
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		return fmt.Errorf("parser registry:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

// Patterns are the base-name globs of each file type's raw files, as
// Sonardyne campaign directories name them.
var Patterns = map[string]string{
	earthscope.FileTypeAHRS00:  "*AHRS00.bin",
	earthscope.FileTypeNOV770:  "*NOV770.raw",
	earthscope.FileTypeNOV000:  "*NOV000.bin",
	earthscope.FileTypeDFOP00:  "*DFOP00.raw",
	earthscope.FileTypeGNSS00:  "*GNSS00.bin",
	earthscope.FileTypeTCVR00:  "*TCVR00.bin",
	earthscope.FileTypeCTD:     "*CTD*_fit",
	earthscope.FileTypeSEABIRD: "*.cnv",
	earthscope.FileTypeQCPIN:   "*.pin",
}

// ErrUnknownFileType is returned by For when no file type's pattern matches
// the path's base name.
var ErrUnknownFileType = errors.New("unrecognised raw file name")

// For returns the parsers of the raw file at path, whose file type is the one
// whose pattern (see Patterns) matches path's base name, in ForFileType's
// order. It returns ErrUnknownFileType when no pattern matches.
func For(path string) ([]Parser, error) {
	ft := fileTypeOf(path)
	if ft == "" {
		return nil, fmt.Errorf("%w: %s", ErrUnknownFileType, filepath.Base(path))
	}
	return ForFileType(ft), nil
}

// fileTypeOf is the file type whose pattern (see Patterns) matches path's
// base name, or "" if none does.
func fileTypeOf(path string) string {
	name := filepath.Base(path)
	for _, ft := range slices.Sorted(maps.Keys(Patterns)) {
		if ok, _ := filepath.Match(Patterns[ft], name); ok {
			return ft
		}
	}
	return ""
}

// ForFileType returns the parsers of fileType (case-insensitive), one per
// table it feeds, in gnssa_l0's table order; none if Registry has no such
// file type.
func ForFileType(fileType string) []Parser {
	var ps []Parser
	for _, ref := range earthscope.GNSSA_L0.Refs() {
		if p, ok := Lookup(fileType, ref.Def.Name); ok {
			ps = append(ps, p)
		}
	}
	return ps
}
