# Go architecture: layers and abstractions

Status: **implemented 2026-11-23**, reworking the 2026-11-19 layering. The
design record is `.blueprint/go-layers.md`; this document describes the code.

The Go code turns raw Sonardyne/NovAtel campaign files into Level 0 tables and
moves tables between storage backends (Iceberg, CSV/Parquet, RINEX). Its shape:

- Callers see a few plain types (`Reader`, `Writer`, `Batch`, `Selection`) and
  call methods on them; the complexity is inside the methods.
- Every EarthScope-specific decision lives in one package, `earthscope`, which
  reads top to bottom as declarations.
- A column is declared once: a table's Go struct is its definition.

## Layers

Bottom to top. A package imports only packages listed before it in this
table, so dependencies point upward. The "In-repo imports" column is
documentation of the real imports (`go list`), not enforced by itself. What is
enforced:

- `dev/verify`'s `TestLayerImports` checks rules 1 to 4 below, each as its own
  failure naming the package and the import.
- Rule 5 (every table declared once) is checked by
  `earthscope.CheckDefinitions`, run by `TestDefinitions`.

| Package | Holds | In-repo imports | Does I/O |
|---|---|---|---|
| `edid` | Identity types: `Scope`, stream EDID, `LogSource`, `AllLogSources` | none | no |
| `schema` | Generic definition types (`TableDef`, `DatabaseDef`, `CatalogDef`, `TableRef`) and the one Arrow builder | edid | no |
| `earthscope` | The singletons: table structs and definitions, databases, the `SFG` catalog, refs, log sources, file-type names | schema, edid | no |
| `fileparse` and its format packages | Decoding one file into rows of one table; the registry | earthscope, schema, edid | reads files |
| `storage` | The `Reader`/`Writer` contract: `Batch`, `Selection`, `Window`, provenance (`SourceFile`) | schema, edid | no |
| `storage/raw` | Reader over raw files, through `fileparse` | storage, fileparse, earthscope, schema, edid | reads files |
| `storage/files` | CSV/Parquet/Arrow Reader and Writer | storage, earthscope, schema | files |
| `storage/rinex` | RINEX Writer | storage, earthscope, schema, edid | writes files |
| `storage/iceberg` (+ `internal/catalog`) | Iceberg Reader and Writer: connecting, build/evolve/load, replace-by-span, scan, warehouse guard | storage, schema, edid (`internal/catalog`: storage, schema) | Glue, S3, local SQLite |
| `rinexqc` | RINEX QC analysis and report | none (gnsstools `rinex`) | reads files |
| `convert` | `Run`, `Result`, `ExitCode`, `ErrUsage` | storage, schema, edid | no |
| `cmd/sfg` | Flag parsing (`Spec`), choosing backends, calling `convert.Run` | everything | user |

Rules:

1. Only `storage/iceberg` reaches Iceberg catalogs. Nothing else imports
   iceberg-go's `catalog` or `table` packages, except `schema`, which uses
   `table` for sort orders and the Arrow schema (never `catalog`).
2. `schema` imports only `edid` and knows no EarthScope names. `earthscope`
   imports none of `storage`, `fileparse`, `convert` or Iceberg's catalog
   machinery, and holds no logic beyond declarations.
3. Format packages (under `pkg/fileparse/`) don't import Arrow or `storage`;
   they return `[]R`. The registry builds the Arrow tables.
4. `convert` imports only the `storage` interfaces: no concrete backend,
   `fileparse` or `earthscope`.
5. Every table is declared in `earthscope`, exactly once.

```mermaid
graph BT
  schema --> edid
  earthscope --> schema
  earthscope --> edid
  fileparse --> earthscope
  fileparse --> schema
  storage --> schema
  storage --> edid
  raw[storage/raw] --> storage
  raw --> fileparse
  raw --> earthscope
  files[storage/files] --> storage
  files --> earthscope
  rinex[storage/rinex] --> storage
  rinex --> earthscope
  iceberg[storage/iceberg] --> storage
  iceberg --> schema
  convert --> storage
  convert --> schema
  cmd[cmd/sfg] --> convert
  cmd --> raw & files & rinex & iceberg & rinexqc
```

