package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/apache/arrow-go/v18/arrow"
	gnssrinex "gitlab.com/earthscope/gnsstools/codecs/rinex"
	"gitlab.com/earthscope/gnsstools/compress/crinex"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/registry"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	rawio "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/raw"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/rinex"
)

// A runFunc carries out a checked Job. A table, batch or file that fails is
// recorded in the Result and the run moves on; the error is a fatal one,
// after which the Result holds what was done before it. A usage error found
// only when running returns a nil Result.
type runFunc func(context.Context) (*convert.Result, error)

// prepare checks j, connecting to nothing, and returns its run. Every error
// is a usage error.
func (j Job) prepare() (runFunc, error) {
	switch pairs[[2]string{j.Source.Kind, j.Sink.Kind}] {
	case "ingest", "parse", "export":
		return j.prepareTables()
	case "rinex export":
		return j.prepareRINEX()
	case "rinex qc":
		return j.prepareQC()
	case "convert":
		return j.prepareConvert()
	}
	var allowed []string
	for p := range pairs {
		allowed = append(allowed, p[0]+" to "+p[1])
	}
	sort.Strings(allowed)
	return nil, usagef("a %q source cannot feed a %q sink (allowed: %s)", j.Source.Kind, j.Sink.Kind, strings.Join(allowed, ", "))
}

// prepareTables is the run of an ingest, parse or export: a raw or Iceberg
// Reader into the Iceberg, files or Arrow stream Writer.
func (j Job) prepareTables() (runFunc, error) {
	scope, err := j.scope()
	if err != nil {
		return nil, err
	}
	if scope.Network == "" {
		return nil, usagef("--scope is required")
	}
	var (
		tables     []schema.TableRef // the tables the source reads
		sel        storage.Selection
		openReader func(context.Context) (storage.Reader, error)
		openWriter func(context.Context) (storage.Writer, error)
		source     = strings.Join(j.Source.Paths, " ")
		sink       = j.Sink.Dir
	)
	if j.Source.Kind == KindIceberg {
		cfg, db, err := j.Source.Catalog.config()
		if err != nil {
			return nil, err
		}
		plan, err := checkIcebergSource(j, scope, db)
		if err != nil {
			return nil, err
		}
		tables, sel, source = plan.refs, plan.sel, j.Source.Catalog.String()
		openReader = func(ctx context.Context) (storage.Reader, error) {
			return openIcebergReader(ctx, cfg, plan.refs)
		}
	} else {
		var db *schema.DatabaseDef // the database written
		if j.Sink.Kind == KindIceberg {
			_, def, err := j.Sink.Catalog.config()
			if err != nil {
				return nil, err
			}
			db = &def
		}
		plan, err := checkRawSource(j, scope, db)
		if err != nil {
			return nil, err
		}
		paths := j.Source.Paths
		switch {
		case plan.stdin && len(paths) > 0:
			return nil, usagef("--stdin reads the rows from standard input: it takes no files")
		case plan.stdin:
			paths, source = []string{rawio.StdinPath}, "-"
		case len(paths) == 0 || slices.Contains(paths, ""):
			return nil, usagef("give the files, globs or directories to read")
		}
		tables = plan.tables
		sel = storage.Selection{Scope: scope, Tables: plan.tables, LogSources: plan.logSources}
		// Standard input is read only by a run; files are found now.
		openReader = func(context.Context) (storage.Reader, error) {
			r, err := newRawReader(paths, plan)
			if err != nil && plan.stdin {
				return nil, usagef("--stdin: %w", err)
			}
			return r, err
		}
		if !plan.stdin {
			r, err := newRawReader(paths, plan)
			if err != nil {
				return nil, usagef("%w", err)
			}
			openReader = func(context.Context) (storage.Reader, error) { return r, nil }
		}
	}

	switch j.Sink.Kind {
	case KindFiles:
		if j.Sink.Dir == "" || j.Sink.Dir == "-" {
			return nil, usagef("give --out-dir, the directory to write the files in, or --stdout for one table as an Arrow stream")
		}
		if !slices.Contains([]files.Format{files.Parquet, files.CSV, files.Arrow}, files.Format(j.Sink.Format)) {
			return nil, usagef("--format %q: want %s, %s or %s", j.Sink.Format, files.Parquet, files.CSV, files.Arrow)
		}
		if err := checkPrefix(j.Sink.Prefix); err != nil {
			return nil, err
		}
		w, err := files.NewWriter(j.Sink.Dir, files.Format(j.Sink.Format), files.Named(scope, j.Sink.Prefix))
		if err != nil {
			return nil, usagef("--out-dir: %w", err)
		}
		openWriter = func(context.Context) (storage.Writer, error) { return w, nil }
	case KindArrow:
		if len(tables) != 1 {
			return nil, usagef("--stdout sends one table: give exactly one --table (the selection has %d: %s)",
				len(tables), refNames(tables))
		}
		empty, err := emptySchema(tables[0], j.Select.Columns)
		if err != nil {
			return nil, usagef("%w", err)
		}
		sink = "-"
		openWriter = func(context.Context) (storage.Writer, error) { return files.NewStreamWriter(os.Stdout, empty), nil }
	case KindIceberg:
		cfg, _, err := j.Sink.Catalog.config()
		if err != nil {
			return nil, err
		}
		def := earthscope.SFG.Only(tables...)
		sink = j.Sink.Catalog.String()
		openWriter = func(ctx context.Context) (storage.Writer, error) {
			w, err := iceberg.New(ctx, cfg, def, iceberg.Create())
			if err != nil {
				return nil, err
			}
			return iceberg.NewAdapter(w, def), nil
		}
	}

	return func(ctx context.Context) (*convert.Result, error) {
		r, err := openReader(ctx)
		if errors.Is(err, convert.ErrUsage) {
			return nil, err
		}
		if err != nil {
			res := convert.NewResult()
			res.AddError("source", source, err)
			return res, err
		}
		defer closeReader(r)
		w, err := openWriter(ctx)
		if err != nil {
			res := convert.NewResult()
			res.AddError("sink", sink, err)
			return res, err
		}
		res, err := convert.Run(ctx, r, w, sel)
		if res == nil {
			return nil, err // a usage error
		}
		// A table with no rows has no file: it is listed with rows 0 and no path.
		if j.Sink.Kind == KindFiles && len(res.Outputs) > 0 {
			for _, ref := range tables {
				if !slices.ContainsFunc(res.Outputs, func(o convert.Output) bool { return o.Table == ref.String() }) {
					res.Outputs = append(res.Outputs, convert.Output{Kind: "file", Table: ref.String()})
				}
			}
		}
		for i, e := range res.Errors {
			switch {
			case e.Stage == "source" && e.Subject == "":
				res.Errors[i].Subject = source
			case e.Stage == "sink" && e.Subject == "":
				res.Errors[i].Subject = sink
			}
		}
		return res, err
	}, nil
}

