package main

// Core table abstractions, stubbed. Three ideas, kept apart:
//
//   - Definition: what a table is (schema, layout). Pure data; knows nothing
//     of where it lives or what feeds it.
//   - Declaration: which databases and catalog list which definitions.
//     Also pure data.
//   - Instance: one live Iceberg table in one connected catalog, with its
//     own current schema, snapshots and data. Created or opened from a
//     Catalog; accepts Arrow data and never knows where it came from.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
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
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	sfgiceberg "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/table"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"
)

// errStub is returned by every stubbed function.
var errStub = errors.New("not implemented")

// ---------------------------------------------------------------------------
// Definitions
// ---------------------------------------------------------------------------

// TableDefinition is what a table is: name, schema and layout. It does not
// say which database lists it, which catalog holds it, or what feeds it.
type TableDefinition struct {
	Name          string
	Doc           string
	Schema        *iceberg.Schema
	PartitionSpec iceberg.PartitionSpec
	SortOrder     table.SortOrder
	Properties    iceberg.Properties
}

// ArrowSchema is the Arrow schema data written to this table must have,
// derived from the Iceberg schema (with field IDs). The Iceberg schema is
// the only place a column's type is defined.
func (d TableDefinition) ArrowSchema() (*arrow.Schema, error) {
	return table.SchemaToArrowSchema(d.Schema, nil, true, false)
}

// ---------------------------------------------------------------------------
// Declarations
// ---------------------------------------------------------------------------

// DatabaseDefinition declares a database (a level) and the tables it lists.
// The same TableDefinition may be listed by several databases.
type DatabaseDefinition struct {
	Name        string
	Description string
	Tables      []TableDefinition
}

// CatalogDefinition declares a catalog: the databases it holds. It is the
// whole declared shape of a catalog, independent of any connection.
type CatalogDefinition struct {
	Name      string
	Databases []DatabaseDefinition
}

// TableIdent addresses one table placement: a table name within a database.
// It is how callers name an instance without holding its definition.
type TableIdent struct {
	Database string
	Table    string
}

// TableConfig places a definition: where its instance is addressed and,
// when it must be created, where its data goes.
type TableConfig struct {
	DatabaseName      string `yaml:"databaseName" json:"databaseName"`
	TableName         string `yaml:"tableName" json:"tableName"`
	WarehouseLocation string `yaml:"warehouseLocation" json:"warehouseLocation"` // "" uses the catalog's default
}

// Ident is the placement's address.
func (c TableConfig) Ident() TableIdent {
	return TableIdent{Database: c.DatabaseName, Table: c.TableName}
}

type DatabaseConfig struct {
	Name              string        `yaml:"name" json:"name"`
	Description       string        `yaml:"description" json:"description"`
	Tables            []TableConfig `yaml:"tables" json:"tables"`
	WarehouseLocation string        `yaml:"warehouseLocation" json:"warehouseLocation"` // "" uses the catalog's default
}

// ---------------------------------------------------------------------------
// Connection
// ---------------------------------------------------------------------------

// CatalogType identifies the Iceberg catalog backend.
type CatalogType string

const (
	CatalogTypeGlue CatalogType = "glue"
	CatalogTypeSQL  CatalogType = "sql"
	CatalogTypeREST CatalogType = "rest"
)

// CatalogConfig holds catalog-specific connection and authentication configuration.
type CatalogConfig struct {
	// Type is the catalog backend (glue, sql, rest). Defaults to CatalogTypeGlue.
	Type CatalogType `yaml:"type" json:"type"`

	// URI is the catalog connection URI.
	//   sql:  path to the SQLite database file, e.g. "file:/path/to/catalog.db"
	//   rest: HTTP endpoint, e.g. "http://localhost:8181"
	//   glue: unused
	URI string `yaml:"uri" json:"uri"`

	// SQLDialect is the SQL dialect for sql-backed catalogs (default: "sqlite").
	SQLDialect string `yaml:"sqlDialect" json:"sqlDialect"`

	// SQLDriver is the database/sql driver name for sql-backed catalogs (default: "sqlite").
	// The "sqlite" driver is provided by modernc.org/sqlite (no CGO required).
	SQLDriver string `yaml:"sqlDriver" json:"sqlDriver"`

	// AWSRegion is the AWS region used by Glue and REST catalogs backed by S3.
	AWSRegion string `yaml:"awsRegion" json:"awsRegion"`

	// GlueCatalogID is the AWS account ID for cross-account Glue access.
	GlueCatalogID string `yaml:"glueCatalogID" json:"glueCatalogID"`

	// DatabasePrefix is prepended to every database name ("dev2_"), so one
	// declaration can be instantiated side by side with production.
	DatabasePrefix string `yaml:"databasePrefix" json:"databasePrefix"`
}

