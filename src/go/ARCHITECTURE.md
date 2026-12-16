# Go architecture: layers and abstractions

Status: **implemented 2026-11-23**, reworking the 2026-11-19 layering. The
design record is `.blueprint/go-layers.md`; this document describes the code.

The Go code turns raw Sonardyne/NovAtel campaign files into Level 0 tables and
moves tables between storage backends (Iceberg, CSV/Parquet, RINEX). Its shape:

- Callers see a few plain types (`Reader`, `Writer`, `Batch`, `Selection`) and
  call methods on them; the complexity is inside the methods.
- Every EarthScope-specific decision is a declaration: the tables in
  `schema`, the catalog and its databases in `earthscope`, the stream names in
  `fileid`.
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
| `fileid` | Identity: `Scope`, `LogSource`, `Stream` (the stream EDID), `AllLogSources`; every file type, log type, log source and derived product name, declared once | none | no |
| `schema` | Generic definition types (`TableDef`, `DatabaseDef`, `CatalogDef`, `TableRef`) and the one Arrow builder | fileid | no |
| `earthscope` | The catalog: databases listing the `schema` tables, the `SFG` catalog, refs | schema, fileid | no |
| `fileparse` and its format packages | `ParseResults` (`fileparse`); decoding one file, once, into rows of every table it feeds (the format packages) | schema, fileid | reads files |
| `fileparse/registry` | The registry: file type → parser, the tables each feeds (`Tables`, from `Sources`), `Build`, file-name patterns, `For` | fileparse, the format packages, earthscope, schema, fileid | no |
| `storage` | The `Reader`/`Writer` contract: `Batch`, `Selection`, `Window`, provenance (`SourceFile`) | schema, fileid | no |
| `storage/raw` | Reader over raw files, through `fileparse` | storage, fileparse, earthscope, schema, fileid | reads files |
| `storage/files` | CSV/Parquet/Arrow Reader and Writer | storage, earthscope, schema | files |
| `storage/rinex` | RINEX Writer | storage, earthscope, schema, fileid | writes files |
| `storage/iceberg` | Iceberg Reader and Writer: connecting (`Config`), build/evolve/load, replace-by-span, scan, warehouse guard; iceberg-go does the catalog, Parquet and S3 work | storage, schema, fileid | Glue, S3, local SQLite |
| `rinexqc` | RINEX QC analysis and report | none (gnsstools `rinex`) | reads files |
| `convert` | `Run`, `Result`, `ExitCode`, `ErrUsage` | storage, schema, fileid | no |
| `cmd/sfg` | Flags into a `Job`, running a Job: choosing backends, calling `convert.Run` | everything | user |

Rules:

1. Only `storage/iceberg` reaches Iceberg catalogs. Nothing else in `pkg/`
   or `cmd/` imports iceberg-go's `catalog` or `table` packages, except
   `schema`, which uses `table` for sort orders and the Arrow schema (never
   `catalog`). The `dev/` programs are outside the layers.
2. `schema` imports only `fileid` of this module (plus gnsstools, for the
   gnss_observations table). It declares the tables but no databases or
   catalog. `earthscope` imports none of `storage`, `fileparse` or Iceberg's
   catalog machinery, and holds no logic beyond declarations.
3. Format packages (under `pkg/fileparse/`) don't import Arrow or `storage`;
   they return a `fileparse.ParseResults`. The registry
   (`fileparse/registry`) builds the Arrow tables; it is apart from
   `fileparse` because it imports the format packages, which import
   `fileparse`. `fileid` imports nothing of this module.
4. `convert` imports only the `storage` interfaces: no concrete backend,
   `fileparse` or `earthscope`.
5. Every table is declared in `schema` (`tables.go`), exactly once, and listed in its
   databases in `earthscope`.

