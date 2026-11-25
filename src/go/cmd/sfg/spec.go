package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/apache/arrow-go/v18/arrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

// Source and sink kinds.
const (
	SourceIceberg = "iceberg"
	SourceFiles   = "files"
	SinkFiles     = "files"
	SinkIceberg   = "iceberg"
)

// Spec is one conversion as given on the command line.
type Spec struct {
	Source        string   // SourceIceberg, SourceRaw or SourceFiles
	SourceURIs    []string // the warehouse: a directory (iceberg.Local) or overriding the catalog's; raw files: files, globs or directories; or the directory of <database>/<table>/ files
	SourceCatalog string   // "local", "glue" or a catalog of the iceberg-go configuration (see iceberg.ParseConfig)
	// SourceDatabasePrefix and SinkDatabasePrefix are the catalog's
	// Config.DatabasePrefix on each side, e.g. "dev_".
	SourceDatabasePrefix string
	Sink                 string // SinkFiles or SinkIceberg
	SinkURI              string // a local directory; or the sink warehouse: a directory (iceberg.Local) or overriding the catalog's
	SinkCatalog          string // "local", "glue" or a catalog of the iceberg-go configuration (see iceberg.ParseConfig)
	SinkDatabasePrefix   string
	TableFormat          string // files.Parquet, files.CSV or files.Arrow (a files source reads only the first two)

	Scope       edid.Scope
	Tables      []string // bare or namespace-qualified table names
	SourceTypes []string // raw file types; for Iceberg, one file type, or product for Level 1/2 tables
	LogSource   string   // log source, or product input for Level 1/2 tables
	Start, End  time.Time
	Columns     []string
	MaxFiles    int // raw: at most this many files of each type; 0 is all

	// TypesFromNames (raw) tells each file's type by its name instead of
	// taking the files as SourceTypes: SourceTypes then only limits the
	// types read, all by default, and named files of no type are skipped.
	TypesFromNames bool

	Workers int // raw: files parsed at once; 0 is runtime.NumCPU()
}

// A usageError is a conversion stated wrongly: a missing, inapplicable or
// invalid flag. It is found before any work starts. It is a convert.ErrUsage,
// so convert.ExitCode maps it to ExitUsage; its text is Err's.
type usageError struct{ Err error }

func (e *usageError) Error() string   { return e.Err.Error() }
func (e *usageError) Unwrap() []error { return []error{e.Err, convert.ErrUsage} }

func usagef(format string, args ...any) error {
	return &usageError{fmt.Errorf(format, args...)}
}

// endpoint is the flags a source or sink kind takes, by flag name. A sink's
// rejects are flags its source would take but it can't honour.
type endpoint struct{ required, optional, rejects []string }

// alwaysRequired are the flags every conversion needs; alwaysAccepted
// are flags any conversion may take.
var (
	alwaysRequired = []string{"source", "source-uri", "sink", "sink-uri", "scope"}
	alwaysAccepted = []string{"result"}
)

var sources = map[string]endpoint{
	SourceIceberg: {
		required: []string{"source-catalog", "table"},
		optional: []string{"source-database-prefix", "source-type", "log-source", "start", "end", "columns"},
	},
	SourceFiles: {
		required: []string{"table-format"},
		optional: []string{"table", "source-type", "log-source", "columns"},
	},
	SourceRaw: {
		required: []string{"source-type"},
		optional: []string{"table", "log-source", "max-files", "workers"},
	},
}

var sinks = map[string]endpoint{
	SinkFiles:   {required: []string{"table-format"}},
	SinkIceberg: {required: []string{"sink-catalog"}, optional: []string{"sink-database-prefix"}, rejects: []string{"columns"}},
}

func kinds(m map[string]endpoint) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return strings.Join(ks, ", ")
}