// ---------------------------------------------------------------------------
// Live objects
// ---------------------------------------------------------------------------

// Catalog is a connected Iceberg catalog: the only way to get a Table.
type Catalog interface {
	Config() CatalogConfig
	// Open returns the live table at id. It fails if the table does not exist.
	Open(ctx context.Context, id TableIdent) (Table, error)

	// Ensure returns the live table placed by cfg, creating it from def when
	// missing. An existing table is returned as it is; compare it with
	// Drift to see how it differs from def.
	Ensure(ctx context.Context, cfg TableConfig, def TableDefinition) (Table, error)

	// EnsureDatabase creates db's namespace if missing, then Ensures each of
	// its tables, returning them by table name.
	EnsureDatabase(ctx context.Context, db DatabaseDefinition) (map[string]Table, error)

	// Tables lists the tables that exist in database.
	Tables(ctx context.Context, database string) ([]TableIdent, error)

	Close() error

	Database(name string) (Database, error)
}

// OpenCatalog connects to the catalog cfg describes.
func OpenCatalog(ctx context.Context, cfg CatalogConfig) (Catalog, error) {
	return nil, errStub
}

type Database interface {
	Config() DatabaseConfig
	Ident() string

	// Tables lists the tables that exist in the database.
	Tables(ctx context.Context) ([]TableIdent, error)

	Table(name string) (Table, error)

	Close() error
}

// Table is one live Iceberg table instance. Everything it reports is read
// from the catalog, not from a definition. It takes Arrow data and knows
// nothing of files, parsers or log sources.
type Table interface {
	Config() TableConfig

	Ident() TableIdent

	// Schema is the table's current Iceberg schema; ArrowSchema is the
	// schema data written to it must have.
	Schema() *iceberg.Schema
	ArrowSchema() (*arrow.Schema, error)

	// Snapshot is the current snapshot, nil for an empty table.
	Snapshot() *table.Snapshot

	// Append adds data in one commit.
	Append(ctx context.Context, data arrow.Table) (Commit, error)

	// Overwrite deletes the rows matching filter and adds data, in one
	// commit: the replace-by-span write.
	Overwrite(ctx context.Context, filter iceberg.BooleanExpression, data arrow.Table) (Commit, error)

	// Delete removes the rows matching filter.
	Delete(ctx context.Context, filter iceberg.BooleanExpression) (Commit, error)

	// Scan reads the rows matching filter (iceberg.AlwaysTrue{} for all),
	// projected to columns (none: all columns).
	Scan(ctx context.Context, filter iceberg.BooleanExpression, columns ...string) (arrow.Table, error)

	// Refresh reloads the table's metadata from the catalog.
	Refresh(ctx context.Context) error
}

// Commit reports one committed write.
type Commit struct {
	SnapshotID  int64
	AddedRows   int64
	DeletedRows int64
	AddedFiles  []string
}

// TODO:
/**
This could hold the mapping between file types to their respective parse functions.

Also keeping Builder funcs to map from parsed data to the arrow table format.
*/
type FileConfig struct {
	ParseFuncs   map[string]func([]byte) (interface{}, error)
	BuilderFuncs map[string]func(interface{}) (arrow.Table, error)
}

// ---------------------------------------------------------------------------
// Lifecycle: raw file -> structs -> Arrow / RINEX
//
//	raw file ──Parser──▶ []R ──WriteArrow(def)──▶ arrow.Table ──▶ Table.Append/Overwrite
//	                        └──WriteRINEX────────▶ RINEX file
//
// Parsers know file formats only. Writers know one output format only. The
// structs between them are the sole contract; nothing knows both the file
// and the table.
// ---------------------------------------------------------------------------

// Parser reads raw files of one file type, each in one pass, into a
// ParseResults holding everything the file contains. It imports nothing of
// Arrow, Iceberg, RINEX or tables.
type Parser struct {
	FileType string // "NOV770"
	Pattern  string // filename glob, "*NOV770.raw"
	Parse    func(path string) (ParseResults, error)
}

