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
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ahrs00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ctd"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/dfop00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/gnss00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov000"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov770"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/qcpin"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/registry"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/tcvr00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
	sfgiceberg "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/rinex"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/table"
	gnssrinex "gitlab.com/earthscope/gnsstools/codecs/rinex"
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
	Data     map[reflect.Type]map[fileid.LogSource]any
}

// Add appends rows to res under R's type and logSource.
func Add[R any](res *ParseResults, logSource fileid.LogSource, rows ...R) {
	t := reflect.TypeFor[R]()
	if res.Data == nil {
		res.Data = map[reflect.Type]map[fileid.LogSource]any{}
	}
	logs := res.Data[t]
	if logs == nil {
		logs = map[fileid.LogSource]any{}
		res.Data[t] = logs
	}
	prev, _ := logs[logSource].([]R)
	logs[logSource] = append(prev, rows...)
}

// Get is every log of struct type R in res, by log source; nil if res holds
// no R.
func Get[R any](res ParseResults) map[fileid.LogSource][]R {
	logs := res.Data[reflect.TypeFor[R]()]
	if logs == nil {
		return nil
	}
	out := make(map[fileid.LogSource][]R, len(logs))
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
// 			Add(&res, fileid.LogSource{FileType: "NOV770", Name: name}, epochs...)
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
	exportRoot  = "/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/export"
)

// scope is the station; main sets Campaign from -campaign.
var scope = fileid.Scope{Network: "cascadia-gorda", Station: "GCC1"}

// parseFiles parses each of paths with parse and merges the results into one
// ParseResults, in path order.
func parseFiles(parse func(string) (fileparse.ParseResults, error), paths []string) (fileparse.ParseResults, error) {
	var all fileparse.ParseResults
	var wg sync.WaitGroup
	sem := make(chan struct{}, 20) // limit concurrent parsers
	results := make([]fileparse.ParseResults, len(paths))
	wg.Add(len(paths))

	for i, path := range paths {
		go func(i int, path string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := parse(path)
			if err != nil {
				fmt.Printf("Error parsing %s: %v\n", path, err)
				return
			}
			results[i] = res
		}(i, path)
	}
	wg.Wait()
	for _, res := range results {
		fileparse.Merge(&all, res)
	}
	return all, nil
}

// fileType is one raw file type: where its files are in a campaign
// directory (dir, under it, holding files matching registry.Patterns) and
// its format package Parse.
type fileType struct {
	name  fileid.InputFileType
	dir   string // relative to the campaign directory; may hold glob wildcards
	parse func(string) (fileparse.ParseResults, error)
}

// fileTypes are every file type with a parser. QC PIN files are in the
// campaign qc/<tarball>/ directories; the rest are in raw/.
var fileTypes = []fileType{
	{fileid.FileTypeAHRS00, "raw", ahrs00.Parse},
	{fileid.FileTypeCTD, "raw", ctd.ParseCTD},
	{fileid.FileTypeDFOP00, "raw", dfop00.Parse},
	{fileid.FileTypeGNSS00, "raw", gnss00.Parse},
	{fileid.FileTypeNOV000, "raw", nov000.Parse},
	{fileid.FileTypeNOV770, "raw", nov770.Parse},
	{fileid.FileTypeQCPIN, "qc/*", qcpin.Parse},
	{fileid.FileTypeSEABIRD, "raw", ctd.ParseSeabird},
	{fileid.FileTypeTCVR00, "raw", tcvr00.Parse},
}

// summary prints, for each log source of row type R in res, its stream EDID,
// row count and time span (by at).
func summary[R fileparse.Row](table string, at func(R) time.Time) func(fileparse.ParseResults) {
	return func(res fileparse.ParseResults) { printSummary(res, table, at) }
}

func printSummary[R fileparse.Row](res fileparse.ParseResults, table string, at func(R) time.Time) {
	for _, src := range fileparse.Sources[R](res) {
		rows := fileparse.Rows[R](res, src)
		first, last := at(rows[0]), at(rows[0])
		for _, r := range rows {
			first, last = minTime(first, at(r)), maxTime(last, at(r))
		}
		fmt.Printf("  %-26s %-52s %9d rows  %s to %s\n", table, fileid.NewStream(scope, src).String(), len(rows),
			first.Format(time.DateTime), last.Format(time.DateTime))
	}
}