// CheckFlags checks the names of the flags given (without dashes) against
// what the source and sink kinds take: every required flag present, and
// none that the pair doesn't take.
func CheckFlags(source, sink string, given []string) error {
	src, ok := sources[source]
	if !ok {
		return usagef("--source %q: want one of %s", source, kinds(sources))
	}
	snk, ok := sinks[sink]
	if !ok {
		return usagef("--sink %q: want one of %s", sink, kinds(sinks))
	}
	var missing, extra []string
	for _, name := range slices.Concat(alwaysRequired, src.required, snk.required) {
		if !slices.Contains(given, name) && !slices.Contains(missing, "--"+name) {
			missing = append(missing, "--"+name)
		}
	}
	takes := slices.Concat(alwaysRequired, alwaysAccepted, src.required, src.optional, snk.required, snk.optional)
	for _, name := range given {
		if !slices.Contains(takes, name) || slices.Contains(snk.rejects, name) {
			extra = append(extra, "--"+name)
		}
	}
	var errs []error
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("--source %s --sink %s needs %s", source, sink, strings.Join(missing, ", ")))
	}
	if len(extra) > 0 {
		errs = append(errs, fmt.Errorf("%s doesn't apply to --source %s --sink %s", strings.Join(extra, ", "), source, sink))
	}
	if err := errors.Join(errs...); err != nil {
		return &usageError{err}
	}
	return nil
}

// ParseScope parses NET, NET/STA or NET/STA/CAMP.
func ParseScope(s string) (edid.Scope, error) {
	parts := strings.Split(s, "/")
	if len(parts) > 3 || slices.Contains(parts, "") {
		return edid.Scope{}, usagef("--scope %q: want NET, NET/STA or NET/STA/CAMP", s)
	}
	parts = append(parts, "", "")
	sc := edid.Scope{Network: parts[0], Station: parts[1], Campaign: parts[2]}
	if err := edid.CheckScope(sc); err != nil {
		return edid.Scope{}, usagef("--scope: %w", err)
	}
	return sc, nil
}

// SourceRaw reads raw files through the Level 0 parsers.
const SourceRaw = "raw"

// rawPlan is a checked raw source: the file types to read, the Level 0
// tables they feed (or --table picks) and the one log source, if any.
type rawPlan struct {
	types     []string
	tables    []schema.TableRef
	logSource edid.LogSource // edid.AllLogSources for all
}

