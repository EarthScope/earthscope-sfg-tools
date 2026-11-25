# Go layers and abstractions (rework)

Status: implemented 2026-11-23. Task 10 (gnsstools v0.140 bump, decision D8) was skipped: `earthscope/observations.go` still takes the observations definition from a temporary SQLite catalog, and replacing it with gnsstools' exported definition is a follow-up. `src/go/ARCHITECTURE.md` now describes the code; this file is the design record, and builds on the inventory in `go-layers-concerns.md`.

## Intent

- Low-level code is organised pedantically, and the higher levels offer a few plain abstractions. Callers see straightforward types and call methods on them; the complexity is hidden inside those methods.
- Every EarthScope-specific decision lives in one package, `earthscope`, that reads top to bottom as declarations.
- Each column is declared once.

## Decisions

| # | Decision | Decided by |
|---|---|---|
| D1 | An `earthscope` package holds the singletons: the catalog, database and table definitions, and the log sources. Definitions only: deployment settings (warehouses, region, Glue IDs, the `dev_` prefix) stay as flags. | user |
| D2 | Parsing stays in its own package (`fileparse`: format packages plus registry). | user |
| D3 | A table's Go struct is its definition. Field order gives the column order, the Go type gives the Iceberg type, a non-pointer field means required, and tags carry the name, doc and checks. One generic builder replaces the per-table builders. | user (option A) |
| D4 | Column groups are written out flat in each struct (no embedded groups expanded by a suffix rule), so every column name appears in the source. | user |
| D5 | RINEX QC moves out of the CLI into `pkg/rinexqc`, reading through gnsstools' `rinex.NewScanner`. | user |
| D6 | The Iceberg catalog machinery is private to the Iceberg backend (`storage/iceberg/internal/catalog`). | implied by "complexity hidden within methods"; not objected to |
| D7 | The generic definition types move from `catalog` to a new `schema` package. | proposed, not objected to |
| D8 | The observations table definition comes from gnsstools' exported functions (gnsstools v0.140.0), not from a throwaway SQLite catalog. | user (gnsstools change) |
| C1 | Checks use tag syntax: `check:"0..360"`, `check:">=0"`, `check:"<=90"`, `check:"in=A\|B"`. | Claude's call |
| C2 | Time column, sources, partitioning and sort order are options to `schema.Define`. | Claude's call |
| C3 | No column-name constants: struct fields replace the strings, and the only remaining name, `stream_edid`, is `schema.StreamEDID`. | Claude's call (replaces the earlier decision to add constants) |
| C4 | The EarthScope log-name and product constants (`LogINTGRPLY`, `ProductPRIDE`, …) move from `edid` to `earthscope`; `edid` keeps the identity types only. | Claude's call |
| C5 | `Spec`/`Conversion`/`CheckFlags` (flag parsing) move from `convert` to `cmd/sfg`, so `convert` imports only the `storage` interfaces. | carried over (deferred M1) |
| C6 | `fileparse.For(path)` returns the parser for a file name, replacing the callers' loop over `Parsers`/`Patterns`. | Claude's call |

## Layers

Bottom to top. A package imports only packages above it in this table, so dependencies point upward.

| Package | Holds | Imports (in-repo) | Boundary |
|---|---|---|---|
| `edid` | Identity types: `Scope`, stream EDID, the `LogSource` type, `AllLogSources` | none | none |
| `schema` | Generic definition types and the one Arrow builder | edid | none (pure) |
| `earthscope` | The singletons: table structs and their definitions, databases, the `SFG` catalog, log sources, file-type names | schema, edid | none (pure); gnssiceberg for definitions only |
| `fileparse` (+ format packages) | Decoding a file into rows of one table; the registry | earthscope, schema, edid | filesystem read |
| `storage` | The Reader/Writer contract: `Batch`, `Selection`, `Window`, provenance (`SourceFile`) | schema, edid | none |
| `storage/raw` | Reader over raw files (fileparse) | storage, fileparse, earthscope | filesystem read |
| `storage/files` | CSV/Parquet Reader and Writer | storage, schema | filesystem |
| `storage/rinex` | RINEX Writer | storage, earthscope | filesystem write |
| `storage/iceberg` (+ `internal/catalog`) | Iceberg Reader and Writer; connecting, build/evolve/load, replace-by-span, scan, the warehouse guard, the time-sanity check | storage, schema | network (Glue, S3), local SQLite |
| `rinexqc` | RINEX QC analysis and report | none in-repo (gnsstools rinex) | filesystem read |
| `convert` | `Run`, `Result`, exit codes | storage | none |
| `cmd/sfg` | Flags → constructors → `convert.Run`; flag parsing (`Spec`) | everything | user |