## The pipeline

```
raw file ─Parse─► []Row ─Build─► arrow.Table ─┐        ┌─► Iceberg (local, Glue)
                                              ├─ Batch ┼─► CSV / Parquet / Arrow
Iceberg / CSV / Parquet ── scan ──────────────┘        └─► RINEX
          └────────── Reader ───────────────┘            └── Writer ──┘
```

A `Reader` yields many `Batch`es per table (one per raw file, or one per
stream-hour from Iceberg); `convert.Run` hands each to a `Writer`.

## `edid`: identity

`Scope` (network/station/campaign), `LogSource`, and stream and derived EDID
construction. A log source is a (file type, name) pair: RANGEA in NOV000 and
RANGEA in QCPIN are different log sources with different stream EDIDs.

```go
type LogSource struct {
    FileType string // e.g. "TCVR00"
    Name     string // e.g. "RANGE_RESULT"; "RANGECMPB_1" for a second antenna
}
var AllLogSources = LogSource{} // zero value: every source that feeds the table
```

## `schema`: definitions and the builder

Pure data and one builder; no I/O, no EarthScope names.

- `TableDef`: name, doc, schema, checks, partitioning, sort order, time
  column, `Sources` (the log sources that feed it). Methods: `IcebergSchema`,
  `ArrowSchema`, `PartitionSpec`, `SortOrder`, `Properties`, `Validate`.
  It says nothing of where the table lives.
- `DatabaseDef{Name, Doc, Tables}` with `Ref(def)`, and `TableRef{Database
  string, Def}` (`String()` is `"gnssa_l0.inspva"`): one placement of a table
  in a database. The same `TableDef` can be in several databases.
- `CatalogDef{Name, Doc, Databases}`: `Refs()`, `Database(name)`,
  `Find("gnssa_l0.twtt")` (a bare name works when unambiguous, for CLI flags)
  and `Only(refs...)`, which narrows the catalog to a subset.
- `Table[R]`: a definition plus its row type; `Def()` and
  `Build(rows []R, scope) (arrow.Table, error)`.

### Declaring a table

The struct is the table. Field order is column order, the Go type gives the
Iceberg type, a non-pointer field is required and a pointer is nullable.
`stream_edid` is always the first column, stamped from the embedded
`schema.Row`'s `LogSource`.

```go
type INSPVA struct {
    schema.Row
    Time time.Time `col:"time" doc:"Epoch, UTC"`
    Lat  float64   `col:"lat" doc:"Geodetic latitude [deg]" check:"-90..90"`
    Hdg  *float64  `col:"azimuth" doc:"Heading [deg]" check:">=0,<360"`
}

var INSPVATable = schema.Define[INSPVA]("inspva", "INS position, velocity, attitude.",
    schema.Time("time"), schema.Sources(NOV000INSPVAA))
```

| Go type | Iceberg type |
|---|---|
| `string` | string |
| `bool` | boolean |
| `int32` | int |
| `float32` | float |
| `float64` | double |
| `time.Time` | timestamptz, microseconds (rows hold UTC) |

Tags: `col` (the column name) is required on every field except `schema.Row`;
`doc` is optional; `check` is optional and is `in=A|B|C` for a string column,
or a comma-separated list of bounds (`lo..hi`, `>=v`, `<=v`, `>v`, `<v`) for a
numeric one. Options: `schema.Time` (the time column, a required `time.Time`),
`Sources`, `PartitionBy`, `SortBy` and `StreamDoc` (the stream_edid doc, for
tables whose frozen schema words it differently).

`Define` reads the struct once and panics on an invalid declaration (naming the
table and field), so a bad declaration fails every test and every run at init.
A table whose schema another library owns uses `schema.DefineExternal` with its
own builder; `gnss_observations` is the one.