// noScope stamps the rows of raw files written as RINEX when no scope is
// given: RINEX never shows it.
var noScope = fileid.Scope{Network: "rinex", Station: "rinex", Campaign: "rinex"}

// prepareRINEX is the run of a rinex export: the gnss_observations of one
// stream, from raw files or a catalog, into the RINEX Writer, then the QC and
// the compression of each file written.
func (j Job) prepareRINEX() (runFunc, error) {
	rs := j.Sink.Rinex
	if rs == nil {
		return nil, usagef("a rinex sink needs its rinex block")
	}
	dir, prefix := j.Sink.Dir, j.Sink.Prefix
	if dir == "" || dir == "-" {
		return nil, usagef("give --out-dir, the directory the RINEX files go in")
	}
	scope, err := j.scope()
	if err != nil {
		return nil, err
	}
	if scope.Campaign == "" {
		return nil, usagef("--scope: want the full NET/STA/CAMP")
	}
	obs := earthscope.L0GNSSObs
	if t := j.Select.Tables; len(t) > 1 || (len(t) == 1 && t[0] != obs.Def.Name) || len(j.Select.Columns) > 0 {
		return nil, usagef("RINEX is written from the whole %s table: it takes no tables or columns", obs.Def.Name)
	}
	sel := storage.Selection{Scope: scope, Tables: []schema.TableRef{obs}}
	var stream fileid.LogSource
	switch len(j.Select.LogSources) {
	case 0:
	case 1:
		if stream, err = sourceStream(j.Select.LogSources[0]); err != nil {
			return nil, err
		}
		sel.LogSources = []fileid.LogSource{stream}
	default:
		return nil, usagef("a RINEX file is one stream: give one --log-source")
	}
	if rs.ModuloMS < 0 {
		return nil, usagef("--modulo-ms %d: want 0 or more", rs.ModuloMS)
	}
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"none", "crx", "gz", "crx.gz"}, rs.Compression) {
		return nil, usagef("compression %q: want none, crx, gz or crx.gz", rs.Compression)
	}
	hatanaka, gz := strings.HasPrefix(rs.Compression, "crx"), strings.HasSuffix(rs.Compression, "gz")
	var qc *qcPlan
	if rs.QC != nil {
		if scope == noScope && slices.ContainsFunc(rs.QC.Output, func(o string) bool { return o != "report" }) {
			return nil, usagef("--qc table and catalog need --scope NET/STA/CAMP: it is in every row's stream")
		}
		if qc, err = newQCPlan(*rs.QC, scope, stream, dir, prefix); err != nil {
			return nil, err
		}
	}
	start, end, err := j.window()
	if err != nil {
		return nil, err
	}
	settings := gnssrinex.NewSettings()
	if scope != noScope {
		settings.MarkerName = scope.Station
	}
	if rs.Settings != "" {
		b, err := os.ReadFile(rs.Settings)
		if err != nil {
			return nil, usagef("--settings: %w", err)
		}
		if err := json.Unmarshal(b, settings); err != nil {
			return nil, usagef("--settings %s: %w", rs.Settings, err)
		}
	}

	var open func(context.Context) (storage.Reader, error)
	source := strings.Join(j.Source.Paths, " ")
	if j.Source.Kind == KindIceberg {
		cfg, db, err := j.Source.Catalog.config()
		if err != nil {
			return nil, err
		}
		if db.Name != obs.Database {
			return nil, usagef("--database %s holds %s tables: gnss_observations is in a %s database", j.Source.Catalog.Database, db.Name, obs.Database)
		}
		sel.Window = timeWindow(start, end)
		if _, err := sel.Filter(obs.Def); err != nil {
			return nil, usagef("%w", err)
		}
		source = j.Source.Catalog.String()
		open = func(ctx context.Context) (storage.Reader, error) { return openIcebergReader(ctx, cfg, sel.Tables) }
	} else {
		if j.Select.Window != nil {
			return nil, usagef("--start, --end and --day select from a catalog; raw files are written whole")
		}
		if rs.Settings == "" {
			return nil, usagef("raw files need --settings, the rinex.Settings JSON for the header")
		}
		if len(j.Source.Paths) == 0 {
			return nil, usagef("give raw files to read, or --catalog and --database to read a catalog (one of the two)")
		}
		fileType := cmpOr(j.Source.ReadAs, string(stream.FileType))
		if fileType == "" {
			if fileType, err = observationFileType(j.Source.Paths); err != nil {
				return nil, err
			}
		}
		rdr, err := newRawReader(j.Source.Paths, &rawPlan{types: []string{fileType}, asGiven: true, workers: j.workers()})
		if err != nil {
			return nil, usagef("%w", err)
		}
		open = func(context.Context) (storage.Reader, error) { return rdr, nil }
	}

	return func(ctx context.Context) (*convert.Result, error) {
		rdr, err := open(ctx)
		if err != nil {
			res := convert.NewResult()
			res.AddError("source", source, err)
			return res, err
		}
		defer closeReader(rdr)
		res, err := convert.Run(ctx, rdr, rinex.NewWriter(dir, settings, rs.ModuloMS, prefix), sel)
		if res == nil {
			return nil, err // the Writer refused a table: a usage error
		}
		for _, e := range res.Errors {
			if e.Stage == "usage" { // several streams for one RINEX file
				return nil, usagef("%s: choose one with --log-source FILE_TYPE.NAME", e.Message)
			}
		}
		if len(res.Outputs) == 0 {
			return res, err
		}
		written := len(res.Outputs) // the RINEX files; QC outputs follow them
		if qc != nil {
			if qc.logSource.FileType == "" { // the one stream found
				qc.logSource, _ = fileid.ParseLogSource(strings.Join(strings.Split(res.Streams[0].EDID, fileid.Sep)[3:], fileid.Sep))
			}
			paths := make([]string, written)
			for i, o := range res.Outputs {
				paths[i] = o.Path
			}
			streams := res.Streams // QC's rows are outputs of this run, not its streams
			if qcErr := qc.run(ctx, paths, res, false); qcErr != nil && err == nil {
				err = qcErr
			}
			res.Streams = streams
		}
		if hatanaka || gz {
			for i := range res.Outputs[:written] {
				if cerr := compressRINEX(&res.Outputs[i], hatanaka, gz); cerr != nil {
					res.AddError("compress", res.Outputs[i].Path, cerr)
				}
			}
		}
		return res, err
	}, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// observationFileType is the one file type of the raw files at paths, told