```mermaid
graph BT
  schema --> fileid
  schema --> fileid
  earthscope --> schema
  fileparse --> schema
  fileparse --> schema
  storage --> schema
  storage --> fileid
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

## `fileid`: identity

`Scope` (network/station/campaign), `LogSource`, `Stream` and derived EDID
construction, and every file type, log type and log source name. A log
source is a (file type, log type) pair: RANGEA in NOV000 and
RANGEA in QCPIN are different log sources with different stream EDIDs.

```go
// package fileid
type LogSource struct {
    FileType InputFileType // e.g. "TCVR00"
    LogType  LogType       // e.g. "TCVRRANGE"; "RANGECMPB_1" for a second antenna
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

Declare the struct and definition in `schema/tables.go`, then list the
definition in a database in `earthscope/databases.go` and declare
its ref in `refs.go` (`L0INSPVA = GNSSA_L0.Ref(INSPVATable.Def())`). Code
refers to tables by these ref vars, never by an inline `Ref` or a hand-built
`TableRef`. `earthscope.CheckDefinitions` checks the refs against the
databases.

## `schema` and `earthscope`: the declarations

`schema`: `tables.go` (each table's row struct and definition, Level 0 then
products) and `observations.go` (`GNSSObs`, gnsstools' observations table and
its builder).

`earthscope`: `databases.go` (`GNSSA_L0`, `GNSSA_L1`, `GNSSA_L2`, `SFG`),
`refs.go` (the `L0...`, `L2...` refs and `Refs`) and `checks.go`. File-type,
log and product names (`FileTypeNOV000`, `LogINTGRPLY`, `ProductPRIDE`) and
the log sources are in `fileid`.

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
`fileparse.ParseResults` keyed by row type and log source; it never sees a scope,
an EDID or Arrow.

```go
func Parse(path string) (fileparse.ParseResults, error)

func AddAll[R fileparse.Row](res *fileparse.ParseResults, rows []R)           // each row under its own LogSource
func Get[R fileparse.Row](res fileparse.ParseResults) map[fileid.LogSource][]R
func Rows[R fileparse.Row](res fileparse.ParseResults, src fileid.LogSource) []R // one source, or AllLogSources
```

The registry is one parser per file type. Which tables a file type feeds is
declared once, in each table's `Sources`; `Tables` reads it from there, and
`Build` makes one table from a parse, finding the table's rows by its row type
(`TableDef.RowType`):

```go
var Parsers = map[fileid.InputFileType]func(path string) (fileparse.ParseResults, error){
    fileid.FileTypeNOV000: nov000.Parse,
    // ...
}
func Tables(fileType fileid.InputFileType) []schema.TableRef // tables whose Sources name it, home database, catalog order
func Build(res fileparse.ParseResults, ref schema.TableRef, src fileid.LogSource, scope fileid.Scope) (arrow.Table, error)
func For(path string) (fileid.InputFileType, error)          // by file name; ErrUnknownFileType if none
```

Rules:

1. `src` selects one log source, or `fileid.AllLogSources` for every one in the
   file that feeds the table. Rows carry their `LogSource`; `Build` stamps
   `stream_edid` from scope plus it.
2. A log source not in the table's `Sources` for the parsed file's type is an
   error wrapping `ErrUnknownLogSource`. With every log source, `Build` also
   fails if the parse holds rows of the table's type from a log source no
   declared source accounts for.
3. A file is read once for all its tables: the raw Reader calls the file
   type's parser once, hashes the file once, then calls `Build` for each
   selected table. Each format's low-level decoder is a private helper under
   its `Parse`.
4. A parser that gets a source time on the GPS scale converts it to UTC before
   filling the row; `Build` does no time-scale conversion.
5. `CheckRegistry` checks that every file type a table's `Sources` name has a
   parser and a name pattern, that every parser's file type is named by some
   table, and that every table a parser feeds has a row type. The diagram in
   `pkg/README.md` is generated from those `Sources` (`go run ./dev/gen_readme`).

Layout: `fileparse/registry` holds the registry and file-type detection
(`Patterns`, `For`); one subpackage per format (`tcvr00`, `dfop00`, `nov770`, `nov000`,
`qcpin`, `gnss00`, `ahrs00`, `ctd` for CTD and SEABIRD) and shared
decoders (`novatel`, `utils/gpsa`, `utils/sv3`, `utils/rowutil`).
Format notes are in `pkg/fileparse/log_sources.md` and `novatel770.md`.

## `storage`: the Reader/Writer contract and its backends

```go
type Selection struct {
    Scope      fileid.Scope
    Tables     []schema.TableRef
    LogSources []fileid.LogSource // empty = all
    Columns    []string         // empty = all
    Window     *Window          // optional time window; nil = unbounded
    FileNames  []string         // rows whose file_name is one of these; empty = any
}

type Batch struct {
    Ref    schema.TableRef
    Table  arrow.Table
    Source *SourceFile // raw file path, SHA-256 and file type; nil when not from a raw file
    Err    error       // set: this piece failed; Table is nil
}

type Reader interface {
    Tables() []schema.TableRef
    Read(ctx context.Context, sel Selection, yield func(Batch) error) error
}
type Writer interface {
    Accepts(schema.TableRef) bool
    Write(ctx context.Context, b Batch) error // many calls per table
    Close() ([]Output, error)                 // everything written, in order
}
```

`ErrSkipped` is the `Err` of a batch for a raw file of no recognised type: it
is skipped, not a failure. A failure confined to one batch is reported for that
batch and does not stop the run. Calling `yield` hands it the batch's `Table`:
the Reader neither uses nor releases it afterwards (`convert.Run` releases it
once the Writer returns). A Writer reports what it wrote only from `Close`
(the Iceberg Writer one output per commit, in commit order).
`Selection.Filter` and `StreamMatcher` turn a selection into the row filter and
stream test the Readers apply.

One `Selection` serves every Reader. A Reader that cannot serve a field refuses
it, before reading, through `Selection.Check(reader, serves...)`; it never
ignores one. Every Reader serves `Scope`, `Tables` and `LogSources` with a
`LogType`; Iceberg serves every field; the files Reader also serves `Columns`
and file-type-only `LogSources`; the raw Reader nothing more. The refusal, and
a Writer that cannot hold its rows together (`rinex.ErrMultipleStreams`), wrap
`storage.ErrSelection`; `convert.Run` records either as a `usage` error, so the
caller narrows the selection.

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
- **Commits are gathered** (`Adapter`). `Write` checks a batch and keeps
  it; a table's batches are committed together, as one overwrite whose
  filter is each batch's own streams and spans, when `flushRows` (8 million)
  rows wait and at `Close`. A batch that overlaps in time one already
  waiting, for the same stream, is committed after it, so the later still
  replaces the earlier. Each table has its own committer: tables write
  their data files at the same time, one table's commits stay in order, and
  the catalog update itself is one at a time (`Iceberg.updating`; SQLite
  allows no more). A commit that finds the table changed by
  another writer is rebuilt on the reloaded table, up to three times. A failed commit is `Close`'s error, so the run is
  partial; its inputs are still listed `ok`, because they were parsed.
  Accessors for tests and tools: `Namespace(database)`,
  `SnapshotProperties(ctx, ref)`, `StreamRows(ctx, ref)`.
- **Time sanity before a replace.** The replaced span is each stream's
  [min, max] time in the batch, so one bad time (a packet with no time read as
  1970) would delete every other file's rows of that stream. The window
  computation rejects a time before 1980-01-06T00:00:00Z (GPS time zero) or
  after now+24h with an error naming the stream, column and value. The batch
  fails (the run is partial or fatal); its rows are not dropped silently.
- **Files Writer:** `files.NewWriter(dir, format, opts...)`. With
  `files.Named(scope, prefix)`, what the CLI uses, it writes one file per
  table directly in `dir`, named
  `[<prefix>_]<NET>[.<STA>[.<CAMP>]].<table>.<first>-<last>.<ext>`: the scope
  as given and the span of the rows written, by the table's `TimeColumn`, in
  UTC to the minute. Without it, one file per table and source file,
  `<dir>/<database>/<table>/<name>.<ext>` (`part-00000` with no source), the
  layout the files Reader reads back. Each file is written to a temporary
  file and renamed into place at `Close`, replacing a file of the same name;
  empty batches write nothing; outputs come from `Close`. A Parquet file
  keeps its batches' `Source` in its key-value metadata and the Reader
  restores it; CSV cannot, so CSV-read batches have `Source = nil`.
- **Stream Writer:** `files.NewStreamWriter(out, empty)` writes one table as
  one Arrow IPC stream (the streaming format) to `out` as batches arrive: the
  `arrow` sink, on standard output. It accepts the first table it is asked
  about and refuses any other. When no rows arrive, `Close` still sends
  `empty`, the table's schema with the selected columns, so a reader always
  gets the schema. Its one output has kind `arrow` and path `-`.
- **Raw Reader:** honours `Tables`, `LogSources` with a `Name`, and `Scope`
  (which stamps the rows); it refuses the rest (`Selection.Check`). It parses
  each file once and builds each of its tables from that parse; a file that
  fails to parse is one failed batch per table. Each batch's `Source` carries
  the file type it was read as. Options: `Types`, `MaxFiles`, `Workers`,
  `AsGiven`; and `Table`, which reads Parquet or CSV files of one table as
  they are, or with `Stdin(in)` and the input `-` its rows as one Arrow IPC
  stream (`ingest --stdin`). `NewReader` reads that stream's schema and fails
  unless it has exactly the table's columns and types, in any order; the
  batch's `Source` is the path `-` with no hash.
- **RINEX Writer:** `rinex.NewWriter(dir, settings, moduloMillis, prefix)`
  (files named `[<prefix>_]<RINEX 3 name>`) converts
  Arrow to gnsstools epochs with `rinex.ToEpochs`. A RINEX file holds one
  antenna's stream: a batch of a different stream makes `Write` return an
  error wrapping `rinex.ErrMultipleStreams`, a `storage.ErrSelection` (pick
  one with `Selection.LogSources`); it then writes nothing. It holds epochs until `Close`, so de-duplication and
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
glueCfg := iceberg.GlueConfig("s3://my-bucket/sfg").WithRegion("us-east-2")
// glueCfg.CatalogID = "123456789012" // another account's Glue catalog
glue, err := iceberg.New(ctx, glueCfg, shots)
if err != nil { ... }
defer glue.Close()

// Local warehouse: an SQLite catalog in ./warehouse/catalog.db, data beside it.
local, err := iceberg.NewLocal(ctx, "./warehouse", shots, iceberg.Create())
if err != nil { ... }
defer local.Close()

// Any other kind of catalog: fill in a Config (the CLI does, from the SFG
// catalog configuration file).
rest, err := iceberg.New(ctx, iceberg.Config{Kind: iceberg.REST, Name: "prod-rest", URI: uri}, shots)
```

Where the catalog is (region, account, database names) is the `Config`'s
(`WithRegion`, `CatalogID`, `Databases`). Options are only how to connect and
write: `Create` and `Properties` (added to every snapshot's summary).

**Development databases.** `Config.Databases` maps a declared schema to the
catalog namespace that holds it: `{"gnssa_l0": {Namespace: "dev_gnssa_l0"}}`
makes the code's `gnssa_l0` the Iceberg namespace `dev_gnssa_l0`; a schema not
in the map lives in the namespace of its own name. Pair it with a separate
warehouse such as `s3://<bucket>/sfg-dev` so testing against real Glue never
touches production. The mapping is part of *where*: definitions and refs
never change. On the CLI it is the catalog entry's `databases:` in the SFG
configuration, and `--database dev_gnssa_l0` names the database as the
catalog does.

```go
devCfg := iceberg.GlueConfig("s3://my-bucket/sfg-dev").WithRegion("us-east-2")
devCfg.Databases = map[string]iceberg.Database{"gnssa_l0": {Namespace: "dev_gnssa_l0"}}
dev, err := iceberg.New(ctx, devCfg, earthscope.SFG.Only(earthscope.GNSSA_L0.Refs()...), iceberg.Create())
```

**Warehouse guard.** With `Create()` and a warehouse set, `iceberg.New` first
opens (changing nothing) the tables the catalog already holds and requires each
table's location to lie under the warehouse. A table elsewhere is an error
naming the table, its location and the warehouse, suggesting a `databases:`
mapping, before anything is created or evolved. It stops a development
warehouse given without its database names from evolving the production
`gnssa_l0` tables.

On the command line: `--catalog <name>` and `--database <name>`, both resolved
through the SFG catalog configuration (`--config` or `$SFG_CONFIG`); tables are
chosen with `--table`, by bare name.

## `rinexqc`

`rinexqc.Analyze(path, rinexqc.Options{GapMinSec: ...}) (Report, error)` reads
a RINEX observation file through gnsstools' `rinex.NewScanner`;
`Report.String()` formats it as text, and its JSON form is the `.qc.json`
report. `sfg rinex qc` and `sfg rinex export --qc` analyse each file once
(`cmd/sfg/qc.go`) and write the report, the `rinex_qc` rows, or both.
`rinexqc.Rows(report)` makes its `rinex_qc` rows of the `RINEXQC` product, and
`rinexqc.Parse` is the parser registry's entry for `*O.rnx` files, so
`sfg ingest --database gnssa_l1 --table rinex_qc` checks RINEX files
into Level 1.

## `convert`: the runner

`convert.Run(ctx, reader, writer, sel) (*Result, error)` connects one `Reader`
to one `Writer`: it validates up front (`Writer.Accepts` for every table the
Reader will yield; a refusal is an error wrapping `ErrUsage`), runs the
batches, and collects per-batch status and the Writer's `Output`s (from
`Close`) into a `Result` (the
`--result` JSON, `ResultSchema` 2). `Result.Finish(err, elapsed)` records how
the run ended: `exit_code`, `status` (`ok`, `failed`, `usage` or `partial`,
one per exit code) and `elapsed_ms`. `ExitCode(res, err)` gives the exit code:
`ExitOK` 0; `ExitFatal` 1 (a fatal error, or nothing was written); `ExitUsage`
2; `ExitPartial` 3 (some batches failed, others were written).