Then list the definition in a database in `earthscope/databases.go` and declare
its ref in `refs.go` (`L0INSPVA = GNSSA_L0.Ref(INSPVATable.Def())`). Code
refers to tables by these ref vars, never by an inline `Ref` or a hand-built
`TableRef`. `earthscope.CheckDefinitions` checks the refs against the
databases.

## `earthscope`: the singletons

Files: `doc.go`, `tables_l0.go` and `tables_products.go` (structs and definitions),
`observations.go`, `databases.go` (`GNSSA_L0`, `GNSSA_L1`, `GNSSA_L2`, `SFG`),
`refs.go` (the `L0...`, `L2...` refs and `Refs`), `logsources.go`,
`filetypes.go` and `names.go` (file-type, log and product names such as
`FileTypeNOV000`, `LogINTGRPLY`, `ProductPRIDE`), `checks.go`.

Deployment settings (warehouses, region, Glue IDs, the `dev_` prefix) are not
here: they are flags.

**`gnss_observations` still uses a temporary catalog.** gnsstools exports no
definition of its observations table, only `EnsureObservationsTable`, so
`observations.go` creates the table once per process in a throwaway SQLite
catalog and copies the definition out (`gnsstoolsObservations`). Follow-up:
gnsstools v0.140 exports the definition; replace this function with a plain
call to it and drop the temporary catalog.

## `fileparse`: decoding

Turns **one file into rows**. A format package exports one `Parse` (CTD's
package has `ParseCTD` and `ParseSeabird`, one per format) that reads the file
once and returns every row it holds, of every row type, in a
`parsed.ParseResults` keyed by row type and log source; it never sees a scope,
an EDID or Arrow.

```go
func Parse(path string) (parsed.ParseResults, error)

func Add[R parsed.Row](res *parsed.ParseResults, rows ...R)              // each row under its own LogSource
func Get[R parsed.Row](res parsed.ParseResults) map[edid.LogSource][]R
func Rows[R parsed.Row](res parsed.ParseResults, src edid.LogSource) []R // one source, or AllLogSources
```

The registry is a map by file type, then gnssa_l0 table name. `Rows` pairs
a format's `Parse` with one table, taking that table's row type from the
results:

```go
var Registry = map[string]map[string]ParseFunc{
    earthscope.FileTypeNOV000: {
        "gnss_observations": Rows(earthscope.GNSSObsTable, nov000.Parse),
        "inspva":            Rows(earthscope.INSPVATable, nov000.Parse),
        "insstdev":          Rows(earthscope.INSSTDEVTable, nov000.Parse),
    },
    // ...
}
func Lookup(fileType, table string) (Parser, bool) // one entry, resolved to its gnssa_l0 ref
func ForFileType(fileType string) []Parser         // every table of a file type, in gnssa_l0 order
func For(path string) ([]Parser, error)            // by file name; ErrUnknownFileType if none
func FileTypes() []string
func (p Parser) Parse(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error)
```

Rules:

1. `src` selects one log source, or `edid.AllLogSources` for every one in the
   file that feeds the table. Rows carry their `LogSource`; `Build` stamps
   `stream_edid` from scope plus it.
2. A log source not in the table's `Sources` for this file type is an error
   before the file is opened (wrapping `ErrUnknownLogSource`). `Parse` also
   fails if the rows built carry a stream no declared source accounts for.
3. `Parse` reads a file once for all its tables, but `Parser.Parse` (one
   table) calls it per table, so a file feeding several tables through the
   registry is still read once per table. A caller that wants one read calls
   the format's `Parse` and builds each table from the results. Each format's
   low-level decoder is a private helper under its `Parse`.
4. A parser that gets a source time on the GPS scale converts it to UTC before
   filling the row; `Build` does no time-scale conversion.
