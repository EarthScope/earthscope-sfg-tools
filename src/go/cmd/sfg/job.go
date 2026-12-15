package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

// A Job is one run, whole: what is read, what is kept of it, and where it is
// written. Every verb fills one from its flags and the catalog
// configuration; sfg run -f takes one as a JSON or YAML document and reads
// nothing else, so a Job means the same on any machine. In a document every
// key is present (exec alone is optional): null, or "" for text, where the
// run does not use it.
type Job struct {
	APIVersion string `json:"apiVersion"`
	Source     Source `json:"source"`
	Select     Select `json:"select"`
	Sink       Sink   `json:"sink"`
	Exec       *Exec  `json:"exec,omitempty"`
}

const apiVersion = "sfg/v1"

// Source and sink kinds.
const (
	KindRaw     = "raw"     // source: raw files through the parsers, or table files of one table above Level 0
	KindIceberg = "iceberg" // source or sink: a database of a catalog
	KindRINEX   = "rinex"   // source: RINEX or CRINEX files; sink: RINEX files, or (from RINEX) converted ones
	KindArrow   = "arrow"   // source: one table as an Arrow IPC stream on standard input; sink: on standard output
	KindFiles   = "files"   // sink: table files in a directory
	KindQC      = "qc"      // sink: the QC of RINEX files
)

// pairs are the source and sink kinds a Job may connect, and the verb of
// each.
var pairs = map[[2]string]string{
	{KindRaw, KindIceberg}:   "ingest",
	{KindArrow, KindIceberg}: "ingest",
	{KindRaw, KindFiles}:     "parse",
	{KindRaw, KindArrow}:     "parse",
	{KindIceberg, KindFiles}: "export",
	{KindIceberg, KindArrow}: "export",
	{KindRaw, KindRINEX}:     "rinex export",
	{KindIceberg, KindRINEX}: "rinex export",
	{KindRINEX, KindRINEX}:   "convert",
	{KindRINEX, KindQC}:      "rinex qc",
}

type Source struct {
	Kind string `json:"kind"`
	// Paths (raw, rinex) are files; a raw source also takes globs and
	// directories.
	Paths []string `json:"paths"`
	// FileTypes (raw) limits the file types read, each file's told by its
	// name; null is every type.
	FileTypes []string `json:"file_types"`
	// ReadAs (raw) reads every named file as this file type, whatever its
	// name.
	ReadAs  string   `json:"read_as"`
	Catalog *Catalog `json:"catalog"`
}

type Select struct {
	Scope      string   `json:"scope"`       // NET[/STA[/CAMP]]
	Tables     []string `json:"tables"`      // null is every table the source feeds
	LogSources []string `json:"log_sources"` // FILE_TYPE.NAME; null is every stream
	Window     *Window  `json:"window"`      // iceberg source
	Columns    []string `json:"columns"`     // iceberg source; null is all
}

// Window is [start, end) of a table's time column, each RFC 3339 or "" for
// open.
type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type Sink struct {
	Kind    string   `json:"kind"`
	Catalog *Catalog `json:"catalog"`
	// Dir is the directory files go in. "-" is standard output where one
	// file can go there (a converted file, the rinex_qc table as an Arrow
	// stream); "" puts a converted file or a QC report beside its input.
	Dir    string     `json:"dir"`
	Format string     `json:"format"` // files: parquet, csv or arrow
	Prefix string     `json:"prefix"`
	Rinex  *RinexSink `json:"rinex"`
	QC     *QCSink    `json:"qc"`
}

type RinexSink struct {
	Settings string `json:"settings"` // path of a rinex.Settings JSON file, or ""
	ModuloMS int64  `json:"modulo_ms"`
	// Compression is none, crx, gz or crx.gz. From a rinex source it is the
	// conversion: none decompresses CRINEX, crx and crx.gz compress RINEX.
	Compression string  `json:"compression"`
	QC          *QCSink `json:"qc"` // QC of each file written; null for none
}

type QCSink struct {
	Output       []string `json:"output"` // any of report, table, catalog
	ReportFormat string   `json:"report_format"`
	TableFormat  string   `json:"table_format"`
	// LogSource is the stream the RINEX was written from (table, catalog);
	// "" under a rinex sink, which knows it.
	LogSource string   `json:"log_source"`
	Catalog   *Catalog `json:"catalog"`
}