A Reader that yields no batch, into a Writer that writes nothing, has matched
nothing: the run records "selection matched no rows" and is `ExitFatal` (an
Arrow stream of no rows still sends the schema, so it succeeds); so is a run whose every input was skipped
("no recognised input files"). A raw file that parses to zero rows still yields
a batch, so it is a success. A Writer whose `Close` fails is `ExitFatal` when
nothing was written, else `ExitPartial`. `convert` imports only `storage`.

## `cmd/sfg`: the CLI

Flag parsing and backend choice, and nothing else. The verbs are `ingest`,
`parse`, `export` (`verbs.go`), `rinex export`, `rinex qc` (`rinex.go`) and
`convert` (`convert.go`); a flag has one name and meaning on all of them, and
shorthands (`--dir`, `--prefix`, `--id`, `--nprocs`, `--catalog CAT:DB[:TABLE]`)
are rewritten to the long flags, so the command line recorded is the long form.

Every verb is a **resolver** (`resolveIngest`, `resolveRINEXQC`, ...): it
turns its flags and the catalog configuration into a `Job` and lists what it
inferred. `job.go` holds the `Job` (source, select, sink, exec, and the
catalog block copied whole from the configuration by `catalogBlock`), its
loader (`loadJob`: JSON or YAML, every key present) and its YAML form.
`exec.go` runs a Job: `Job.prepare` checks it, connecting to nothing, and
returns the run for its pair of source and sink kinds. `ingest`, `parse` and
`export` are a raw or Iceberg Reader into the Iceberg, files or Arrow stream
Writer; `rinex export` a raw or Iceberg Reader into the RINEX Writer, then the
QC and compression of each file; all call `convert.Run`. `rinex qc` (`qc.go`)
builds the `rinex_qc` rows of the files it checked and sends them through
`convert.Run` too. `convert` and `iceberg build` don't move rows. `spec.go`
holds the checks of a raw and of an Iceberg source (`checkRawSource`,
`checkIcebergSource`), `ParseScope` and `CheckLogSource`.

`render.go` is the inverse of the resolvers: `render(job, config)` is the
long-form verb command that makes the Job, which is what the Result records
as `command`. `run.go` holds `sfg run -f` (a Job document, strictly), `sfg
plan` (a verb's Job, or its command, without running it) and `sfg schema`
(the JSON Schemas, generated from the Go types).

`result.go` is the one path every run takes (`reported`, `execute`): resolve,
refuse what was inferred under `--strict`, prepare, print the plan or run,
log, and write the Result to `--result`. Flags, the Job, exit codes, the
`--result` JSON and the output file names are the contract with the Python
SDK (`earthscope_sfg_tools.sfg`).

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