5. `CheckRegistry` checks that each key names the table its `Rows` builds, and
   that every (file type, table) implied by any table's `Sources` has an
   entry, and vice versa. The diagram in `pkg/README.md` is
   generated from those `Sources` (`go run ./dev/gen_readme`).

Layout: `fileparse/` holds the registry and file-type detection (`Patterns`,
`For`); one subpackage per format (`tcvr00`, `dfop00`, `nov770`, `nov000`,
`qcpin`, `gnss00`, `ahrs00`, `ctd` for CTD and SEABIRD) and shared
decoders (`novatel`, `internal/gpsa`, `internal/sv3`, `internal/rowutil`).
Format notes are in `pkg/fileparse/log_sources.md` and `novatel770.md`.

## `storage`: the Reader/Writer contract and its backends

```go
type Selection struct {
    Scope      edid.Scope
    Tables     []schema.TableRef
    LogSources []edid.LogSource // empty = all
    Columns    []string         // empty = all
    Window     *Window          // optional time window; nil = unbounded
}

type Batch struct {
    Ref    schema.TableRef
    Table  arrow.Table
    Source *SourceFile // raw file path + SHA-256; nil when not from a raw file
    Err    error       // set: this piece failed; Table is nil
}

type Reader interface {
    Tables() []schema.TableRef
    Read(ctx context.Context, sel Selection, yield func(Batch) error) error
}
type Writer interface {
    Accepts(schema.TableRef) bool
    Write(ctx context.Context, b Batch) ([]Output, error) // many calls per table
    Close() error
}
```

`ErrSkipped` is the `Err` of a batch for a raw file of no recognised type: it
is skipped, not a failure. A failure confined to one batch is reported for that
batch and does not stop the run. Calling `yield` hands it the batch's `Table`:
the Reader neither uses nor releases it afterwards (`convert.Run` releases it
once the Writer returns). A Writer reports outputs through `Write`'s return
value or an `Outputs() []Output` method that `convert.Run` calls after `Close`,
not both. `Selection.Filter` and `StreamMatcher` turn a selection into the row
filter and stream test the Readers apply.

Provenance lives here: `SourceFile`, `HashFile`, and the snapshot/metadata
keys `PropSourceFile` (`sfg.source-file`), `PropSourceSHA256`
(`sfg.source-sha256`) and `PropSourceFiles` (`sfg.source-files`, a JSON array
for several), written by `SourceProps` and read back by `SourcesOf`.

| Backend | Reader | Writer | Package |
|---|---|---|---|
| Raw files (registry: Parse then Build) | yes | no | `storage/raw` |
| Iceberg: `iceberg.NewLocal`, `iceberg.NewGlue`, `iceberg.New` | yes | yes | `storage/iceberg` |
| CSV / Parquet (the Writer also writes Arrow IPC) | yes | yes | `storage/files` |
| RINEX (`gnss_observations` only) | no | yes | `storage/rinex` |

- **Iceberg Writer:** for each stream in a batch, replaces the rows in the
  batch's time span (idempotent re-ingest) and records `Source` in the
  snapshot; a batch with no `Source` records none. Local and Glue are one
  implementation with different `Config`s.
  Accessors for tests and tools: `Namespace(database)`,
  `SnapshotProperties(ctx, ref)`, `StreamRows(ctx, ref)`.
- **Time sanity before a replace.** The replaced span is each stream's
  [min, max] time in the batch, so one bad time (a packet with no time read as
  1970) would delete every other file's rows of that stream. The window
  computation rejects a time before 1980-01-06T00:00:00Z (GPS time zero) or
  after now+24h with an error naming the stream, column and value. The batch
  fails (the run is partial or fatal); its rows are not dropped silently.
- **Files Writer:** one file per table and output name,
  `<dir>/<database>/<table>/<name>.<ext>`, the name being the source file's
  name without its extension (`part-00000` with no source). Each file is
  written to a temporary file and renamed into place at `Close`; empty batches
  write nothing; outputs come from `Outputs()` after `Close`. The files Reader
  reads the same layout back. A Parquet file keeps its batches' `Source` in its
  key-value metadata and the Reader restores it; CSV cannot, so CSV-read
  batches have `Source = nil`.