// ParseResults is everything parsed from one file, partitioned by struct
// type and then by log source: the file type and the decoder's native log
// name ({NOV770, RANGECMP5B_1}, {NOV000, INSPVAA}). Each inner value is a
// []R for the outer key's R. Use Add and Get, never Data directly: they
// keep the two in step.
type ParseResults struct {
	Path     string
	FileType string // "NOV770"
	Data     map[reflect.Type]map[edid.LogSource]any
}

// Add appends rows to res under R's type and logSource.
func Add[R any](res *ParseResults, logSource edid.LogSource, rows ...R) {
	t := reflect.TypeFor[R]()
	if res.Data == nil {
		res.Data = map[reflect.Type]map[edid.LogSource]any{}
	}
	logs := res.Data[t]
	if logs == nil {
		logs = map[edid.LogSource]any{}
		res.Data[t] = logs
	}
	prev, _ := logs[logSource].([]R)
	logs[logSource] = append(prev, rows...)
}

// Get is every log of struct type R in res, by log source; nil if res holds
// no R.
func Get[R any](res ParseResults) map[edid.LogSource][]R {
	logs := res.Data[reflect.TypeFor[R]()]
	if logs == nil {
		return nil
	}
	out := make(map[edid.LogSource][]R, len(logs))
	for src, rows := range logs {
		out[src], _ = rows.([]R)
	}
	return out
}

// Encoder appends rows to b, whose fields are sc's columns (sc derived from
// a TableDefinition). It fills every column it knows; WriteArrow nulls the
// rest if they are optional.
type Encoder[R any] func(sc *arrow.Schema, rows []R, b *array.RecordBuilder) error

// ByTag is the default Encoder: each struct field tagged `col:"name"` is
// appended to the column of that name. Tags only name columns; types come
// from the schema, and a field whose Go type can't be appended to its
// column's Arrow type is an error.
func ByTag[R any]() Encoder[R] {
	return func(sc *arrow.Schema, rows []R, b *array.RecordBuilder) error { return errStub }
}

// WriteArrow encodes rows into an arrow.Table with def's Arrow schema.
// gnss_observations passes its own Encoder (one row per satellite and
// signal); flat tables pass ByTag.
func WriteArrow[R any](def TableDefinition, rows []R, enc Encoder[R]) (arrow.Table, error) {
	return nil, errStub
}

// RINEXHeader is what a RINEX observation file's header needs beyond the
// epochs themselves.
type RINEXHeader struct {
	Marker, Receiver, Antenna string
	Version                   float64 // 3.04
}

// WriteRINEX writes epochs as one RINEX observation file.
func WriteRINEX(w io.Writer, h RINEXHeader, epochs []observation.Epoch) error {
	return errStub
}

// ---------------------------------------------------------------------------
// Parsers
// ---------------------------------------------------------------------------

// NOV770 parses NovAtel binary RANGECMPB/RANGECMP5B logs: observation
// epochs, by log name (log type and antenna: "RANGECMPB", "RANGECMP5B_1").
// var NOV770 = Parser{
// 	FileType: "NOV770",
// 	Pattern:  "*NOV770.raw",
// 	Parse: func(path string) (ParseResults, error) {
// 		res := ParseResults{Path: path, FileType: "NOV770"}
// 		bySource, err := nov770.Epochs(path)
// 		if err != nil {
// 			return res, err
// 		}
// 		for name, epochs := range bySource {
// 			Add(&res, edid.LogSource{FileType: "NOV770", Name: name}, epochs...)
// 		}
// 		return res, nil
// 	},
// }

// globFiles is the regular files in dir matching pattern, skipping macOS
// "._" files, sorted.
func globFiles(dir, pattern string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && !strings.HasPrefix(filepath.Base(p), "._") {
			out = append(out, p)
		}
	}
	return out, nil
}

const (
	stationDir  = "/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/cascadia-gorda/GCC1"
	icebergRoot = "/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/iceberg"
)

// scope is the station; main sets Campaign from -campaign.
var scope = edid.Scope{Network: "cascadia-gorda", Station: "GCC1"}

// parseFiles parses each of paths with parse and merges the results into one
// ParseResults, in path order.
func parseFiles(parse func(string) (parsed.ParseResults, error), paths []string) (parsed.ParseResults, error) {
	var all parsed.ParseResults
	var wg sync.WaitGroup
	wg.Add(1)
	ch := make(chan parsed.ParseResults, len(paths))
	go func() {
		defer wg.Done()
		for _, path := range paths {
			res, err := parse(path)
			if err != nil {
				fmt.Printf("Error parsing %s: %v\n", path, err)
				continue
			}
			ch <- res
		}
		close(ch)
	}()
	for res := range ch {
		parsed.Merge(&all, res)
	}
	wg.Wait()
	return all, nil
}