// checkRawSource checks spec's raw source values, as usage errors.
func checkRawSource(spec Spec) (*rawPlan, error) {
	p := &rawPlan{logSource: edid.AllLogSources}
	if spec.Scope.Campaign == "" {
		return nil, usagef("--source %s needs the full --scope NET/STA/CAMP: it stamps every row", SourceRaw)
	}
	if spec.MaxFiles < 0 {
		return nil, usagef("--max-files %d: want 0 (all) or more", spec.MaxFiles)
	}
	if spec.Workers < 0 {
		return nil, usagef("--workers %d: want 0 (one per CPU) or more", spec.Workers)
	}
	types := spec.SourceTypes
	if spec.LogSource != "" {
		ls, err := rawLogSource(spec.LogSource)
		if err != nil {
			return nil, err
		}
		p.logSource = ls
		switch {
		case len(types) == 0:
			types = []string{ls.FileType}
		case len(types) != 1 || !strings.EqualFold(types[0], ls.FileType):
			return nil, usagef("--log-source %s is a %s stream: --source-type must be %s or omitted", ls, ls.FileType, ls.FileType)
		}
	}
	switch {
	case spec.TypesFromNames && len(types) == 0:
		types = fileTypes()
	case len(types) == 0:
		return nil, usagef("--source %s needs --source-type", SourceRaw)
	case !spec.TypesFromNames:
		for _, uri := range spec.SourceURIs {
			if info, err := os.Stat(uri); !(err == nil && info.IsDir()) && len(types) != 1 {
				return nil, usagef("--source-uri %s is a file or glob: give exactly one --source-type", uri)
			}
		}
	}
	produced := map[string]bool{}
	for _, ft := range types {
		ps := fileparse.ForFileType(ft)
		if len(ps) == 0 {
			return nil, usagef("--source-type %q: no parsers (want one of %s)", ft, strings.Join(fileTypes(), ", "))
		}
		ft = ps[0].FileType
		if slices.Contains(p.types, ft) {
			return nil, usagef("--source-type %s given twice", ft)
		}
		p.types = append(p.types, ft)
		for _, ps := range ps {
			produced[ps.Ref.Def.Name] = true
		}
	}
	if len(spec.Tables) == 0 {
		for _, ref := range earthscope.GNSSA_L0.Refs() {
			if produced[ref.Def.Name] {
				p.tables = append(p.tables, ref)
			}
		}
		return p, nil
	}
	for _, name := range spec.Tables {
		// Parsers write gnssa_l0, so a bare name is its table there.
		def, ok := earthscope.GNSSA_L0.Table(strings.TrimPrefix(name, earthscope.GNSSA_L0.Name+"."))
		if !ok {
			if _, err := earthscope.SFG.Find(name); err != nil && !strings.Contains(name, ".") {
				return nil, usagef("--table: %w", err)
			}
		}
		if !ok || !produced[def.Name] {
			return nil, usagef("--table %s: not produced by --source-type %s", name, strings.Join(p.types, ","))
		}
		if !slices.ContainsFunc(p.tables, func(r schema.TableRef) bool { return r.Def.Name == def.Name }) {
			ref, err := earthscope.SFG.Find(earthscope.GNSSA_L0.Name + "." + def.Name)
			if err != nil {
				return nil, err
			}
			p.tables = append(p.tables, ref)
		}
	}
	return p, nil
}

// icebergPlan is a checked Iceberg source: its catalog, the tables to read
// and the selection.
type icebergPlan struct {
	cfg  iceberg.Config
	refs []schema.TableRef
	sel  storage.Selection
}