- **Raw Reader:** honours `Tables`, `LogSources` with a `Name`, and `Scope`
  (which stamps the rows); a `Window`, `Columns` or a `LogSource` without a
  `Name` is an error from `Read`. Options: `Types`, `MaxFiles`, `Workers`,
  `AsGiven`.
- **RINEX Writer:** `rinex.NewWriter(dir, settings, moduloMillis)` converts
  Arrow to gnsstools epochs with `rinex.ToEpochs`. A RINEX file holds one
  antenna's stream: a batch of a different stream makes `Write` return an
  error wrapping `rinex.ErrMultipleStreams` (pick one with
  `Selection.LogSources`). It holds epochs until `Close`, so de-duplication and
  cycle-slip flagging work across files, then writes daily files.

### Connecting to a catalog

An Iceberg connection is two independent things:

- **Where**: an `iceberg.Config`: a local warehouse directory, AWS Glue, or a
  catalog from `.iceberg-go.yaml` (REST, etc.). Build one with `LocalConfig`,
  `GlueConfig`, `ConfiguredConfig`, or from a `--catalog` flag with
  `iceberg.ParseConfig(name, warehouse)` (`"local"`, `"glue"`, or the name of a
  configured catalog).
- **What**: a `schema.CatalogDef`: `earthscope.SFG` is everything;
  `SFG.Only(refs...)` narrows it to a subset.

The connection sees only the tables in its definition: a Reader cannot yield
anything else and the Writer's `Accepts` rejects anything else. By default the
constructors **load** (open what the catalog holds, create nothing);
`iceberg.Create()` **builds** (create missing databases and tables, evolve
existing ones to their definitions, never drop data). Readers load; Writers
that may meet a new catalog build.

```go
import (
    "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
    "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

// A fixed set of tables: two Level 0 tables in gnssa_l0.
shots := earthscope.SFG.Only(earthscope.L0TWTT, earthscope.L0INSPVA)

// AWS Glue. Credentials come from the AWS default chain; the warehouse is the
// S3 prefix new tables are placed under.
glue, err := iceberg.NewGlue(ctx, "s3://my-bucket/sfg", shots,
    iceberg.Region("us-east-2"),
    // iceberg.CatalogID("123456789012"), // another account's Glue catalog
)
if err != nil { ... }
defer glue.Close()

// Local warehouse: an SQLite catalog in ./warehouse/catalog.db, data beside it.
local, err := iceberg.NewLocal(ctx, "./warehouse", shots, iceberg.Create())
if err != nil { ... }
defer local.Close()

// From a flag, any kind of catalog:
cfg, err := iceberg.ParseConfig("prod-rest", "")
rest, err := iceberg.New(ctx, cfg, shots)
```