Rules:
1. Only `storage/iceberg` reaches Iceberg catalogs. Nothing else imports iceberg-go's `catalog`/`table` packages; `schema` uses iceberg-go's type definitions only.
2. `schema` knows no EarthScope names; `earthscope` holds no logic beyond declarations.
3. Format packages don't import Arrow or `storage`. They return `[]R`.
4. `convert` imports no concrete backend.
5. Every table is declared in `earthscope`, exactly once.

```mermaid
graph BT
  schema --> edid
  earthscope --> schema
  fileparse --> earthscope
  storage --> schema
  raw[storage/raw] --> storage
  raw --> fileparse
  files[storage/files] --> storage
  rinex[storage/rinex] --> storage
  rinex --> earthscope
  iceberg[storage/iceberg] --> storage
  convert --> storage
  cmd[cmd/sfg] --> convert
  cmd --> raw & files & rinex & iceberg & rinexqc
```

## Abstractions and interfaces

### `schema`: definitions and the builder

```go
// Row is embedded first in every table struct. The builder stamps
// stream_edid as edid.Stream(scope, LogSource).
type Row struct{ LogSource edid.LogSource }

const StreamEDID = "stream_edid"

// TableDef is the untyped definition: what databases list and storage reads.
type TableDef struct {
    Name, Doc  string
    TimeColumn string
    Sources    []edid.LogSource
    // unexported: iceberg schema, checks, partitioning, sort, external
}
func (t TableDef) IcebergSchema() (*iceberg.Schema, error)
func (t TableDef) PartitionSpec() (iceberg.PartitionSpec, error)
func (t TableDef) SortOrder() (table.SortOrder, error)
func (t TableDef) Properties() (iceberg.Properties, error)
func (t TableDef) ArrowSchema() (*arrow.Schema, error)
func (t TableDef) Validate(rows arrow.Table) error

// Table[R] is a definition plus its row type. Define reads R's fields once
// (reflection, cached) and panics on an invalid struct at package init, so
// a bad declaration fails every test and every run immediately.
type Table[R any] struct{ /* TableDef + field plan */ }
func Define[R any](name, doc string, opts ...Option) Table[R]
func DefineExternal[R any](name, doc string, ext func() (External, error),
    build func(rows []R, scope edid.Scope) (arrow.Table, error), opts ...Option) Table[R]
func (t Table[R]) Def() TableDef
func (t Table[R]) Build(rows []R, scope edid.Scope) (arrow.Table, error)

// Options
func Time(column string) Option
func Sources(srcs ...edid.LogSource) Option
func PartitionBy(keys ...PartitionKey) Option
func SortBy(columns ...string) Option

type DatabaseDef struct{ Name, Doc string; Tables []TableDef }
func (d DatabaseDef) Ref(t TableDef) TableRef   // panics if d doesn't list t
type TableRef struct{ Database DatabaseDef; Def TableDef }
func (r TableRef) String() string               // "gnssa_l0.attitude_ahrs"

type CatalogDef struct{ Databases []DatabaseDef }
func (c CatalogDef) Refs() []TableRef
func (c CatalogDef) Only(defs ...TableDef) CatalogDef
func (c CatalogDef) Lookup(qualifiedOrBare string) (TableRef, error)
```

Field mapping: `string`→string, `int32`→int, `int64`→long, `float64`→double, `bool`→boolean, `time.Time`→timestamptz (microseconds). A pointer field is nullable; anything else is required. Tags are `col` (name, required), `doc`, and `check`. A field without a `col` tag is a declaration error, except the embedded `schema.Row`.

