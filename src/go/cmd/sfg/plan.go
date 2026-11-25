package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	rawio "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/raw"
)

// Conversion is a checked Spec, ready to run: the Reader and Writer it
// connects (an Iceberg one is opened by Run, so that nothing connects before
// the flags are checked) and the Selection it reads.
type Conversion struct {
	spec   Spec
	tables []schema.TableRef // the tables the source reads
	sel    storage.Selection

	reader storage.Reader
	writer storage.Writer
	// openReader and openWriter make the Reader or Writer when it is nil.
	openReader func(context.Context) (storage.Reader, error)
	openWriter func(context.Context) (storage.Writer, error)
}

// NewConversion checks spec's values and builds its reader and writer. An Iceberg
// source or sink without a URI takes its catalog's configured warehouse
// (see iceberg.Config.DefaultWarehouse). Every error is a *usageError.
func NewConversion(spec Spec) (*Conversion, error) {
	if _, ok := sources[spec.Source]; !ok {
		return nil, usagef("--source %q: want one of %s", spec.Source, kinds(sources))
	}
	if _, ok := sinks[spec.Sink]; !ok {
		return nil, usagef("--sink %q: want one of %s", spec.Sink, kinds(sinks))
	}
	if spec.Source == SourceIceberg && len(spec.SourceURIs) == 0 {
		if wh := defaultWarehouse(spec.SourceCatalog); wh != "" {
			spec.SourceURIs = []string{wh}
		}
	}
	if spec.Sink == SinkIceberg && spec.SinkURI == "" {
		spec.SinkURI = defaultWarehouse(spec.SinkCatalog)
	}
	if len(spec.SourceURIs) == 0 || slices.Contains(spec.SourceURIs, "") {
		return nil, usagef("--source-uri is required: %s", uriHint(spec.Source, spec.SourceCatalog, "source"))
	}
	if spec.SinkURI == "" {
		return nil, usagef("--sink-uri is required: %s", uriHint(spec.Sink, spec.SinkCatalog, "sink"))
	}
	c := &Conversion{spec: spec}
	if spec.Scope.Network == "" {
		return nil, usagef("--scope is required")
	}

	switch spec.Source {
	case SourceIceberg:
		plan, err := checkIcebergSource(spec)
		if err != nil {
			return nil, err
		}
		c.tables, c.sel = plan.refs, plan.sel
		c.openReader = func(ctx context.Context) (storage.Reader, error) {
			return openIcebergReader(ctx, plan.cfg, plan.refs)
		}
	case SourceRaw:
		plan, err := checkRawSource(spec)
		if err != nil {
			return nil, err
		}
		c.tables = plan.tables
		asGiven := !spec.TypesFromNames && len(plan.types) == 1
		if c.reader, err = newRawReader(spec.SourceURIs, plan.types, spec.MaxFiles, spec.Workers, asGiven); err != nil {
			return nil, usagef("--source-uri: %w", err)
		}
		c.sel = storage.Selection{Scope: spec.Scope, Tables: plan.tables}
		if !plan.logSource.IsAll() {
			c.sel.LogSources = []edid.LogSource{plan.logSource}
		}
	case SourceFiles:
		plan, err := checkFilesSource(spec)
		if err != nil {
			return nil, err
		}
		rdr, err := files.NewReader(plan.dir, plan.format)
		if err != nil {
			return nil, usagef("--source-uri: %w", err)
		}
		c.tables, c.sel, c.reader = plan.refs, plan.sel, rdr
		if len(c.tables) == 0 {
			c.tables = rdr.Tables()
		}
		if len(c.tables) == 0 {
			return nil, usagef("--source-uri %s holds no %s files under <database>/<table>/", plan.dir, plan.format)
		}
	}

	switch spec.Sink {
	case SinkFiles:
		if !slices.Contains([]files.Format{files.Parquet, files.CSV, files.Arrow}, files.Format(spec.TableFormat)) {
			return nil, usagef("--table-format %q: want %s, %s or %s", spec.TableFormat, files.Parquet, files.CSV, files.Arrow)
		}
		w, err := files.NewWriter(spec.SinkURI, files.Format(spec.TableFormat))
		if err != nil {
			return nil, usagef("--sink-uri: %w", err)
		}
		c.writer = w
	case SinkIceberg:
		sinkCfg, err := iceberg.ParseConfig(spec.SinkCatalog, spec.SinkURI)
		if err != nil {
			return nil, usagef("--sink-catalog: %w", err)
		}
		opts := []iceberg.Option{iceberg.Create(), iceberg.DatabasePrefix(spec.SinkDatabasePrefix)}
		if spec.Source == SourceIceberg {
			if spec.SourceCatalog == spec.SinkCatalog && spec.SourceDatabasePrefix == spec.SinkDatabasePrefix &&
				sameWarehouse(spec.SourceURIs[0], spec.SinkURI) {
				return nil, usagef("--source-uri and --sink-uri are the same %s warehouse (and database prefix): a table can't be copied onto itself", spec.SinkCatalog)
			}
			opts = append(opts, iceberg.Properties(map[string]string{
				PropCopySource:    spec.SourceCatalog + ":" + spec.SourceURIs[0],
				PropCopySelection: selectionString(spec),
			}))
		}
		def := earthscope.SFG.Only(c.tables...)
		c.openWriter = func(ctx context.Context) (storage.Writer, error) {
			w, err := iceberg.New(ctx, sinkCfg, def, opts...)
			if err != nil {
				return nil, err
			}
			return w, nil
		}
	}
	return c, nil
}

