# Go Layers Rework Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rework `src/go` so that every EarthScope-specific declaration lives in one `earthscope` package, each table is declared once as a Go struct that one generic builder turns into Arrow, and the Iceberg catalog machinery is private to the Iceberg backend.

**Architecture:** The generic definition types move from `catalog` to a new `schema` package, which also holds `Define[R]` and the reflection builder. `earthscope` holds the singletons (tables as structs, databases, `SFG`, refs, log sources, file types). `datamodels` disappears, and `catalog` moves to `storage/iceberg/internal/catalog`. Flag parsing moves from `convert` to `cmd/sfg`, and RINEX QC moves to `pkg/rinexqc`. Before anything changes, golden files pin every table definition and the content of every parsed table, and every task must reproduce them exactly.

**Tech Stack:** Go 1.26, apache arrow-go v18, iceberg-go v0.7, gnsstools v0.117.0 (v0.140.0 in Task 10), cobra.

**Spec:** `.blueprint/go-layers.md` (decisions D1–D8, C1–C6). The current contract is `src/go/ARCHITECTURE.md`, which Task 11 rewrites.

## Global Constraints

- **Never commit.** No `git commit`, `git add`, `git rm --cached` or any other git write. The user commits.
- **No new test files.** The only `_test.go` files that may change are `src/go/dev/verify/verify_test.go` and the existing `src/go/cmd/sfg/*_test.go`. No per-package unit tests.
- **Glue writes go only to `dev_`-prefixed databases** under `SFG_DEV_WAREHOUSE=s3://test-sfg-api/sfg-dev` with `AWS_REGION=us-east-2`. Never run an unprefixed Glue command. Production lives under `s3://test-sfg-api/gnssa-test/` and must not be touched.
- **Goldens are frozen after Task 1:** `dev/verify/schemas.golden`, `dev/verify/digests.golden` and `dev/verify/digests_sample.golden`. A task that needs one of them changed has a bug, except where a step names the change explicitly.
- **Unchanged outputs:** the CLI flags, the exit codes (0 ok, 1 fatal, 2 usage, 3 partial), the `sfg convert --result` JSON, and the output file layout. The Python caller (`novatel_level0_operations.py`) depends on these.
- **The check suite**, run from `src/go` at the end of every task:
  ```
  test -z "$(gofmt -l .)"
  go build ./... && go vet ./...
  go test ./cmd/sfg/ ./dev/verify/
  SFG_SAMPLE_RAW=/Users/franklyndunbar/Project/SeaFloorGeodesy/Data/SFGMain2/cascadia-gorda/SLT1/2026_A_1126/raw go test ./dev/verify/ -run 'TestSchemasGolden|TestTableDigests'
  go run ./dev/gen_readme -check
  dev/verify/verify.sh local | diff - dev/verify/baseline.txt
  ```
  Every command must succeed, and the diff must be empty.
- **Glue suite**, at the end of Tasks 7 and 11 only: `SFG_DEV_WAREHOUSE=s3://test-sfg-api/sfg-dev AWS_REGION=us-east-2 go test ./dev/verify/ -glue`.
- **Field mapping for `schema.Define`:**

  | Go type | Iceberg type |
  |---|---|
  | `string` | string |
  | `bool` | boolean |
  | `int32` | int |
  | `float32` | float |
  | `float64` | double |
  | `time.Time` | timestamptz, microseconds, appended as `t.UnixMicro()` |

  A pointer to any of these is nullable, and a nil pointer becomes null. Any other field type is a declaration error.
- **Tags:**
  - `col:"name"` is required on every field except the embedded `schema.Row`.
  - `doc:"..."` is optional.
  - `check:"..."` is optional and takes exactly one of: `lo..hi` (Ge lo, Le hi), `>=v`, `<=v`, `>v`, `<v`, or `in=A|B|C`.
- **`stream_edid` is always the first column**, from the embedded `schema.Row`, with doc `Stream EDID, network.station.campaign.file_type.log_source`.
- **Rows hold UTC.** A parser whose source time is GPS-scale converts it before filling the row. The builder does no time-scale conversion.

## Review Focus