### `earthscope`: the singletons

```go
// attitude.go
type AttitudeAHRS struct {
    schema.Row
    Time           time.Time `col:"time" doc:"Epoch, UTC"`
    TimeInstrument float64   `col:"time_instrument" doc:"Instrument-relative time [s]; a device clock reading, kept for drift/reset diagnostics" check:">=0"`
    TimeStartCount *int32    `col:"time_start_count" doc:"Start count for the time" check:">=0"`
    TimeStatus     *string   `col:"time_status" doc:"Status of the time data"`
    Acx            *float64  `col:"acx" doc:"Acceleration, X axis [m/s^2]"`
    // ... acy acz h h_mag p r
}

var AttitudeAHRSTable = schema.Define[AttitudeAHRS]("attitude_ahrs",
    "Attitude from the Sonardyne AHRS block of SV3 events (QCPIN) and the full-rate XSENS log (AHRS00). ...",
    schema.Time("time"), schema.Sources(AHRS00AHRS, QCPINAHRS))

// observations.go: schema owned by gnsstools
type GNSSObs struct{ schema.Row; Epoch observation.Epoch }
var GNSSObsTable = schema.DefineExternal[GNSSObs]("gnss_observations", "...",
    gnsstoolsObservations, buildGNSSObs, schema.Sources(NOV000RANGEA, NOV770RANGECMPB, ...))

// databases.go
var GNSSA_L0 = schema.DatabaseDef{Name: "gnssa_l0", Doc: "...", Tables: []schema.TableDef{AttitudeAHRSTable.Def(), ...}}
var GNSSA_L1, GNSSA_L2 = ...
var SFG = schema.CatalogDef{Databases: []schema.DatabaseDef{GNSSA_L0, GNSSA_L1, GNSSA_L2}}

// logsources.go, filetypes.go: as in datamodels/logsources.go today, plus the
// file-type names and the log/product constants from edid.
```

Naming: the struct takes the table's concept name (`AttitudeAHRS`), and the definition adds `Table` (`AttitudeAHRSTable`). Refs keep today's names (`L0AttitudeAHRS = GNSSA_L0.Ref(AttitudeAHRSTable.Def())`). The Level 1/2 product tables are declared the same way, as structs with no producer in Go.

`gnsstoolsObservations` is a plain function over `gnssiceberg.ObservationsTableSchema/PartitionSpec/SortOrder` and `WithMetadataCleanup(ObservationsTableProperties())`, with no I/O.

### `fileparse`: decoding

```go
// A format package exports one function per table it fills:
func ParseAHRS(path string, src edid.LogSource) ([]earthscope.AttitudeAHRS, error)

// The registry pairs it with its table:
var Parsers = []Parser{
    Entry(FileTypeAHRS00, earthscope.L0AttitudeAHRS, earthscope.AttitudeAHRSTable, ahrs00.ParseAHRS),
    ...
}
func Entry[R any](fileType string, ref schema.TableRef, t schema.Table[R],
    parse func(string, edid.LogSource) ([]R, error)) Parser

func For(path string) ([]Parser, error)  // the parsers for a file name; ErrUnknownFileType
func (p Parser) Parse(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error) // parse → Build → stream check
```

Format packages don't import Arrow; the registry does the building, through `Table[R].Build`.

### `storage` and its backends

These are unchanged in shape from the 2026-11-19 design (`Reader`, `Writer`, `Batch{Ref, Table, Source, Err}`, `Selection`, `Output`), with the types taken from `schema`. `Window` and the provenance helpers (`SourceFile`, `HashFile`, the `sfg.source-*` keys) move here from `catalog`.

```go
// storage/iceberg: the only door to Iceberg
func NewLocal(ctx context.Context, dir string, def schema.CatalogDef, opts ...Option) (*Iceberg, error)
func NewGlue(ctx context.Context, warehouse string, def schema.CatalogDef, opts ...Option) (*Iceberg, error)
func ParseConfig(kind, warehouse string, opts ...Option) (Config, error) // was catalog.ParseConfig
func (i *Iceberg) Read(ctx, sel) iter.Seq[storage.Batch]
func (i *Iceberg) Write(ctx, b storage.Batch) ([]storage.Output, error)   // replace-by-span, guard, provenance inside
func (i *Iceberg) SnapshotProperties(ctx, ref schema.TableRef) (map[string]string, error) // for dev/verify
func (i *Iceberg) Close() error
```