// fileType is one raw file type: where its files are in a campaign
// directory (dir, under it, holding files matching fileparse.Patterns) and
// its format package Parse.
type fileType struct {
	name  string
	dir   string // relative to the campaign directory; may hold glob wildcards
	parse func(string) (parsed.ParseResults, error)
}

// fileTypes are every file type with a parser. QC PIN files are in the
// campaign qc/<tarball>/ directories; the rest are in raw/.
var fileTypes = []fileType{
	{earthscope.FileTypeAHRS00, "raw", ahrs00.Parse},
	{earthscope.FileTypeCTD, "raw", ctd.ParseCTD},
	{earthscope.FileTypeDFOP00, "raw", dfop00.Parse},
	{earthscope.FileTypeGNSS00, "raw", gnss00.Parse},
	{earthscope.FileTypeNOV000, "raw", nov000.Parse},
	{earthscope.FileTypeNOV770, "raw", nov770.Parse},
	{earthscope.FileTypeQCPIN, "qc/*", qcpin.Parse},
	{earthscope.FileTypeSEABIRD, "raw", ctd.ParseSeabird},
	{earthscope.FileTypeTCVR00, "raw", tcvr00.Parse},
}

// summary prints, for each log source of row type R in res, its stream EDID,
// row count and time span (by at).
func summary[R parsed.Row](table string, at func(R) time.Time) func(parsed.ParseResults) {
	return func(res parsed.ParseResults) { printSummary(res, table, at) }
}

func printSummary[R parsed.Row](res parsed.ParseResults, table string, at func(R) time.Time) {
	for _, src := range parsed.Sources[R](res) {
		rows := parsed.Rows[R](res, src)
		first, last := at(rows[0]), at(rows[0])
		for _, r := range rows {
			first, last = minTime(first, at(r)), maxTime(last, at(r))
		}
		fmt.Printf("  %-26s %-52s %9d rows  %s to %s\n", table, edid.Stream(scope, src), len(rows),
			first.Format(time.DateTime), last.Format(time.DateTime))
	}
}

// summaries cover every row type a Parse returns; each prints nothing for
// results without its type. gnss_observations times are GPST, the rest UTC.
var summaries = []func(parsed.ParseResults){
	summary("gnss_observations", func(r earthscope.GNSSObs) time.Time { return r.Epoch.Time }),
	summary("inspva", func(r earthscope.INSPVA) time.Time { return r.Time }),
	summary("insstdev", func(r earthscope.INSSTDEV) time.Time { return r.Time }),
	summary("travel_times", func(r earthscope.TWTT) time.Time { return r.TTransmit }),
	summary("gnssa_community_standard", func(r earthscope.CommunityStandard) time.Time { return r.TTransmit }),
	summary("attitude_ahrs", func(r earthscope.AttitudeAHRS) time.Time { return r.Time }),
	summary("sound_speed", func(r earthscope.SoundSpeed) time.Time { return r.Time }),
	summary("gnss_antenna_positions", func(r earthscope.GNSSAntennaPositions) time.Time { return r.Time }),
	summary("gnss_satellites_in_view", func(r earthscope.GNSSSatellitesInView) time.Time { return r.Time }),
	summary("gnss_dop", func(r earthscope.GNSSDOP) time.Time { return r.Time }),
	summary("gnss_course_speed", func(r earthscope.GNSSCourseSpeed) time.Time { return r.Time }),
	summary("transceiver_interrogations", func(r earthscope.TransceiverInterrogations) time.Time { return r.Time }),
	summary("transceiver_ranges", func(r earthscope.TransceiverRanges) time.Time { return r.Time }),
	summary("transceiver_settings", func(r earthscope.TransceiverSettings) time.Time { return r.Time }),
}