Options: `Create`, `Region`, `CatalogID`, `DatabasePrefix`, `Properties`
(added to every snapshot's summary).

**Development databases.** `iceberg.DatabasePrefix("dev_")` (or
`Config.DatabasePrefix`) makes the code's `gnssa_l0` the Iceberg namespace
`dev_gnssa_l0`. Pair it with a separate warehouse such as
`s3://<bucket>/sfg-dev` so testing against real Glue never touches production.
The prefix is part of *where*: definitions and refs never change. On the CLI
it is `--database-prefix dev_` for `sfg iceberg`, and
`--source-database-prefix` / `--sink-database-prefix` for `sfg convert`.

```go
dev, err := iceberg.NewGlue(ctx, "s3://my-bucket/sfg-dev", earthscope.SFG,
    iceberg.Region("us-east-2"), iceberg.DatabasePrefix("dev_"), iceberg.Create())
```

**Warehouse guard.** With `Create()` and a warehouse set, `iceberg.New` first
loads (changing nothing) the tables the catalog already holds and requires each
table's location to lie under the warehouse. A table elsewhere is an error
naming the table, its location and the warehouse, suggesting
`--database-prefix`, before anything is created or evolved. It stops
`--warehouse s3://.../sfg-dev` without `--database-prefix dev_` from evolving
the production `gnssa_l0` tables.

On the command line: `--catalog local|glue|<name>` plus `--warehouse`
(`sfg iceberg`), or `--source-catalog`/`--sink-catalog` plus
`--source-uri`/`--sink-uri` (`sfg convert`); tables are chosen with `--table`.

## `rinexqc`

`rinexqc.Analyze(path, rinexqc.Options{GapMinSec: ...}) (Report, error)` reads
a RINEX observation file through gnsstools' `rinex.NewScanner`;
`Report.String()` formats it. `sfg rnxqc` is flags and a call to it.

## `convert`: the runner

`convert.Run(ctx, reader, writer, sel) (*Result, error)` connects one `Reader`
to one `Writer`: it validates up front (`Writer.Accepts` for every table the
Reader will yield; a refusal is an error wrapping `ErrUsage`), runs the
batches, and collects per-batch status and `Output`s into a `Result` (the
`--result` JSON, `ResultSchema` 1). `ExitCode(res, err)` gives the exit code:
`ExitOK` 0; `ExitFatal` 1 (a fatal error, or nothing was written); `ExitUsage`
2; `ExitPartial` 3 (some batches failed, others were written).

A Reader that yields no batch has matched nothing: the run records "selection
matched no rows" and is `ExitFatal`; so is a run whose every input was skipped
("no recognised input files"). A raw file that parses to zero rows still yields
a batch, so it is a success. A Writer whose `Close` fails is `ExitFatal` when
nothing was written, else `ExitPartial`. `convert` imports only `storage`.

## `cmd/sfg`: the CLI

Flag parsing and backend choice, and nothing else. `spec.go` holds `Spec`
(one conversion as given on the command line), `CheckFlags`, `ParseScope` and
`CheckLogSource`; `plan.go` holds `Conversion` (`NewConversion` checks a `Spec`
and builds its Reader and Writer; `Run` opens an Iceberg one only then, so
nothing connects before the flags are checked). Every command that moves
data builds a Reader and a Writer and calls `convert.Run`: `convert` takes both
from flags, while `iceberg ingest`, `iceberg export`, `rinex` and `level0
rinex` pick them for the everyday paths (`sfg rinex` is a raw or Iceberg Reader
into the RINEX Writer). `iceberg build`, `rnxqc` and `crinex` don't move rows.
Flags, exit codes, the `--result` JSON and the output layout are the contract
with the Python caller (`novatel_level0_operations.py`, which runs
`sfg convert --source raw --sink files --table-format parquet` and reads
`<out>/gnssa_l0/<table>/*.parquet`).

## Notes and limits

- **CSV is lossy for strings.** An empty string in a CSV string column reads
  back as null, so Parquet is the lossless format.
- **CSV loses provenance.** Batches read from CSV have `Source = nil`, and an
  Iceberg sink records no `sfg.source-*` properties for them.
- **`lock_time_max` is not stored in `gnss_observations`.** `rinex.ToEpochs`
  infers the bound from the log-source type: RANGECMPB (a saturating 21-bit
  counter) and RANGECMP5B (4-bit buckets) are bounded, RANGEA lock times are
  exact, and any other source is left exact with a warning.
- **Field order is column order.** Reordering a table struct's fields changes
  the field IDs of newly created tables; existing tables are evolved by name.
  `dev/verify`'s `schemas.golden` and `digests.golden` catch an accidental
  change.
- **A file feeding N tables is read N times.** Performance work on that is out
  of scope.
- **Derived tables** (PPP antenna positions, GARPOS inputs) are declared in
  `earthscope` like the rest, but no Go code produces them yet.