1. **Tables without fixture data** (`attitude_ahrs`, the four `gnss_*` GNSS00 tables, the three `transceiver_*` tables, `insstdev`, `gnss_antenna_positions`). Nothing in the repo's fixtures exercises their builders. `TestTableDigests` with `SFG_SAMPLE_RAW` covers them, using one SLT1 file per type (Task 1).
2. **Null vs zero:** a nil pointer must become null, and a zero non-pointer must become 0, never null. The digests encode nulls distinctly (Task 1).
3. **Field order becomes the field IDs of new tables.** `schemas.golden` records IDs, types, required flags and docs (Task 1).
4. **A malformed struct declaration** (missing `col` tag, unsupported type, bad `check`) must fail at package init with the table and field named. Pinned by `TestDefineRejects` (Task 4).
5. **GPS→UTC moving from the `inspva`/`insstdev` builders into the parsers.** The `inspva` digests from DFOP00 and NOV000 pin it (Tasks 1 and 4).
6. **`sound_speed` (CTD, Sea-Bird) has no sample in SLT1.** Its builder change is checked only by the schema golden and by review. The executor records this in the ledger, and the gap stays open.

---

### Task 1: Pin today's definitions and table contents

**Files:**
- Modify: `src/go/dev/verify/verify_test.go`
- Create: `src/go/dev/verify/schemas.golden`, `src/go/dev/verify/digests.golden`, `src/go/dev/verify/digests_sample.golden` (generated)

**Interfaces:**
- Produces: `TestSchemasGolden`, `TestTableDigests`, and the `-update` flag. Later tasks change only the package these tests import their definitions from (`datamodels.SFG` → `earthscope.SFG`), never the goldens.

- [ ] **Step 1: Add `-update` and `TestSchemasGolden`.** For each `ref` in `datamodels.SFG.Refs()`, in order, it writes a block:
  - `# <ref>`;
  - `time <TimeColumn>`;
  - `sources <LogSource.String()…>`, sorted;
  - one line per schema field: `<id> <name> <type> <required> <doc>`;
  - `spec <field_id> <name> <source_id> <transform>` per partition field;
  - `sort <source_id> <direction> <null order>` per sort field;
  - `prop <k>=<v>` per property, sorted;
  - `check <column> <Ge> <Le> <Gt> <Lt> <IsIn>` per check, sorted by column.

  It compares the result with `schemas.golden`; with `-update` it writes the file instead.
- [ ] **Step 2: Add `TestTableDigests`.**
  - **Fixtures:** for each fixture in `fixtures` and each parser from `fileparse.ForFileType(fileparse.FileTypeOf(path))`, it parses with `edid.AllLogSources` and the test `scope`.
  - **Per stream:** for each `stream_edid`, it writes `<table> <stream_edid> <rows> <sha256>`. The hash is over the column names and types in schema order, then each row in table order, with each cell rendered by `arr.ValueStr(i)` and nulls as `\x00NULL`.
  - **Compare:** it checks the result against `digests.golden`.
  - **SLT1 sample:** when `SFG_SAMPLE_RAW` is set, it does the same for the first file (sorted by name) of each file type found in that directory, against `digests_sample.golden`, with the same scope. When the variable is unset it calls `t.Skip`.
- [ ] **Step 3: Generate the goldens on the unchanged code.**
  Run: `go test ./dev/verify/ -run 'TestSchemasGolden|TestTableDigests' -update` with `SFG_SAMPLE_RAW` set as in the check suite.
  Expected: three new files; `digests_sample.golden` contains rows for `attitude_ahrs`, `gnss_antenna_positions`, `gnss_satellites_in_view`, `gnss_dop`, `gnss_course_speed` and `transceiver_*`. Record in the ledger any of these tables that has no rows, and which file types the sample covered.
- [ ] **Step 4: Time today's builders.** Copy the first file of each type from `SFG_SAMPLE_RAW` into a scratch directory, then run `go build -o <scratch>/sfg-old ./cmd/sfg` and `/usr/bin/time -l <scratch>/sfg-old convert --source raw --sink files --table-format parquet --scope cascadia-gorda/SLT1/2026_A_1126 --out <scratch>/out <scratch>/sample/*` three times. Record the median wall time and peak RSS in the ledger, and keep `sfg-old` for Task 6.
- [ ] **Step 5: Run the check suite.** Expected: everything passes, and the goldens match on a second run without `-update`.

### Task 2: `schema`, the definition types