// writeL0 writes the rows of type R in res, of every log source, to t's
// gnssa_l0 table: t.Build turns them into Arrow, stamping stream_edid as
// edid.Stream(scope, row's log source), and Write replaces those streams'
// rows over the rows' time span in one commit, so rerunning leaves one copy.
// res may merge several files, so the snapshot records no source file. No
// rows writes nothing.
func writeL0[R parsed.Row](ctx context.Context, cat *sfgiceberg.Iceberg, t schema.Table[R], res parsed.ParseResults) error {
	rows := parsed.Rows[R](res, edid.AllLogSources)
	if len(rows) == 0 {
		return nil
	}
	ref := earthscope.GNSSA_L0.Ref(t.Def())
	tbl, err := t.Build(rows, scope)
	if err != nil {
		return fmt.Errorf("%s: build: %w", ref, err)
	}
	defer tbl.Release()
	start := time.Now()
	outs, err := cat.Write(ctx, storage.Batch{Ref: ref, Table: tbl})
	if err != nil {
		return fmt.Errorf("%s: write: %w", ref, err)
	}
	for _, o := range outs {
		fmt.Printf("  wrote %-40s %10d rows in %s\n", o.Path, o.Rows, time.Since(start).Round(time.Millisecond))
	}
	return nil
}

// writer is writeL0 for table t.
func writer[R parsed.Row](t schema.Table[R]) func(context.Context, *sfgiceberg.Iceberg, parsed.ParseResults) error {
	return func(ctx context.Context, cat *sfgiceberg.Iceberg, res parsed.ParseResults) error {
		return writeL0(ctx, cat, t, res)
	}
}

// writers write every row type a Parse returns to its gnssa_l0 table; each
// writes nothing for results without its type.
var writers = []func(context.Context, *sfgiceberg.Iceberg, parsed.ParseResults) error{
	writer(earthscope.GNSSObsTable),
	writer(earthscope.INSPVATable),
	writer(earthscope.INSSTDEVTable),
	writer(earthscope.TWTTTable),
	writer(earthscope.CommunityStandardTable),
	writer(earthscope.AttitudeAHRSTable),
	writer(earthscope.SoundSpeedTable),
	writer(earthscope.GNSSAntennaPositionsTable),
	writer(earthscope.GNSSSatellitesInViewTable),
	writer(earthscope.GNSSDOPTable),
	writer(earthscope.GNSSCourseSpeedTable),
	writer(earthscope.TransceiverInterrogationsTable),
	writer(earthscope.TransceiverRangesTable),
	writer(earthscope.TransceiverSettingsTable),
}

// firstN is the first n of paths, or all of them when n <= 0.
func firstN(paths []string, n int) []string {
	if n > 0 && n < len(paths) {
		return paths[:n]
	}
	return paths
}

/*
lets do a simple parsing of one file type and write it to an iceberg table. For now well
just write NOV770 files to the iceberg gnss observation table.
*/
func main() {
	n := flag.Int("n", 3, "files of each type to parse (0 for all)")
	flag.StringVar(&scope.Campaign, "campaign", "2022_A_1065", "campaign directory under "+stationDir)
	flag.Parse()
	campaignDir := filepath.Join(stationDir, scope.Campaign)

	/*

		TODO: Connect to an iceberg catalog at the icebergRoot

	*/
	// Connect to the local catalog at icebergRoot holding the earthscope
	// catalog (every database and table of earthscope.SFG). Create makes any
	// missing databases and tables and evolves older ones, so this also works
	// on an empty root and is safe to rerun.
	ctx := context.Background()
	icebergCatalog, err := sfgiceberg.NewLocal(ctx, icebergRoot, earthscope.SFG, sfgiceberg.Create())
	if err != nil {
		log.Fatal(err)
	}
	defer icebergCatalog.Close()
	fmt.Printf("catalog at %s: %d tables\n", icebergRoot, len(icebergCatalog.Tables()))
	for _, ref := range icebergCatalog.Tables() {
		fmt.Printf("  %s.%s\n", icebergCatalog.Namespace(ref.Database), ref.Def.Name)
	}
	fmt.Println()

	// Step 1: parse the files of every file type, each type merged into one
	// ParseResults, and look at what came out. No writes.
	for _, ft := range fileTypes {
		paths, err := globFiles(filepath.Join(campaignDir, ft.dir), fileparse.Patterns[ft.name])
		if err != nil {
			log.Fatal(err)
		}
		found := len(paths)
		paths = firstN(paths, *n)
		start := time.Now()
		res, err := parseFiles(ft.parse, paths)
		if err != nil {
			log.Printf("%s: %v", ft.name, err)
			continue
		}
		fmt.Printf("%s: %d of %d files parsed in %s\n", ft.name, len(paths), found, time.Since(start).Round(time.Millisecond))
		for _, sum := range summaries {
			sum(res)
		}

		// Step 2: write the results to their gnssa_l0 tables.
		for _, write := range writers {
			if err := write(ctx, icebergCatalog, res); err != nil {
				log.Printf("%s: %v", ft.name, err)
			}
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