// by their names, among those that feed gnss_observations.
func observationFileType(paths []string) (string, error) {
	var types []string
	for _, p := range paths {
		ft, err := registry.For(p)
		if err != nil || !slices.ContainsFunc(registry.Tables(ft), func(r schema.TableRef) bool { return r.String() == earthscope.L0GNSSObs.String() }) {
			return "", usagef("%s: its name is not a file type with GNSS observations; say which with --log-source FILE_TYPE.NAME", p)
		}
		if !slices.Contains(types, string(ft)) {
			types = append(types, string(ft))
		}
	}
	if len(types) != 1 {
		return "", usagef("the files are of several types (%s): give those of one, or pick with --log-source FILE_TYPE.NAME", strings.Join(types, ", "))
	}
	return types[0], nil
}

// sourceStream parses a log source as a declared gnss_observations stream.
func sourceStream(v string) (fileid.LogSource, error) {
	ls, err := fileid.ParseLogSource(v)
	if err != nil || ls.FileType == "" || ls.LogType == "" {
		return ls, usagef("--log-source %q: want <file_type>%s<name>, e.g. NOV770%sRANGECMP5B", v, fileid.Sep, fileid.Sep)
	}
	ls.FileType = fileid.InputFileType(strings.ToUpper(string(ls.FileType)))
	return ls, CheckLogSource(ls, earthscope.L0GNSSObs)
}