// newRawReader is the raw Reader of files (files, globs or directories) of
// types; asGiven takes every file as one of types instead of telling its type
// by its name.
func newRawReader(uris, types []string, maxFiles, workers int, asGiven bool) (storage.Reader, error) {
	opts := []rawio.Option{rawio.Types(types...), rawio.MaxFiles(maxFiles), rawio.Workers(workers)}
	if asGiven {
		opts = append(opts, rawio.AsGiven())
	}
	return rawio.NewReader(uris, opts...)
}

// openIcebergReader connects to the catalog cfg names, to read refs.
func openIcebergReader(ctx context.Context, cfg iceberg.Config, refs []schema.TableRef) (storage.Reader, error) {
	r, err := iceberg.New(ctx, cfg, earthscope.SFG.Only(refs...))
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Snapshot summary properties of rows copied from another catalog.
const (
	PropCopySource    = "sfg.copy-source"    // <catalog>:<warehouse>
	PropCopySelection = "sfg.copy-selection" // the --scope, --source-type, --log-source, --start and --end used
)

// defaultWarehouse is the warehouse the iceberg-go configuration gives the
// --catalog name, or "". An invalid name is reported when the endpoint's
// Config is parsed.
func defaultWarehouse(name string) string {
	cfg, _ := iceberg.ParseConfig(name, "")
	return cfg.DefaultWarehouse()
}

// sameWarehouse reports whether two warehouse URIs name the same place.
// uriHint says why an endpoint of kind needs its URI.
func uriHint(kind, cat, side string) string {
	switch {
	case kind == SourceRaw:
		return "the raw files, globs or directories"
	case kind == SourceFiles:
		return "the directory of <database>/<table>/ files"
	case kind == SinkFiles:
		return "the output directory"
	case cat == string(iceberg.Local):
		return "the local warehouse directory"
	case cat == string(iceberg.Glue):
		return "the S3 warehouse, e.g. s3://bucket/prefix"
	default:
		return fmt.Sprintf("--%s-catalog %q has no warehouse in the iceberg-go configuration", side, cat)
	}
}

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

// selectionString is spec's row selection as flags, for a snapshot summary.
func selectionString(spec Spec) string {
	parts := []string{"--scope " + scopeString(spec.Scope)}
	if len(spec.SourceTypes) > 0 {
		parts = append(parts, "--source-type "+strings.Join(spec.SourceTypes, ","))
	}
	if spec.LogSource != "" {
		parts = append(parts, "--log-source "+spec.LogSource)
	}
	if !spec.Start.IsZero() {
		parts = append(parts, "--start "+timeString(spec.Start))
	}
	if !spec.End.IsZero() {
		parts = append(parts, "--end "+timeString(spec.End))
	}
	return strings.Join(parts, " ")
}

// Run carries out the conversion with convert.Run, and adds what was asked
// for to its Result. A table or batch that fails is recorded in the result
// and the run moves on; the returned error is a fatal one, after which the
// result holds what was done before it. A usage error found by Run (the
// writer does not accept a table) returns a nil Result.
func (c *Conversion) Run(ctx context.Context) (*convert.Result, error) {
	r := c.reader
	if r == nil {
		var err error
		if r, err = c.openReader(ctx); err != nil {
			res := c.result()
			res.AddError("source", strings.Join(c.spec.SourceURIs, " "), err)
			return res, err
		}
	}
	if cl, ok := r.(io.Closer); ok {
		defer cl.Close()
	}
	w := c.writer
	if w == nil {
		var err error
		if w, err = c.openWriter(ctx); err != nil {
			res := c.result()
			res.AddError("sink", c.spec.SinkURI, err)
			return res, err
		}
	}
	res, err := convert.Run(ctx, r, w, c.sel)
	if res == nil {
		return nil, err // a usage error
	}
	meta := c.result()
	res.Source, res.Sink, res.Scope, res.Selection = meta.Source, meta.Sink, meta.Scope, meta.Selection
	for i, e := range res.Errors {
		switch {
		case e.Stage == "source" && e.Subject == "":
			res.Errors[i].Subject = strings.Join(c.spec.SourceURIs, " ")
		case e.Stage == "sink" && e.Subject == "":
			res.Errors[i].Subject = c.spec.SinkURI
		}
	}
	return res, err
}

func sourceEndpoint(s Spec) *convert.Endpoint {
	e := &convert.Endpoint{Kind: s.Source, Catalog: s.SourceCatalog, Types: s.SourceTypes}
	if len(s.SourceURIs) > 0 {
		e.URI = s.SourceURIs[0]
	}
	if len(s.SourceURIs) > 1 {
		e.URIs = s.SourceURIs
	}
	return e
}

func (c *Conversion) result() *convert.Result {
	s := c.spec
	res := &convert.Result{
		Schema:  convert.ResultSchema,
		Command: "convert",
		Source:  sourceEndpoint(s),
		Sink:    &convert.Endpoint{Kind: s.Sink, URI: s.SinkURI, Catalog: s.SinkCatalog, TableFormat: s.TableFormat},
		Scope:   scopeString(s.Scope),
		Selection: &convert.Selection{
			LogSource: s.LogSource,
			Start:     timeString(s.Start),
			End:       timeString(s.End),
			Columns:   s.Columns,
		},
		Inputs:  []convert.Input{},
		Streams: []convert.Stream{},
		Outputs: []convert.Output{},
		Errors:  []convert.Error{},
	}
	for _, ref := range c.tables {
		res.Source.Tables = append(res.Source.Tables, ref.String())
	}
	return res
}

func scopeString(s edid.Scope) string {
	out := s.Network
	for _, p := range []string{s.Station, s.Campaign} {
		if p != "" {
			out += "/" + p
		}
	}
	return out
}

func timeString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