// summaries cover every row type a Parse returns; each prints nothing for
// results without its type. gnss_observations times are GPST, the rest UTC.
var summaries = []func(fileparse.ParseResults){
	summary("gnss_observations", func(r schema.GNSSObs) time.Time { return r.Epoch.Time }),
	summary("inspva", func(r schema.INSPVA) time.Time { return r.Time }),
	summary("insstdev", func(r schema.INSSTDEV) time.Time { return r.Time }),
	summary("travel_times", func(r schema.TWTT) time.Time { return r.TTransmit }),
	summary("gnssa_community_standard", func(r schema.CommunityStandard) time.Time { return r.TTransmit }),
	summary("attitude_ahrs", func(r schema.AttitudeAHRS) time.Time { return r.Time }),
	summary("sound_speed", func(r schema.SoundSpeed) time.Time { return r.Time }),
	summary("gnss_antenna_positions", func(r schema.GNSSAntennaPositions) time.Time { return r.Time }),
	summary("gnss_satellites_in_view", func(r schema.GNSSSatellitesInView) time.Time { return r.Time }),
	summary("gnss_dop", func(r schema.GNSSDOP) time.Time { return r.Time }),
	summary("gnss_course_speed", func(r schema.GNSSCourseSpeed) time.Time { return r.Time }),
	summary("transceiver_interrogations", func(r schema.TransceiverInterrogations) time.Time { return r.Time }),
	summary("transceiver_ranges", func(r schema.TransceiverRanges) time.Time { return r.Time }),
	summary("transceiver_settings", func(r schema.TransceiverSettings) time.Time { return r.Time }),
}

// scanAll reads the rows of database.table q selects into one table; nil
// when there are none. The caller releases it.
func scanAll(ctx context.Context, cat *sfgiceberg.Iceberg, database, table string, q storage.Selection) (arrow.Table, error) {
	sc, batches, err := cat.Scan(ctx, database, table, q)
	if err != nil {
		return nil, err
	}
	var recs []arrow.RecordBatch
	defer func() {
		for _, r := range recs {
			r.Release()
		}
	}()
	var rows int64
	for rec, err := range batches {
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
		rows += rec.NumRows()
	}
	if rows == 0 {
		return nil, nil
	}
	return array.NewTableFromRecords(sc, recs), nil
}

// exportRINEX reads stream src of gnss_observations back from cat and writes
// it as daily RINEX observation files under dir, named by RINEX 3
// convention.
func exportRINEX(ctx context.Context, cat *sfgiceberg.Iceberg, src fileid.LogSource, dir string) error {
	q := storage.Selection{Scope: scope, LogSources: []fileid.LogSource{src}}
	tbl, err := scanAll(ctx, cat, earthscope.GNSSA_L0.Name, schema.GNSSObsTable.Def().Name, q)
	if err != nil || tbl == nil {
		return err
	}
	defer tbl.Release()
	stream, epochs, err := rinex.ToEpochs(tbl)
	if err != nil {
		return err
	}
	settings := gnssrinex.NewSettings()
	settings.MarkerName = scope.Station
	settings.Comments = append(settings.Comments, "stream "+stream)
	for _, day := range rinex.ByDay(epochs) {
		path := filepath.Join(dir, string(src.FileType)+"_"+string(src.LogType), rinex.FileName(settings, day))
		if err := rinex.WriteRinex(path, settings, day); err != nil {
			return err
		}
		fmt.Printf("  rinex %-60s %8d epochs\n", path, len(day))
	}
	return nil
}

