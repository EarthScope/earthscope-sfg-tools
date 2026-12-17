// Package registry is the registry of the file parsers, Parsers[file type],
// the tables each file type feeds (Tables), building one table from a parse
// (Build), and the detection of a file's type from its name (For). The
// Level 0 parsers read raw instrument files into gnssa_l0 tables; the
// Level 1 parsers read processing outputs into gnssa_l1 tables, their file
// type being the product (PRIDE kin files, RINEXQC of RINEX observation
// files).
//
// The parsing itself is in one package per format under fileparse (ahrs00,
// ctd, dfop00, gnss00, nov000, nov770, pride, qcpin, tcvr00) and in rinexqc.
// Each reads one file, once, with a function of the form
//
//	func(path string) (fileparse.ParseResults, error)
//
// returning every row the file holds, of every row type, by log source; each
// row carries its fileid.LogSource, and nothing touches Arrow. Which tables a
// file type feeds is declared once, in each table's Sources: a file is parsed
// once and Build makes each of its tables from the one ParseResults, finding
// the table's rows by its row type. Finding the files is the caller's job.
// It is apart from package fileparse because it imports the format packages,
// which import fileparse.
package registry

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/apache/arrow-go/v18/arrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ahrs00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ctd"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/dfop00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/gnss00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov000"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov770"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/pride"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/qcpin"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/tcvr00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/rinexqc"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// ErrUnknownLogSource is wrapped by Build when asked for a log source its
// table does not list for the parsed file's type.
var ErrUnknownLogSource = errors.New("log source not produced by this parser")

// Parsers is every parser, by the file type (or product) it reads. Each
// reads the whole file once and returns every row it holds; the tables a
// file type feeds are those whose Sources name it (Tables). CheckRegistry
// checks the two agree.
var Parsers = map[fileid.InputFileType]func(path string) (fileparse.ParseResults, error){
	fileid.FileTypeAHRS00:  ahrs00.Parse,
	fileid.FileTypeNOV000:  nov000.Parse,
	fileid.FileTypeNOV770:  nov770.Parse,
	fileid.FileTypeDFOP00:  dfop00.Parse,
	fileid.FileTypeGNSS00:  gnss00.Parse,
	fileid.FileTypeTCVR00:  tcvr00.Parse,
	fileid.FileTypeQCPIN:   qcpin.Parse,
	fileid.FileTypeCTD:     ctd.ParseCTD,
	fileid.FileTypeSEABIRD: ctd.ParseSeabird,
	// Level 1
	fileid.ProductPRIDE:   pride.Parse,
	fileid.ProductRINEXQC: rinexqc.Parse,
}

// home is the database a parser of def writes: the first of the catalog's
// databases that lists def.
func home(def schema.TableDef) (schema.DatabaseDef, bool) {
	for _, db := range earthscope.SFG.Databases {
		if db.Has(def) {
			return db, true
		}
	}
	return schema.DatabaseDef{}, false
}

// Tables are the tables files of fileType (case-insensitive) feed: those
// whose Sources name it, each in its home database (the first of the
// catalog's databases that lists it), in the catalog's table order; none for
// a file type no table names.
func Tables(fileType fileid.InputFileType) []schema.TableRef {
	fileType = fileid.InputFileType(strings.ToUpper(string(fileType)))
	var out []schema.TableRef
	for _, ref := range earthscope.SFG.Refs() {
		if db, ok := home(ref.Def); !ok || db.Name != ref.Database {
			continue
		}
		if len(sourcesOf(ref.Def, fileType)) > 0 {
			out = append(out, ref)
		}
	}
	return out
}

// sourcesOf are the log sources of def's Sources of fileType.
func sourcesOf(def schema.TableDef, fileType fileid.InputFileType) []fileid.LogSource {
	var out []fileid.LogSource
	for _, s := range def.Sources {
		if s.FileType == fileType {
			out = append(out, s)
		}
	}
	return out
}

