package main

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/apache/arrow-go/v18/arrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/registry"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

// usagef is a *convert.UsageError formatted like fmt.Errorf.
func usagef(format string, args ...any) error {
	return &convert.UsageError{Err: fmt.Errorf(format, args...)}
}

var prefixOK = regexp.MustCompile(`^[A-Za-z0-9.-]*$`)

// checkPrefix is a usage error unless prefix is made of A-Z a-z 0-9 . and -
// only: no "_", which joins it to the name, and no "/".
func checkPrefix(prefix string) error {
	if !prefixOK.MatchString(prefix) {
		return usagef("--file-prefix %q: only letters, digits, '.' and '-' (it is joined to the file name with '_'; the directory is --out-dir)", prefix)
	}
	return nil
}

// ParseScope parses NET, NET/STA or NET/STA/CAMP.
func ParseScope(s string) (fileid.Scope, error) {
	parts := strings.Split(s, "/")
	if len(parts) > 3 || slices.Contains(parts, "") {
		return fileid.Scope{}, usagef("--scope %q: want NET, NET/STA or NET/STA/CAMP", s)
	}
	parts = append(parts, "", "")
	sc := fileid.Scope{Network: parts[0], Station: parts[1], Campaign: parts[2]}
	if err := fileid.CheckScope(sc); err != nil {
		return fileid.Scope{}, usagef("--scope: %w", err)
	}
	return sc, nil
}

// rawPlan is a checked raw source: the file types to read, the tables they
// feed (or --table picks), the log sources kept, and above Level 0 the table
// read as it is and the source stream.
type rawPlan struct {
	types      []string
	tables     []schema.TableRef
	logSources []fileid.LogSource // none for all
	asGiven    bool               // named files are of the one type, whatever their name
	tableFile  *schema.TableRef   // read Parquet or CSV files of this table as they are
	stdin      bool               // tableFile's rows come as an Arrow stream on standard input
	input      fileid.LogSource   // the product's source stream; zero for none
	workers    int
}

// checkRawSource checks j's raw (or arrow) source and selection, of scope,
// as usage errors. db is the database written (ingest); nil for parse, which
// builds any table a parser writes.
func checkRawSource(j Job, scope fileid.Scope, db *schema.DatabaseDef) (*rawPlan, error) {
	p := &rawPlan{workers: j.workers()}
	if scope.Campaign == "" {
		return nil, usagef("--scope: want the full NET/STA/CAMP: it stamps every row")
	}
	if p.workers < 0 {
		return nil, usagef("--workers %d: want 0 (one per CPU) or more", p.workers)
	}
	if len(j.Select.Columns) > 0 || j.Select.Window != nil {
		return nil, usagef("--columns, --start and --end select from a catalog; raw files are read whole")
	}
	if db != nil && db.Name != earthscope.GNSSA_L0.Name {
		return checkProductSource(j, *db, p)
	}
	if j.Source.Kind == KindArrow {
		return nil, usagef("--stdin writes one table above Level 0: Level 0 rows come from raw files")
	}
	types := j.Source.FileTypes
	if as := j.Source.ReadAs; as != "" {
		if len(types) > 1 || (len(types) == 1 && !strings.EqualFold(types[0], as)) {
			return nil, usagef("give exactly one --file-type to read the files as, or none to tell each file's type by its name")
		}
		types = []string{as}
	}
	typesGiven := len(types) > 0
	for _, v := range j.Select.LogSources {
		ls, err := rawLogSource(v)
		if err != nil {
			return nil, err
		}
		if !typesGiven {
			if !slices.Contains(types, string(ls.FileType)) {
				types = append(types, string(ls.FileType))
			}
		} else if !slices.ContainsFunc(types, func(t string) bool { return strings.EqualFold(t, string(ls.FileType)) }) {
			return nil, usagef("--log-source %s is a %s stream, which --file-type %s leaves out", ls, ls.FileType, strings.Join(types, ","))
		}
		p.logSources = append(p.logSources, ls)
	}
	if len(types) == 0 {
		if db != nil {
			types = level0FileTypes()
		} else {
			types = fileTypes()
		}
	}
	produced := map[string]bool{} // qualified table names
	for _, ft := range types {
		ft = strings.ToUpper(ft)
		refs := registry.Tables(fileid.InputFileType(ft))
		if _, ok := registry.Parsers[fileid.InputFileType(ft)]; !ok || len(refs) == 0 {
			return nil, usagef("--file-type %q: no parsers (want one of %s)", ft, strings.Join(fileTypes(), ", "))
		}
		if db != nil && refs[0].Database != db.Name {
			return nil, usagef("--file-type %s writes %s tables: ingest it into a %s database with --table %s", ft, refs[0].Database, refs[0].Database, refs[0].Def.Name)
		}
		if slices.Contains(p.types, ft) {
			return nil, usagef("--file-type %s given twice", ft)
		}
		p.types = append(p.types, ft)
		for _, ref := range refs {
			produced[ref.String()] = true
		}
	}
	p.asGiven = j.Source.ReadAs != ""
	if len(j.Select.Tables) == 0 {
		for _, ref := range earthscope.SFG.Refs() {
			if produced[ref.String()] {
				p.tables = append(p.tables, ref)
			}
		}
		return p, nil
	}
	for _, name := range j.Select.Tables {
		// A bare name held at several levels (gnssa_community_standard) is
		// its Level 0 table, the one a parser writes.
		ref, err := earthscope.SFG.Find(name)
		if l0, ok := earthscope.GNSSA_L0.Table(name); ok && err != nil {
			ref, err = earthscope.GNSSA_L0.Ref(l0), nil
		}
		if err != nil {
			return nil, usagef("--table: %w", err)
		}
		if !produced[ref.String()] {
			return nil, usagef("--table %s: not produced by file type %s", ref, strings.Join(p.types, ","))
		}
		if !slices.ContainsFunc(p.tables, func(r schema.TableRef) bool { return r.String() == ref.String() }) {
			p.tables = append(p.tables, ref)
		}
	}
	return p, nil
}