// prepareQC is the run of a rinex qc: each RINEX file checked once, and its
// reports and rinex_qc rows written.
func (j Job) prepareQC() (runFunc, error) {
	if j.Sink.QC == nil {
		return nil, usagef("a qc sink needs its qc block")
	}
	if len(j.Source.Paths) == 0 {
		return nil, usagef("give the RINEX files to check")
	}
	scope, err := j.scope()
	if err != nil {
		return nil, err
	}
	var ls fileid.LogSource
	if v := j.Sink.QC.LogSource; v != "" {
		if ls, err = sourceStream(v); err != nil {
			return nil, err
		}
	}
	q, err := newQCPlan(*j.Sink.QC, scope, ls, j.Sink.Dir, j.Sink.Prefix)
	if err != nil {
		return nil, err
	}
	if (q.table || q.catalog) && ls.FileType == "" {
		return nil, usagef("QC rows (table, catalog) need --log-source FILE_TYPE.NAME, the stream the RINEX was written from")
	}
	return func(ctx context.Context) (*convert.Result, error) {
		res := convert.NewResult()
		return res, q.run(ctx, j.Source.Paths, res, true)
	}, nil
}

// prepareConvert is the run of a convert: each RINEX file Hatanaka-compressed,
// or each CRINEX file decompressed.
func (j Job) prepareConvert() (runFunc, error) {
	rs := j.Sink.Rinex
	if rs == nil {
		return nil, usagef("a rinex sink needs its rinex block")
	}
	paths, outDir, prefix := j.Source.Paths, j.Sink.Dir, j.Sink.Prefix
	stdout := outDir == "-"
	inType, ext := "CRINEX", ".rnx"
	conv := crinex.CrinexDecompress
	switch rs.Compression {
	case "none":
	case "crx", "crx.gz":
		gz := rs.Compression == "crx.gz"
		inType, ext = "RINEX", "."+rs.Compression
		conv = func(in, out string) error { return crinex.CrinexCompress(in, out, gz) }
	default:
		return nil, usagef("compression %q: converting RINEX takes none (--to-rinex), crx or crx.gz (--to-crinex, --gzip)", rs.Compression)
	}
	switch {
	case len(paths) == 0:
		return nil, usagef("give the files to convert")
	case stdout && (len(paths) != 1 || prefix != ""):
		return nil, usagef("--stdout writes one file to standard output: give one file, and no --out-dir or --file-prefix")
	}
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	return func(context.Context) (*convert.Result, error) {
		res := convert.NewResult()
		var first error
		for _, in := range paths {
			out := "-"
			if !stdout {
				out = rinexPath(in, ext, prefix, outDir)
			}
			err := error(nil)
			switch {
			case out == in:
				err = fmt.Errorf("%s would be written over itself: it already has the extension %s", in, ext)
			case outDir != "" && !stdout:
				err = os.MkdirAll(outDir, 0o755)
			}
			if err == nil {
				err = conv(in, out)
			}
			if err != nil {
				res.Inputs = append(res.Inputs, convert.Input{Path: in, Type: inType, Status: "failed", Error: err.Error()})
				res.AddError("convert", in, err)
				if first == nil {
					first = err
				}
				continue
			}
			res.Inputs = append(res.Inputs, convert.Input{Path: in, Type: inType, Status: "ok"})
			o := convert.Output{Kind: "file", Path: out}
			if info, err := os.Stat(out); err == nil && !stdout {
				o.Bytes = info.Size()
			}
			res.Outputs = append(res.Outputs, o)
		}
		if len(res.Outputs) > 0 {
			first = nil // some files were converted: a partial run, not a fatal one
		}
		return res, first
	}, nil
}