type Exec struct {
	Workers int `json:"workers"` // raw: files parsed at once; 0 is one per CPU
}

// Catalog is a catalog's connection and one of its databases, copied from
// the catalog configuration.
type Catalog struct {
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	URI        string            `json:"uri"`
	Warehouse  string            `json:"warehouse"`
	Region     string            `json:"region"`
	CatalogID  string            `json:"catalog_id"`
	Properties map[string]string `json:"properties"`
	Database   string            `json:"database"` // the database, as the catalog names it
	Schema     string            `json:"schema"`   // the declared database whose tables it holds
	Location   string            `json:"location"`
}

// config is the connection c describes and the declared database it holds.
func (c *Catalog) config() (iceberg.Config, schema.DatabaseDef, error) {
	if c == nil {
		return iceberg.Config{}, schema.DatabaseDef{}, usagef("the catalog is missing: give --catalog and --database")
	}
	db, ok := earthscope.SFG.Database(c.Schema)
	if !ok {
		return iceberg.Config{}, db, usagef("catalog %s database %s: unknown schema %q", c.Name, c.Database, c.Schema)
	}
	if c.Database == "" {
		return iceberg.Config{}, db, usagef("catalog %s: the database is missing", c.Name)
	}
	cfg := iceberg.Config{
		Kind: iceberg.CatalogKind(c.Type), Name: c.Name, URI: c.URI, Warehouse: c.Warehouse,
		Region: c.Region, CatalogID: c.CatalogID, Props: c.Properties,
	}
	// A database under its schema's own name with no location is not
	// mapped: a Glue catalog then finds it under its warehouse.
	if c.Database != c.Schema || c.Location != "" {
		cfg.Databases = map[string]iceberg.Database{c.Schema: {Namespace: c.Database, Location: c.Location}}
	}
	if err := cfg.Validate(); err != nil {
		return cfg, db, usagef("catalog %s: %w", c.Name, err)
	}
	return cfg, db, nil
}

func (c *Catalog) String() string { return c.Name + ":" + c.Database }

// scope parses Select.Scope; "" is the zero Scope.
func (j Job) scope() (fileid.Scope, error) {
	if j.Select.Scope == "" {
		return fileid.Scope{}, nil
	}
	return ParseScope(j.Select.Scope)
}

// window parses Select.Window as [start, end); zero times are open.
func (j Job) window() (start, end time.Time, err error) {
	if j.Select.Window == nil {
		return
	}
	for _, b := range []struct {
		flag, v string
		t       *time.Time
	}{{"start", j.Select.Window.Start, &start}, {"end", j.Select.Window.End, &end}} {
		if b.v != "" {
			if *b.t, err = parseTime(b.v); err != nil {
				return start, end, usagef("--%s: %w", b.flag, err)
			}
		}
	}
	if !start.IsZero() && !end.IsZero() && !start.Before(end) {
		return start, end, usagef("--start %s is not before --end %s", start.Format(time.RFC3339), end.Format(time.RFC3339))
	}
	return start, end, nil
}

func (j Job) workers() int {
	if j.Exec == nil {
		return 0
	}
	return j.Exec.Workers
}

// stdout reports whether j writes its output on standard output.
func (j Job) stdout() bool { return j.Sink.Kind == KindArrow || j.Sink.Dir == "-" }

// strict is a usage error for what a Job leaves to be found when it runs:
// the stream of a RINEX file. sfg run and --strict refuse it.
func (j Job) strict() error {
	if j.Sink.Kind == KindRINEX && j.Source.Kind != KindRINEX && len(j.Select.LogSources) != 1 {
		return usagef("a RINEX file is one stream: name it with --log-source FILE_TYPE.NAME (it is not looked for under --strict or sfg run)")
	}
	return nil
}

// loadJob reads the Job document at path ("-" is standard input), JSON or
// YAML. A missing or unknown key, or a value of the wrong type, is a usage
// error.
func loadJob(path string) (Job, error) {
	var (
		b   []byte
		err error
	)
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return Job{}, usagef("reading the job: %w", err)
	}
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return Job{}, usagef("the job is not JSON or YAML: %w", err)
	}
	if err := checkKeys(doc, reflect.TypeFor[Job](), "job"); err != nil {
		return Job{}, err
	}
	b, err = json.Marshal(doc)
	if err != nil {
		return Job{}, usagef("the job: %w", err)
	}
	var j Job
	if err := json.Unmarshal(b, &j); err != nil {
		return Job{}, usagef("the job: %w", err)
	}
	if j.APIVersion != apiVersion {
		return Job{}, usagef("the job's apiVersion is %q: want %s", j.APIVersion, apiVersion)
	}
	return j, nil
}