### `rinexqc`

```go
func Analyze(path string, opts ...Option) (Report, error) // reads via gnsstools rinex.NewScanner
type Report struct{ Header, Epochs, Multipath, SNR, Slips, Gaps ... }
func (r Report) String() string
```

`cmd/sfg/rnxqc.go` keeps only the flags.

### `convert` and `cmd/sfg`

`convert.Run(ctx, r storage.Reader, w storage.Writer, sel storage.Selection) Result` is unchanged. `cmd/sfg` owns `Spec`, picks and constructs backends, and calls `Run`; `sfg rinex` also goes through `Run`, with a `storage/rinex` Writer, so the §6 exception in ARCHITECTURE.md goes away.

## What moves where

| From | To |
|---|---|
| `catalog.TableDef`, `TableRef`, `DatabaseDef`, `CatalogDef`, `Check`, `PartitionKey`, `External`, `StreamEDIDName` | `schema` |
| `catalog` connect/build/evolve/load/replace/scan, `Config`, `ParseConfig` | `storage/iceberg/internal/catalog` (config via `storage/iceberg`) |
| `catalog.Window`, `SourceFile`, `HashFile`, `SourceProps`, `PropSource*` | `storage` |
| `datamodels` table vars, databases, `SFG`, refs, log sources | `earthscope` |
| `datamodels` Row structs + `Build<X>` (12 builders) | struct fields in `earthscope` + `schema.Table[R].Build` |
| `datamodels/gnsstools.go` (temporary SQLite catalog) | `earthscope/observations.go` (plain call, gnsstools v0.140.0) |
| `datamodels/diagram.go` (`SourcesMermaid`, `CheckDefinitions`) | `earthscope` (checks) and `dev/gen_readme` (diagram) |
| `edid` log/product constants | `earthscope` |
| `fileparse` FileType constants | `earthscope` (registry and `Patterns` stay in `fileparse`) |
| `convert.Spec`, `Conversion`, `CheckFlags`, backend selection | `cmd/sfg` |
| `cmd/sfg/rnxqc.go` analysis (616 lines) | `pkg/rinexqc` |

## Risks

- **Field order is column order.** Reordering struct fields changes the field IDs of newly created tables. Existing tables are evolved by name and are unaffected, which matches `newSchema` today. Mitigation: a `dev/verify` check that compares each `earthscope` table's schema with a golden file.
- **Reflection builder speed.** gnss_observations, the big table, keeps its own builder. The others build from a plan computed once per type; measure on SLT1 before and after.
- **Long tags.** Some docs run past 100 characters in a tag. That's accepted (D3); gofmt leaves tags alone.
- **gnsstools v0.140.0 is a prerequisite for D8.** Until it's released, `earthscope/observations.go` keeps the temporary-catalog function.

## Order of work

1. `schema`: types, `Define`, the builder, and the tag parsing. Verify that `Define`d schemas equal today's `newSchema` output, table by table.
2. `earthscope`: move the declarations and convert each table to a struct. `datamodels` re-exports during the move, then is deleted.
3. `fileparse`: format packages return `[]earthscope.X`, registry `Entry`, `For`.
4. `storage`: take in `Window` and provenance; hide `catalog` under `storage/iceberg/internal`.
5. `convert`/`cmd/sfg`: move `Spec`; `sfg rinex` through `Run`.
6. `rinexqc`.
7. Bump gnsstools to v0.140.0; replace the temporary catalog.
8. Update ARCHITECTURE.md, pkg/README.md and gen_readme.

Verification at each step: `go build`/`vet`, `go test ./cmd/sfg/ ./dev/verify/`, `dev/verify/verify.sh local` matching the baseline, and `-glue` against `dev_` only.