// Build makes ref's table, with its full schema, from res, a parse of one
// file: the rows of ref's row type of log source src, or of every log
// source when src is fileid.AllLogSources, stamped with scope. A src that is
// not among ref's Sources of res's file type is an error wrapping
// ErrUnknownLogSource. With every log source, the rows must all be of ref's
// declared Sources (NOV770 makes its antenna-suffixed log sources at run
// time, and only the declared ones are accepted); otherwise Build fails,
// naming the undeclared stream, rather than build rows no declaration
// accounts for. The caller releases the table.
func Build(res fileparse.ParseResults, ref schema.TableRef, src fileid.LogSource, scope fileid.Scope) (arrow.Table, error) {
	if ref.Def.RowType == nil {
		return nil, fmt.Errorf("%s has no row type", ref)
	}
	declared := sourcesOf(ref.Def, res.FileType)
	if !src.IsAll() && !slices.Contains(declared, src) {
		return nil, fmt.Errorf("%w: %s feeds %s from %v", ErrUnknownLogSource, src, ref, declared)
	}
	if src.IsAll() {
		for _, s := range res.SourcesOf(ref.Def.RowType) {
			if !slices.Contains(declared, s) {
				return nil, fmt.Errorf("%s: %s parsed rows of undeclared log source %s: add it to the table's Sources in earthscope",
					ref, res.FileType, fileid.NewStream(scope, s))
			}
		}
	}
	rows := res.RowsOf(ref.Def.RowType, src)
	anys := make([]any, len(rows))
	for i, r := range rows {
		anys[i] = r
	}
	return ref.Def.BuildAny(anys, scope)
}

// CheckRegistry checks Parsers against the declarations: every file type a
// table's Sources name has a parser and a name pattern, every parser's file
// type is named by some table, and every table a parser feeds has a row type
// for Build to find its rows by. (earthscope cannot import fileparse, so this
// is not in earthscope.CheckDefinitions; dev/gen_readme runs both.)
func CheckRegistry() error {
	var errs []string
	fed := map[fileid.InputFileType]bool{}
	for _, ref := range earthscope.SFG.Refs() {
		if db, ok := home(ref.Def); !ok || db.Name != ref.Database {
			continue
		}
		for _, s := range ref.Def.Sources {
			if fed[s.FileType] {
				continue
			}
			fed[s.FileType] = true
			if _, ok := Parsers[s.FileType]; !ok {
				errs = append(errs, fmt.Sprintf("%s lists %s but Parsers has no %s", ref, s, s.FileType))
			}
		}
	}
	for _, ft := range slices.Sorted(maps.Keys(Parsers)) {
		if !fed[ft] {
			errs = append(errs, fmt.Sprintf("Parsers[%s]: no table lists a %s log source", ft, ft))
		}
		if _, ok := Patterns[ft]; !ok {
			errs = append(errs, fmt.Sprintf("Parsers[%s]: no name pattern in Patterns", ft))
		}
		for _, ref := range Tables(ft) {
			if ref.Def.RowType == nil {
				errs = append(errs, fmt.Sprintf("%s is fed by %s but has no row type", ref, ft))
			}
		}
	}
	if len(errs) > 0 {
		slices.Sort(errs)
		errs = slices.Compact(errs)
		return fmt.Errorf("parser registry:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

// Patterns are the base-name globs of each file type's files: raw files as
// Sonardyne campaign directories name them, PRIDE kin files as PRIDE does,
// and RINEX 3 observation files by their long name (as sfg rinex writes
// them, ...O.rnx; RINEX 2 short names are not recognised).
var Patterns = map[fileid.InputFileType]string{
	fileid.FileTypeAHRS00:  "*AHRS00.bin",
	fileid.FileTypeNOV770:  "*NOV770.raw",
	fileid.FileTypeNOV000:  "*NOV000.bin",
	fileid.FileTypeDFOP00:  "*DFOP00.raw",
	fileid.FileTypeGNSS00:  "*GNSS00.bin",
	fileid.FileTypeTCVR00:  "*TCVR00.bin",
	fileid.FileTypeCTD:     "*CTD*_fit",
	fileid.FileTypeSEABIRD: "*.cnv",
	fileid.FileTypeQCPIN:   "*.pin",
	fileid.ProductPRIDE:    "kin_*",
	fileid.ProductRINEXQC:  "*O.rnx",
}

// ErrUnknownFileType is returned by For when no file type's pattern matches
// the path's base name.
var ErrUnknownFileType = errors.New("unrecognised raw file name")

// For is the file type of the raw file at path: the one whose pattern (see
// Patterns) matches path's base name. It returns ErrUnknownFileType when no
// pattern matches.
func For(path string) (fileid.InputFileType, error) {
	name := filepath.Base(path)
	for _, ft := range slices.Sorted(maps.Keys(Patterns)) {
		if ok, _ := filepath.Match(Patterns[ft], name); ok {
			return ft, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrUnknownFileType, name)
}