**Files:**
- Create: `src/go/pkg/schema/schema.go`, `src/go/pkg/schema/defs.go`
- Modify: every importer of the moved symbols (`pkg/catalog`, `pkg/datamodels`, `pkg/fileparse`, `pkg/storage/...`, `pkg/convert`, `cmd/sfg`, `dev/...`)
- Delete: the moved declarations in `pkg/catalog/tables.go` and `pkg/catalog/definitions.go`

**Interfaces:**
- Produces:
  - **In `pkg/schema`:** `TableDef`, `Check`, `PartitionKey`, `External`, `DatabaseDef`, `TableRef`, `CatalogDef` and `const StreamEDID = "stream_edid"`. Fields and methods are unchanged from `catalog` (`IcebergSchema`, `PartitionSpec`, `SortOrder`, `Properties`, `ArrowSchema`, `Validate`; `DatabaseDef.Table/Has/Ref/Refs`; `TableRef.String`; `CatalogDef.Database/Refs/Find/Only`).
  - **`StreamWindows` stays in `catalog`** and takes a `schema.TableDef`.

- [ ] **Step 1: Move the types and their methods** from `catalog/tables.go` (lines 25–280, except `StreamWindows`) and `catalog/definitions.go` into `pkg/schema`. Rename `StreamEDIDName` to `StreamEDID`. `schema` imports only `edid`, arrow-go and iceberg-go's `iceberg` and `table` packages. It must not import `iceberg-go/catalog` or any repo package other than `edid`.
- [ ] **Step 2: Update every reference.** `catalog.TableDef` becomes `schema.TableDef`, and likewise for the other moved names; `catalog.StreamEDIDName` and `datamodels.StreamEDIDName` become `schema.StreamEDID`. This is mechanical: `gofmt -r` or a word-bounded rename, with no behaviour change.
- [ ] **Step 3: Run the check suite.** Expected: everything passes, with the goldens unchanged.

### Task 3: `earthscope`, the singletons

**Files:**
- Create: `src/go/pkg/earthscope/{databases.go,refs.go,logsources.go,filetypes.go,names.go,tables_l0.go,tables_products.go,observations.go,checks.go}`
- Modify: `pkg/datamodels/*` (keeps only `rows_*.go` and `rows_build.go`), `pkg/edid/edid.go`, `pkg/fileparse/fileparse.go`, all importers
- Delete: `pkg/datamodels/{catalogs.go,refs.go,logsources.go,parsed.go,products.go,tables.go,gnsstools.go,diagram.go}`

**Interfaces:**
- Produces:
  - **Vars, under the same names they have today:** `earthscope.SFG`, `GNSSA_L0`, `GNSSA_L1`, `GNSSA_L2`, `Refs`, `L0TWTT` … `L2CommunityStandard`, all 31 `LogSource` vars, every `TableDef` var (`TWTT`, `INSPVA`, …, `Garpos`, `CommunityStandard`).
  - **File types:** `earthscope.FileTypeAHRS00` … (moved from `fileparse`).
  - **Constants moved from `edid`:** the log and product constants (`LogINTGRPLY`, `ProductPRIDE`, …).
  - **`earthscope.CheckDefinitions() error`**, moved from `datamodels/diagram.go`. `SourcesMermaid` moves to `dev/gen_readme/main.go`.
  - **What stays in `edid`:** `Scope`, `LogSource`, `AllLogSources`, `Stream`, `ParseLogSource`, `AntennaLogName`, `Sep`.

- [ ] **Step 1: Move the declarations** from the deleted `datamodels` files into the `earthscope` files named above, unchanged, still as `schema.TableDef` literals. The `newSchema`/`bound`/`checks` helpers move with them, unexported. `earthscope` must not import `fileparse`, `storage`, `catalog` or `datamodels`.
- [ ] **Step 2: Move the `FileType*` constants** out of `fileparse` and the log/product constants out of `edid`. `fileparse.Patterns`, `FileTypeOf`, `ForFileType`, `Parsers` and `CheckRegistry` stay in `fileparse` and use `earthscope.FileType*`.
- [ ] **Step 3: Update importers.** `datamodels` (now rows and builders only) imports `earthscope` for its table vars. Switch the tests in `verify_test.go` from `datamodels.SFG` to `earthscope.SFG`. Point `dev/gen_readme` at `earthscope.CheckDefinitions` and its local `sourcesMermaid`.
- [ ] **Step 4: Run the check suite.** Expected: everything passes; the goldens and the README are unchanged.