// checkProductSource checks an ingest above Level 0, into db: exactly one
// --table of it, no --file-type, and at most one --log-source, the declared
// Level 0 stream the product came from. An arrow source's rows are read
// from standard input. Otherwise a table a parser writes is read with that
// parser from every file given (directories by its filename pattern); any
// other is read from Parquet or CSV files as they are.
func checkProductSource(j Job, db schema.DatabaseDef, p *rawPlan) (*rawPlan, error) {
	var names []string
	for _, ref := range db.Refs() {
		names = append(names, ref.Def.Name)
	}
	tables, logSources := j.Select.Tables, j.Select.LogSources
	if len(tables) != 1 {
		return nil, usagef("a %s database needs exactly one --table: %s", db.Name, strings.Join(names, ", "))
	}
	def, ok := db.Table(tables[0])
	if !ok {
		return nil, usagef("--table %s: not a %s table (want %s)", tables[0], db.Name, strings.Join(names, ", "))
	}
	if len(j.Source.FileTypes) > 0 || j.Source.ReadAs != "" {
		return nil, usagef("--file-type applies to Level 0; above it --table names what the files hold")
	}
	switch len(logSources) {
	case 0:
	case 1:
		ls, err := fileid.ParseLogSource(logSources[0])
		if err != nil || ls.FileType == "" || ls.LogType == "" {
			return nil, usagef("--log-source %q: want <file_type>%s<name>, e.g. NOV770%sRANGECMP5B", logSources[0], fileid.Sep, fileid.Sep)
		}
		if err := CheckLogSource(ls); err != nil {
			return nil, err
		}
		p.input = ls
	default:
		return nil, usagef("--log-source: above Level 0 it is the one Level 0 stream the product came from")
	}
	ref := db.Ref(def)
	p.tables = []schema.TableRef{ref}
	if j.Source.Kind == KindArrow { // rows as they are, whether or not a parser writes the table
		p.tableFile, p.stdin = &ref, true
		return p, nil
	}
	for _, ft := range slices.Sorted(maps.Keys(registry.Parsers)) {
		if slices.ContainsFunc(registry.Tables(ft), func(r schema.TableRef) bool { return r.String() == ref.String() }) {
			p.types, p.asGiven = []string{string(ft)}, true
			return p, nil
		}
	}
	p.tableFile = &ref
	return p, nil
}

// level0FileTypes are the file types whose parsers write Level 0, the ones
// ingest tells by name.
func level0FileTypes() []string {
	var out []string
	for _, ft := range slices.Sorted(maps.Keys(registry.Parsers)) {
		if refs := registry.Tables(ft); len(refs) > 0 && refs[0].Database == earthscope.GNSSA_L0.Name {
			out = append(out, string(ft))
		}
	}
	return out
}

// icebergPlan is a checked Iceberg source: the tables to read and the
// selection.
type icebergPlan struct {
	refs []schema.TableRef
	sel  storage.Selection
}