// checkKeys is a usage error unless doc, a decoded document, has exactly the
// keys of the struct type t (those not omitempty are required), and so on
// down.
func checkKeys(doc any, t reflect.Type, at string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if doc == nil || t.Kind() != reflect.Struct {
		return nil
	}
	m, ok := doc.(map[string]any)
	if !ok {
		return usagef("%s: want a mapping", at)
	}
	known := map[string]bool{}
	for i := range t.NumField() {
		name, opts, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		known[name] = true
		v, present := m[name]
		if !present {
			if opts == "omitempty" {
				continue
			}
			return usagef("%s.%s is missing: a job states every key (null where it does not apply)", at, name)
		}
		if err := checkKeys(v, t.Field(i).Type, at+"."+name); err != nil {
			return err
		}
	}
	for k := range m {
		if !known[k] {
			return usagef("%s.%s: unknown key", at, k)
		}
	}
	return nil
}

// yamlText is j as a YAML document, with one comment line for each inferred
// value.
func (j Job) yamlText(inferred []convert.Inferred) (string, error) {
	b, err := json.Marshal(j)
	if err != nil {
		return "", err
	}
	// JSON is YAML: read it as a tree, which keeps the keys in order, and
	// write the tree in block style.
	var n yaml.Node
	if err := yaml.Unmarshal(b, &n); err != nil {
		return "", err
	}
	var block func(*yaml.Node)
	block = func(n *yaml.Node) {
		n.Style = 0
		for _, c := range n.Content {
			block(c)
		}
	}
	block(&n)
	var out bytes.Buffer
	for _, in := range inferred {
		fmt.Fprintf(&out, "# inferred: %s %s (%s)\n", in.Flag, in.Value, in.From)
	}
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&n); err != nil {
		return "", err
	}
	return out.String(), enc.Close()
}

// sameJob reports whether a and b are the same document.
func sameJob(a, b Job) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// catalogBlock is the Catalog of the catalog and database named by the flags
// catalog and database of the command, from the catalog configuration. A
// catalog not named is the configuration's default, added to inferred.
func catalogBlock(get func(string) string, catalog, database string, inferred *[]convert.Inferred) (*Catalog, error) {
	path, err := configPath()
	if err != nil {
		return nil, &convert.UsageError{Err: err}
	}
	if strictMode() && path != "" && !rootCmd.PersistentFlags().Changed("config") {
		return nil, usagef("--strict: give the catalog configuration with --config, not $SFG_CONFIG")
	}
	name := get(catalog)
	cfg, db, err := resolveDatabase(path, name, get(database))
	if err != nil {
		return nil, usagef("%s", strings.NewReplacer("--catalog", "--"+catalog, "--database", "--"+database).Replace(err.Error()))
	}
	if name == "" {
		*inferred = append(*inferred, convert.Inferred{Flag: "--" + catalog, Value: cfg.Name, From: "the default catalog of " + path})
	}
	c := &Catalog{
		Name: cfg.Name, Type: string(cfg.Kind), URI: cfg.URI, Warehouse: cfg.Warehouse,
		Region: cfg.Region, CatalogID: cfg.CatalogID, Properties: cfg.Props,
		Database: get(database), Schema: db.Name, Location: cfg.Databases[db.Name].Location,
	}
	if cfg.Kind == iceberg.Local {
		if abs, err := filepath.Abs(c.Warehouse); err == nil {
			c.Warehouse = abs
		}
	}
	return c, nil
}

// qcOutputs is the QC outputs asked for, in the order report, table,
// catalog; both is report and table.
func qcOutputs(given []string) ([]string, error) {
	var out []string
	for _, o := range given {
		switch o {
		case "report", "table", "catalog":
			out = append(out, o)
		case "both":
			out = append(out, "report", "table")
		default:
			return nil, usagef("QC output %q: want report, table, catalog or both", o)
		}
	}
	order := []string{"report", "table", "catalog"}
	return slices.DeleteFunc(order, func(o string) bool { return !slices.Contains(out, o) }), nil
}