### Task 4: `schema.Define` and the builder; `inspva` as the pilot

**Files:**
- Create: `src/go/pkg/schema/define.go` (`Row`, `Table[R]`, `Define`, `DefineExternal`, options, tag parsing), `src/go/pkg/schema/build.go` (the builder)
- Modify: `pkg/earthscope/tables_l0.go` (the `inspva` struct plus `Define`); `pkg/fileparse/{fileparse.go,nov000/nov000.go,dfop00/dfop00.go,internal/sv3/sv3.go}` as they fill `inspva`; `dev/verify/verify_test.go`
- Delete: `INSPVARow` and `BuildINSPVA` from `pkg/datamodels/rows_ins.go`

**Interfaces:**
- Consumes: `schema.TableDef`, `schema.Check`, `schema.PartitionKey`, `schema.External` (Task 2).
- Produces:
  ```go
  type Row struct{ LogSource edid.LogSource }
  type Table[R any] struct{ /* unexported */ }
  func Define[R any](name, doc string, opts ...Option) Table[R]   // panics on a bad declaration
  func DefineExternal[R any](name, doc string, ext func() (External, error),
      build func(rows []R, scope edid.Scope) (arrow.Table, error), opts ...Option) Table[R]
  func (t Table[R]) Def() TableDef
  func (t Table[R]) Build(rows []R, scope edid.Scope) (arrow.Table, error)
  type Option func(*TableDef)
  func Time(column string) Option
  func Sources(srcs ...edid.LogSource) Option
  func PartitionBy(keys ...PartitionKey) Option
  func SortBy(columns ...string) Option
  ```
  - **Naming in `earthscope`:** the struct gets the concept name (`earthscope.INSPVA`) and the definition gets a `Table` suffix (`earthscope.INSPVATable`). Ref vars keep their names (`L0INSPVA = GNSSA_L0.Ref(INSPVATable.Def())`).
  - **Parser signature:** `func(path string, src edid.LogSource) ([]earthscope.INSPVA, error)`.
  - **Registry:** `fileparse.Entry` becomes `Entry[R any](fileType string, ref schema.TableRef, t schema.Table[R], parse func(string, edid.LogSource) ([]R, error)) Parser`.

- [ ] **Step 1: Add `TestDefineRejects` to `verify_test.go`.** It calls `schema.Define` inside `defer recover()` on four local structs:
  - a field with no `col` tag;
  - an `int64` field;
  - `check:"0..x"`;
  - a struct without an embedded `schema.Row`.

  Each case must panic with a message that contains the table name and the field name (for the last case, `schema.Row`).
- [ ] **Step 2: Run it to see it fail.** Run: `go test ./dev/verify/ -run TestDefineRejects`. Expected: a compile error, because `schema.Define` doesn't exist yet.
- [ ] **Step 3: Implement `define.go`.**
  - **The field plan:** `Define` reflects over `R` once and builds the `iceberg.Schema`. `stream_edid` comes first (ID 1), then the fields in declaration order (IDs 2, 3, …), with types, nullability, docs and checks from the tags (see Global Constraints).
  - **Cache:** the plan is stored on the `Table[R]` value; nothing is global.
  - **Defaults:** `PartitionBy` and `SortBy` default exactly as `TableDef` defaults them today.
  - **`DefineExternal`:** stores `ext` as `TableDef.External` and `build` as the builder. It does no reflection on columns, but `R` must still embed `schema.Row`.