// exportTable reads the campaign's rows of gnssa_l0.table back from cat and
// writes them as one Parquet file under dir; nothing when it has none.
func exportTable(ctx context.Context, cat *sfgiceberg.Iceberg, table, dir string) error {
	tbl, err := scanAll(ctx, cat, earthscope.GNSSA_L0.Name, table, storage.Selection{Scope: scope})
	if err != nil || tbl == nil {
		return err
	}
	defer tbl.Release()
	path := filepath.Join(dir, table+"."+files.Parquet.Ext())
	if err := files.WriteFile(path, files.Parquet, []arrow.Table{tbl}); err != nil {
		return err
	}
	fmt.Printf("  file  %-60s %8d rows\n", path, tbl.NumRows())
	return nil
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
	tables := icebergCatalog.Tables()
	fmt.Printf("catalog at %s\n", icebergRoot)
	for _, db := range slices.Sorted(maps.Keys(tables)) {
		fmt.Printf("  %s: %s\n", db, strings.Join(slices.Sorted(maps.Keys(tables[db])), ", "))
	}
	fmt.Println()

	// Step 1: parse the files of every file type, each type merged into one
	// ParseResults, and look at what came out.
	// Step 2: write the results to their gnssa_l0 tables.
	var obsSources []fileid.LogSource // gnss_observations streams written
	for _, ft := range fileTypes {
		paths, err := globFiles(filepath.Join(campaignDir, ft.dir), registry.Patterns[ft.name])
		if err != nil {
			log.Fatal(err)
		}
		found := len(paths)
		paths = firstN(paths, *n)
		start := time.Now()
		// Parse and write each file on its own: Write replaces each stream
		// over its rows' time span, so writing several files merged would
		// also delete rows between them, e.g. those of a file that failed
		// to parse. res merges the files only for the summary.
		var res fileparse.ParseResults
		counts := map[string]int64{}
		parsed := 0
		for _, path := range paths {
			r, err := ft.parse(path)
			if err != nil {
				log.Printf("%s: %v", filepath.Base(path), err)
				continue
			}
			parsed++
			n, err := writeParsed(ctx, icebergCatalog, path, r)
			if err != nil {
				log.Printf("%s: %v", filepath.Base(path), err)
			}
			for table, k := range n {
				counts[table] += k
			}
			fileparse.Merge(&res, r)
		}
		fmt.Printf("%s: %d of %d files parsed and written in %s\n", ft.name, parsed, found, time.Since(start).Round(time.Millisecond))
		for _, sum := range summaries {
			sum(res)
		}
		for _, table := range slices.Sorted(maps.Keys(counts)) {
			fmt.Printf("  wrote %-40s %10d rows\n", earthscope.GNSSA_L0.Name+"."+table, counts[table])
		}
		obsSources = append(obsSources, fileparse.Sources[schema.GNSSObs](res)...)
	}

	// Step 3: read the campaign back from Iceberg and export it: each
	// gnss_observations stream written as daily RINEX, every other gnssa_l0
	// table as one Parquet file.
	exportDir := filepath.Join(exportRoot, scope.Network, scope.Station, scope.Campaign)
	fmt.Printf("\nexport to %s\n", exportDir)
	for _, src := range obsSources {
		if err := exportRINEX(ctx, icebergCatalog, src, filepath.Join(exportDir, "rinex")); err != nil {
			log.Printf("rinex %s: %v", src, err)
		}
	}
	for _, ref := range earthscope.GNSSA_L0.Refs() {
		if ref.Def.Name == schema.GNSSObsTable.Def().Name {
			continue // exported as RINEX
		}
		if err := exportTable(ctx, icebergCatalog, ref.Def.Name, filepath.Join(exportDir, "tables")); err != nil {
			log.Printf("%s: %v", ref.Def.Name, err)
		}
	}
}

// writeParsed builds every gnssa_l0 table res's file type feeds
// (registry.Tables) from res, the parse of the raw file at path, and writes
// each to ice through its storage Writer, recording the file's provenance.
// It returns the rows written by table name. A table that fails does not
// stop the rest; the errors are joined.
func writeParsed(ctx context.Context, ice *sfgiceberg.Iceberg, path string, res fileparse.ParseResults) (map[string]int64, error) {
	counts := map[string]int64{}
	src, err := storage.HashFile(path)
	if err != nil {
		return counts, fmt.Errorf("source file: %w", err)
	}
	w := sfgiceberg.NewAdapter(ice, earthscope.SFG) // not closed: ice is the caller's
	var errs []error
	for _, ref := range registry.Tables(res.FileType) {
		if ref.Database != earthscope.GNSSA_L0.Name {
			continue
		}
		tbl, err := registry.Build(res, ref, fileid.AllLogSources, scope)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rows := tbl.NumRows()
		err = w.Write(ctx, storage.Batch{Ref: ref, Table: tbl, Source: &src})
		tbl.Release()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ref, err))
			continue
		}
		counts[ref.Def.Name] += rows
	}
	return counts, errors.Join(errs...)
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