// checkIcebergSource checks j's selection, of scope, against db, the database
// read, as usage errors.
func checkIcebergSource(j Job, scope fileid.Scope, db schema.DatabaseDef) (*icebergPlan, error) {
	if len(j.Select.Tables) == 0 {
		return nil, usagef("--table is required")
	}
	p := &icebergPlan{sel: storage.Selection{Scope: scope, Columns: j.Select.Columns}}
	for _, v := range j.Select.LogSources {
		ft, name, _ := strings.Cut(v, fileid.Sep)
		if ft == "" || strings.Contains(name, fileid.Sep) {
			return nil, usagef("--log-source %q: want <file_type>%s<name>, or a file type or product alone", v, fileid.Sep)
		}
		p.sel.LogSources = append(p.sel.LogSources, fileid.LogSource{FileType: fileid.InputFileType(ft), LogType: fileid.LogType(name)})
	}
	start, end, err := j.window()
	if err != nil {
		return nil, err
	}
	p.sel.Window = timeWindow(start, end)
	for _, name := range j.Select.Tables {
		def, ok := db.Table(name)
		if !ok {
			var names []string
			for _, ref := range db.Refs() {
				names = append(names, ref.Def.Name)
			}
			return nil, usagef("--table %s: not a %s table (want one of %s)", name, db.Name, strings.Join(names, ", "))
		}
		ref := db.Ref(def)
		if _, err := p.sel.Filter(def); err != nil {
			return nil, usagef("%s: %w", def.Name, err)
		}
		sc, err := def.IcebergSchema()
		if err != nil {
			return nil, err
		}
		for _, col := range j.Select.Columns {
			if _, ok := sc.FindFieldByName(col); !ok {
				return nil, usagef("--columns: %s has no column %q", def.Name, col)
			}
		}
		if !slices.ContainsFunc(p.refs, func(r schema.TableRef) bool { return r.Def.Name == def.Name }) {
			p.refs = append(p.refs, ref)
		}
	}
	p.sel.Tables = p.refs
	// Level 0 log sources are declared; above it a log source is a product's
	// input, which is not.
	if db.Name == earthscope.GNSSA_L0.Name {
		for _, ls := range p.sel.LogSources {
			if ls.LogType != "" {
				if err := CheckLogSource(ls); err != nil {
					return nil, err
				}
			}
		}
	}
	return p, nil
}

// timeWindow is [start, end) as a Selection's Window, which is inclusive: nil
// when neither is set, and open at the end of a zero time.
func timeWindow(start, end time.Time) *storage.Window {
	if start.IsZero() && end.IsZero() {
		return nil
	}
	w := &storage.Window{Min: math.MinInt64, Max: math.MaxInt64}
	if !start.IsZero() {
		w.Min = arrow.Timestamp(start.UnixMicro())
	}
	if !end.IsZero() {
		w.Max = arrow.Timestamp(end.UnixMicro() - 1)
	}
	return w
}

// rawLogSource parses a raw source's --log-source, <FILE_TYPE>.<NAME>, and
// requires some Level 0 table to list it (TableDef.Sources). The errors are
// usage errors, found before any file is opened.
func rawLogSource(v string) (fileid.LogSource, error) {
	ls, err := fileid.ParseLogSource(v)
	if err != nil {
		return ls, usagef("--log-source: %w", err)
	}
	if ls.FileType == "" || ls.LogType == "" {
		return ls, usagef("--log-source %q: want <file_type>%s<name> with both parts, e.g. DFOP00%sINSPVAA", v, fileid.Sep, fileid.Sep)
	}
	return ls, CheckLogSource(ls)
}

// CheckLogSource is a *UsageError unless some table of refs lists ls in its
// Sources (TableDef.Sources); with no refs, any Level 0 table may. A raw
// source, the Level 0 tables of an Iceberg source and sfg rinex check their
// log source with it before any file or table is read.
func CheckLogSource(ls fileid.LogSource, refs ...schema.TableRef) error {
	if len(refs) == 0 {
		refs = earthscope.GNSSA_L0.Refs()
	}
	for _, ref := range refs {
		if slices.Contains(ref.Def.Sources, ls) {
			return nil
		}
	}
	if len(refs) == 1 {
		return usagef("--log-source %s: table %s does not list this log source", ls, refs[0])
	}
	return usagef("--log-source %s: no Level 0 table lists this log source", ls)
}

func fileTypes() []string {
	types := slices.Sorted(maps.Keys(registry.Parsers))
	out := make([]string, len(types))
	for i, fileType := range types {
		out[i] = string(fileType)
	}
	return out
}