- [ ] **Step 4: Implement `Table[R].Build` in `build.go`.** It creates an `array.RecordBuilder` from `ArrowSchema()`. For each row it appends `edid.Stream(scope, row.LogSource)`, then each planned field via a per-field append func chosen when the plan is built (nil pointer → `AppendNull`), so no type switch runs per row. It returns the same `arrow.Table` shape `datamodels.newBuilder(...).Table()` produces today.
- [ ] **Step 5: Convert `inspva`.**
  - **Declare:** add `earthscope.INSPVA` (a struct, columns flat, docs and checks copied from today's `INSPVA` def) and `INSPVATable = schema.Define[INSPVA](…)`. Remove the old `INSPVA` `TableDef` var and repoint `L0INSPVA`.
  - **Parsers:** make the nov000, dfop00 and sv3 code fill `earthscope.INSPVA` with UTC times, using the conversion `utcMicros` does today.
  - **Registry:** update the three `Entry` lines.
  - **Delete:** remove `INSPVARow`/`BuildINSPVA`. Leave `insstdev` on the old path for Task 5.
- [ ] **Step 6: Run the check suite, plus `TestDefineRejects`.** Expected: everything passes, and the `inspva` lines in both digest goldens are unchanged.

### Task 5: Every other table as a struct; delete `datamodels`

**Files:**
- Modify: `pkg/earthscope/tables_l0.go`, `pkg/earthscope/tables_products.go`, `pkg/earthscope/observations.go`, every format package under `pkg/fileparse/`, `pkg/fileparse/fileparse.go`, `pkg/storage/rinex/epochs.go` (GNSSObs rows), `cmd/sfg`, `dev/*`
- Delete: `pkg/datamodels/` (whole directory)

**Interfaces:**
- Consumes: `schema.Define`, `schema.DefineExternal`, `Table[R].Build`, `fileparse.Entry` (Task 4).
- Produces:
  - **Level 0 structs and definitions:** `earthscope.TWTT`/`TWTTTable`, `INSSTDEV`, `AttitudeAHRS`, `SoundSpeed`, `GNSSAntennaPositions`, `GNSSSatellitesInView`, `GNSSDOP`, `GNSSCourseSpeed`, `TransceiverInterrogations`, `TransceiverRanges`, `TransceiverSettings`, `CommunityStandard`, and `GNSSObs`/`GNSSObsTable` (via `DefineExternal`; the struct is `GNSSObs{schema.Row; Epoch observation.Epoch}` with today's `BuildGNSSObs` body as its builder).
  - **Product structs and definitions:** `GNSSAntennaPositionsPPP`, `GNSSAntennaPositionsSmoothed`, `Garpos`.
  - **`fileparse.For(path string) ([]Parser, error)`:** returns `ErrUnknownFileType` (new, `errors.New("unrecognised raw file name")`) when no pattern matches. It replaces the `ForFileType(FileTypeOf(path))` call sites.

- [ ] **Step 1: Convert the Level 0 tables** the same way as `inspva` in Task 4, one struct per table with columns flat (D4). The `insstdev` parsers convert GPS time to UTC as `inspva`'s do.
- [ ] **Step 2: Convert the product tables.** `CommunityStandard` (shared by L0 and L2) has its 18 suffixed columns written out (`ant_X0` … `ant_sigZ1`, `heading0` … `roll1`), with the docs `antennaEpochColumns`/`attitudeColumns` generate today. Remove those helper functions.
- [ ] **Step 3: Delete `pkg/datamodels`.** Then add `fileparse.For` and switch its callers (`storage/raw`, `cmd/sfg`, `dev/verify`) to it.
- [ ] **Step 4: Check the layer rules.**
  Run: `go list -deps ./pkg/earthscope | grep -E 'es_sfgtools.*/(catalog|storage|fileparse|convert)'` and `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./pkg/fileparse/... | grep -v '^.*/fileparse ' | grep -E 'arrow-go|/storage'`.
  Expected: both print nothing.
- [ ] **Step 5: Run the check suite.** Expected: everything passes, and both digest goldens and `schemas.golden` are unchanged.

### Task 6: Measure the builder

**Files:**
- Modify: none (a measurement; record the result in the ledger)

- [ ] **Step 1: Time the new builders.** Build the current tree's `sfg` and run the same command as Task 1 Step 4, on the same scratch sample, three times.
- [ ] **Step 2: Compare** with the Task 1 figures in the ledger. Expected: median wall time within 10%. If it's slower, record a ruling with both sets of numbers. Don't optimise inside this plan.

### Task 7: Hide the catalog behind `storage/iceberg`

**Files:**
- Move: `pkg/catalog/*` → `pkg/storage/iceberg/internal/catalog/*`
- Create: `pkg/storage/window.go`, `pkg/storage/provenance.go`
- Modify: `pkg/storage/iceberg/iceberg.go`, `pkg/storage/{raw,files,rinex}`, `pkg/convert`, `cmd/sfg`, `dev/build_level0/main.go`, `dev/slt1_scratch/main.go`, `dev/verify/verify_test.go`

**Interfaces:**
- Produces:
  - **In `storage`:** `storage.Window` (moved from `catalog.Window`, same fields); `storage.SourceFile`, `storage.HashFile`, `storage.SourceProps`, `storage.SourcesOf` and the `PropSourceFile`/`PropSourceSHA` constants (moved from `catalog`).
  - **In `storage/iceberg`:** `iceberg.Config` (a type in `storage/iceberg` with `catalog.Config`'s exported fields; not a type alias) and `iceberg.ParseConfig(name, warehouse string) (Config, error)`. `iceberg.New(ctx, cfg Config, def schema.CatalogDef, opts ...Option)`, `NewLocal` and `NewGlue` keep their signatures, apart from the `Config` type.
  - **New accessors:** `(*Iceberg).SnapshotProperties(ctx context.Context, ref schema.TableRef) (map[string]string, error)` returns the current snapshot's summary properties, or an error if the table has no snapshot. `(*Iceberg).StreamRows(ctx context.Context, ref schema.TableRef) (map[string]int64, error)` replaces `verify_test.go`'s `streamRows` helper, which reads through `*catalog.Table`.

- [ ] **Step 1: Move `Window` and the provenance helpers** into `storage`, keeping their names, and update all callers.
- [ ] **Step 2: Move the rest of `catalog`** to `storage/iceberg/internal/catalog`. Add `iceberg.Config`/`ParseConfig`, `SnapshotProperties` and `StreamRows`. Switch `convert`, `cmd/sfg` and the dev tools to them.
- [ ] **Step 3: Check the layer rules.**
  Run: `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./... | grep -E 'iceberg-go/(catalog|table)' | grep -v '/storage/iceberg'`.
  Expected: nothing.
- [ ] **Step 4: Run the check suite, then the Glue suite.** Expected: both pass. The `-glue` run writes only `dev_` databases.

### Task 8: Flag parsing into `cmd/sfg`

**Files:**
- Move: `pkg/convert/convert.go` (`Spec`, `UsageError`, `CheckFlags`, `ParseScope`, `Conversion`, `New`, the `sources`/`sinks` tables, warehouse helpers) and `pkg/convert/spec.go` → `src/go/cmd/sfg/spec.go`, `src/go/cmd/sfg/plan.go`
- Modify: `pkg/convert/result.go` (keeps `Result`, `Endpoint`, `Selection`, `Input`, `Stream`, `Output`, `Error`, `ExitCode`, `UsageResult`, the tally; exports `(*Result).AddError(stage, subject string, err error)`), `cmd/sfg/*.go`

**Interfaces:**
- Produces:
  - **`convert` is just `Run` and `Result`:** `Run(ctx, storage.Reader, storage.Writer, storage.Selection) (*Result, error)` and the `Result` types. It imports only `storage`, `schema` and `edid`.
  - **`ExitCode` treats `cmd/sfg`'s usage error as usage:** `cmd/sfg` defines `usageError`, and `convert.ExitCode` recognises it through a `convert.ErrUsage` sentinel that `usageError` wraps.

- [ ] **Step 1: Move the flag parsing and backend selection** into `cmd/sfg`. `result()`/`sourceEndpoint` become `cmd/sfg` functions that fill `convert.Result`'s exported fields.
- [ ] **Step 2: Route `sfg rinex`, `sfg level0 rinex` and `sfg iceberg export/ingest`** through the same backend selection as `sfg convert`, so every command is "build Reader and Writer, then `convert.Run`".
- [ ] **Step 3: Check the layer rule.**
  Run: `go list -f '{{join .Imports "\n"}}' ./pkg/convert | grep -E 'storage/(raw|files|iceberg|rinex)|fileparse|earthscope'`.
  Expected: nothing.
- [ ] **Step 4: Run the check suite.** Expected: everything passes. `cmd/sfg`'s tests for the ok/partial/nothing_selected/fatal/usage exit codes still pass unchanged.

### Task 9: `pkg/rinexqc`

**Files:**
- Create: `src/go/pkg/rinexqc/{rinexqc.go,stats.go,report.go}`
- Modify: `src/go/cmd/sfg/rnxqc.go` (flags only)
- Modify: `src/go/dev/verify/verify_test.go`

**Interfaces:**
- Produces:
  ```go
  type Options struct{ /* one field per flag runRnxqc reads today, same defaults */ }
  func Analyze(path string, opts Options) (Report, error)
  type Report struct{ /* the values formatReport prints today */ }
  func (r Report) String() string               // byte-identical to today's formatReport output
  ```

- [ ] **Step 1: Pin the current output.** Before moving anything, add `TestRinexQCGolden` to `verify_test.go`. It writes RINEX for `NOV770.RANGECMP5B` from the fixture (as `TestRINEXEpochsRoundTrip` does), runs `sfg rnxqc` on it through `exec` with today's default flags, and compares stdout with `dev/verify/rnxqc.golden`. Generate the golden with `-update`.
- [ ] **Step 2: Move the analysis** (`groupBySV` … `formatReport`) into `rinexqc`. Replace `parseRinexObs` with gnsstools `rinex.NewScanner`. `cmd/sfg/rnxqc.go` keeps only the cobra command and its flags, and calls `rinexqc.Analyze(...).String()`.
- [ ] **Step 3: Run the check suite, plus `TestRinexQCGolden`.** Expected: everything passes, and the QC output is byte-identical. If `NewScanner` reads a value differently from the hand parser and that changes the report, stop and record the difference as a ruling with both outputs. Don't update the golden.

### Task 10: gnsstools v0.140.0 and the observations definition

**Prerequisite:** gnsstools v0.140.0 is tagged, with `geodata/v0.140.0` exporting `ObservationsTableSchema`, `ObservationsPartitionSpec`, `ObservationsSortOrder`, `ObservationsTableProperties` and `WithMetadataCleanup`. Check with `go list -m -versions gitlab.com/earthscope/gnsstools/geodata`. If it isn't tagged, mark this task skipped in the ledger and go on to Task 11.

**Files:**
- Modify: `src/go/go.mod`, `src/go/go.sum`, `src/go/pkg/earthscope/observations.go`

- [ ] **Step 1: Bump the modules.** `go get gitlab.com/earthscope/gnsstools@v0.140.0 gitlab.com/earthscope/gnsstools/geodata@v0.140.0 && go mod tidy`.
- [ ] **Step 2: Replace `gnsstoolsObservations`** with a plain function:
  ```go
  func gnsstoolsObservations() (schema.External, error) {
      so, err := gnssiceberg.ObservationsSortOrder()
      return schema.External{
          Schema:     gnssiceberg.ObservationsTableSchema(),
          Spec:       gnssiceberg.ObservationsPartitionSpec(),
          SortOrder:  so,
          Properties: gnssiceberg.WithMetadataCleanup(gnssiceberg.ObservationsTableProperties()),
      }, err
  }
  ```
  Remove the `os`, `filepath` and `sync` imports from `earthscope`.
- [ ] **Step 3: Run the check suite.** Expected: everything passes. The `gnss_observations` block of `schemas.golden` may differ only in the `prop format-version=2` line, which the old code dropped because Iceberg consumes it at creation. If that is the only difference, update that one line with `-update` and say so in the ledger. Any other difference is a bug.

### Task 11: Docs and the layer check

**Files:**
- Modify: `src/go/ARCHITECTURE.md`, `src/go/pkg/README.md`, `src/go/README.md`, `src/go/dev/gen_readme/main.go`, `.blueprint/go-layers.md` (status line), `src/go/dev/verify/verify_test.go`

- [ ] **Step 1: Add `TestLayerImports` to `verify_test.go`.** It runs `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./...` and fails on any of the following:
  - `pkg/schema` importing a repo package other than `edid`;
  - `pkg/earthscope` importing `catalog`, `storage`, `fileparse` or `convert`;
  - a format package under `pkg/fileparse/` (not the registry) importing arrow-go or `storage`;
  - anything outside `pkg/storage/iceberg` importing `iceberg-go/catalog` or `iceberg-go/table`;
  - `pkg/convert` importing a concrete backend, `fileparse` or `earthscope`.
- [ ] **Step 2: Rewrite `ARCHITECTURE.md`** to the layers, rules and interfaces in `.blueprint/go-layers.md`:
  - the §6 exception is gone;
  - add a "Declaring a table" section with the struct, tag and `Define` example;
  - keep the "Connecting to a catalog" examples, updated to `iceberg.ParseConfig`.

  Regenerate the README diagram (`go run ./dev/gen_readme`). Set the blueprint's status line to "implemented 2026-MM-DD".
- [ ] **Step 3: Run the check suite, then the Glue suite.** Expected: both pass, and `TestLayerImports` passes.