// resolveDatabase finds the catalog name ("" for the default) in the SFG
// configuration at path, and its database named database there: the
// connection, and the declared database whose tables it holds. A catalog
// that maps no namespace to a declared database holds it under its own name.
func resolveDatabase(path, name, database string) (iceberg.Config, schema.DatabaseDef, error) {
	none := schema.DatabaseDef{}
	if path == "" {
		return iceberg.Config{}, none, errors.New("--catalog and --database name an entry of the SFG catalog configuration: give --config or set SFG_CONFIG (sfg catalog add makes one)")
	}
	cfg, err := resolveCatalog(path, name)
	if err != nil {
		return cfg, none, fmt.Errorf("--catalog: %w", err)
	}
	if database == "" {
		return cfg, none, fmt.Errorf("--database is required: a database of catalog %s", cfg.Name)
	}
	declared := database
	for name, mapped := range cfg.Databases {
		if mapped.Namespace == database {
			declared = name
		}
	}
	db, ok := earthscope.SFG.Database(declared)
	if m, mapped := cfg.Databases[declared]; !ok || (mapped && m.Namespace != database) || (!mapped && len(cfg.Databases) > 0) {
		var have []string
		for _, d := range earthscope.SFG.Databases {
			if m, ok := cfg.Databases[d.Name]; ok {
				have = append(have, fmt.Sprintf("%s (schema %s)", m.Namespace, d.Name))
			} else if len(cfg.Databases) == 0 {
				have = append(have, d.Name)
			}
		}
		return cfg, none, fmt.Errorf("--database %q: not a database of catalog %s (it has %s)", database, cfg.Name, strings.Join(have, ", "))
	}
	return cfg, db, nil
}

// emptySchema is the schema of ref's rows with columns (all when empty), in
// that order: what an arrow sink sends when no rows are selected.
func emptySchema(ref schema.TableRef, columns []string) (*arrow.Schema, error) {
	full, err := ref.Def.ArrowSchema()
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return full, nil
	}
	fields := make([]arrow.Field, 0, len(columns))
	for _, name := range columns {
		i := full.FieldIndices(name)
		if len(i) == 0 {
			return nil, fmt.Errorf("--columns: %s has no column %q", ref.Def.Name, name)
		}
		fields = append(fields, full.Field(i[0]))
	}
	return arrow.NewSchema(fields, nil), nil
}

func refNames(refs []schema.TableRef) string {
	names := make([]string, len(refs))
	for i, r := range refs {
		names[i] = r.String()
	}
	return strings.Join(names, ", ")
}

// newRawReader is the raw Reader of the files, globs or directories uris, as
// plan reads them.
func newRawReader(uris []string, plan *rawPlan) (storage.Reader, error) {
	opts := []rawio.Option{rawio.Types(plan.types...), rawio.Workers(plan.workers)}
	if plan.asGiven {
		opts = append(opts, rawio.AsGiven())
	}
	if plan.tableFile != nil {
		opts = append(opts, rawio.Table(*plan.tableFile))
	}
	if plan.stdin {
		opts = append(opts, rawio.Stdin(os.Stdin))
	}
	if plan.input.FileType != "" {
		opts = append(opts, rawio.SourceStream(plan.input))
	}
	return rawio.NewReader(uris, opts...)
}

// closeReader closes r's connection, if it holds one: an io.Closer, or the
// Iceberg adapter, which is also a Writer (it wrote nothing as a Reader).
func closeReader(r storage.Reader) {
	switch c := r.(type) {
	case io.Closer:
		c.Close()
	case storage.Writer:
		_, _ = c.Close()
	}
}

// openIcebergReader connects to the catalog cfg names, to read refs.
func openIcebergReader(ctx context.Context, cfg iceberg.Config, refs []schema.TableRef) (storage.Reader, error) {
	r, err := iceberg.New(ctx, cfg, earthscope.SFG.Only(refs...))
	if err != nil {
		return nil, err
	}
	return iceberg.NewAdapter(r, earthscope.SFG.Only(refs...)), nil
}

// sameWarehouse reports whether two warehouse URIs name the same place.
func sameWarehouse(a, b string) bool {
	clean := func(u string) string {
		if strings.Contains(u, "://") {
			return strings.TrimSuffix(u, "/")
		}
		if abs, err := filepath.Abs(u); err == nil {
			return abs
		}
		return filepath.Clean(u)
	}
	return clean(a) == clean(b)
}