// checkIcebergSource checks spec's Iceberg source values, as usage errors.
func checkIcebergSource(spec Spec) (*icebergPlan, error) {
	if len(spec.SourceURIs) != 1 {
		return nil, usagef("--source %s takes one --source-uri", SourceIceberg)
	}
	cfg, err := iceberg.ParseConfig(spec.SourceCatalog, spec.SourceURIs[0])
	if err != nil {
		return nil, usagef("--source-catalog: %w", err)
	}
	cfg = cfg.WithDatabasePrefix(spec.SourceDatabasePrefix)
	if len(spec.Tables) == 0 {
		return nil, usagef("--table is required for --source %s", SourceIceberg)
	}
	if len(spec.SourceTypes) > 1 {
		return nil, usagef("--source-type: --source %s takes one file type or product", SourceIceberg)
	}
	p := &icebergPlan{cfg: cfg, sel: storage.Selection{Scope: spec.Scope, Columns: spec.Columns}}
	p.sel.LogSources = selectedLogSources(spec)
	if !spec.Start.IsZero() && !spec.End.IsZero() && !spec.Start.Before(spec.End) {
		return nil, usagef("--start %s is not before --end %s", spec.Start.Format(time.RFC3339), spec.End.Format(time.RFC3339))
	}
	p.sel.Window = timeWindow(spec.Start, spec.End)
	level0 := true
	for _, name := range spec.Tables {
		ref, err := earthscope.SFG.Find(name)
		if err != nil {
			return nil, usagef("--table: %w", err)
		}
		def := ref.Def
		level0 = level0 && ref.Database == earthscope.GNSSA_L0.Name
		if _, err := p.sel.Filter(def); err != nil {
			return nil, usagef("%s: %w", def.Name, err)
		}
		sc, err := def.IcebergSchema()
		if err != nil {
			return nil, err
		}
		for _, col := range spec.Columns {
			if _, ok := sc.FindFieldByName(col); !ok {
				return nil, usagef("--columns: %s has no column %q", def.Name, col)
			}
		}
		if !slices.ContainsFunc(p.refs, func(r schema.TableRef) bool { return r.Database == ref.Database && r.Def.Name == def.Name }) {
			p.refs = append(p.refs, ref)
		}
	}
	p.sel.Tables = p.refs
	// Level 0 log sources are declared; below it a log source is a product's
	// input, which is not.
	if ls := p.sel.LogSources; level0 && len(ls) == 1 && ls[0].FileType != "" && ls[0].Name != "" {
		if err := CheckLogSource(ls[0]); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// selectedLogSources are the log sources --source-type and --log-source
// pick, for a source that reads tables: nil for every stream. A log source
// without its file type is rejected by Selection's checks.
func selectedLogSources(spec Spec) []edid.LogSource {
	if len(spec.SourceTypes) != 1 && spec.LogSource == "" {
		return nil
	}
	ft := ""
	if len(spec.SourceTypes) == 1 {
		ft = spec.SourceTypes[0]
	}
	return []edid.LogSource{{FileType: ft, Name: spec.LogSource}}
}

// filesPlan is a checked files source: the directory, its format, the
// tables to read (all the directory holds when --table is not given) and
// the selection.
type filesPlan struct {
	dir    string
	format files.Format
	refs   []schema.TableRef
	sel    storage.Selection
}

// checkFilesSource checks spec's files source values, as usage errors.
func checkFilesSource(spec Spec) (*filesPlan, error) {
	if len(spec.SourceURIs) != 1 {
		return nil, usagef("--source %s takes one --source-uri, the directory of <database>/<table>/ files", SourceFiles)
	}
	format := files.Format(spec.TableFormat)
	if format != files.CSV && format != files.Parquet {
		return nil, usagef("--table-format %q: --source %s reads %s or %s", spec.TableFormat, SourceFiles, files.Parquet, files.CSV)
	}
	if len(spec.SourceTypes) > 1 {
		return nil, usagef("--source-type: --source %s takes one file type or product", SourceFiles)
	}
	p := &filesPlan{dir: spec.SourceURIs[0], format: format,
		sel: storage.Selection{Scope: spec.Scope, Columns: spec.Columns}}
	p.sel.LogSources = selectedLogSources(spec)
	if _, err := p.sel.StreamMatcher(); err != nil {
		return nil, usagef("%w", err)
	}
	for _, name := range spec.Tables {
		ref, err := earthscope.SFG.Find(name)
		if err != nil {
			return nil, usagef("--table: %w", err)
		}
		sch, err := ref.Def.ArrowSchema()
		if err != nil {
			return nil, err
		}
		for _, col := range spec.Columns {
			if !sch.HasField(col) {
				return nil, usagef("--columns: %s has no column %q", ref.Def.Name, col)
			}
		}
		if !slices.ContainsFunc(p.refs, func(r schema.TableRef) bool { return r.Database == ref.Database && r.Def.Name == ref.Def.Name }) {
			p.refs = append(p.refs, ref)
		}
	}
	p.sel.Tables = p.refs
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
func rawLogSource(v string) (edid.LogSource, error) {
	ls, err := edid.ParseLogSource(v)
	if err != nil {
		return ls, usagef("--log-source: %w", err)
	}
	if ls.FileType == "" || ls.Name == "" {
		return ls, usagef("--log-source %q: want <file_type>%s<name> with both parts, e.g. DFOP00%sINSPVAA", v, edid.Sep, edid.Sep)
	}
	return ls, CheckLogSource(ls)
}

// CheckLogSource is a *UsageError unless some table of refs lists ls in its
// Sources (TableDef.Sources); with no refs, any Level 0 table may. A raw
// source, the Level 0 tables of an Iceberg source and sfg rinex check their
// log source with it before any file or table is read.
func CheckLogSource(ls edid.LogSource, refs ...schema.TableRef) error {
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

func fileTypes() []string { return fileparse.FileTypes() }
