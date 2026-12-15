# Go deepening: parse once, one selection, one writer shape

Decided 2026-12-14 in an architecture review of `src/go` (the working tree on `ftd-iceberg`). This plan deepens four modules under `pkg/` without changing any command's output. It runs alongside `plans/sfg-cli-task-verbs-and-jobs.md`: where both touch the same thing, the section "Interaction with the CLI plan" says which wins.

## Problem

- **A raw file is decoded once per table it feeds.** The registry is keyed by (file type, table), and the raw Reader runs one job per (file, table), each calling the format's full `Parse` and `storage.HashFile`. GNSS00 and QCPIN are decoded 4×, NOV000, DFOP00 and TCVR00 3×. On the SLT1 sample that is 30 decodes and 30 hashes for 13 files.
- **Which tables a file type feeds is declared twice**, in each table's `Sources` and in the 23-entry `registry.Registry` literal (where each table name is typed again as a key). `CheckRegistry` exists to keep the two in step.
- **A second ingest path**, `Iceberg.Write(ctx, db, scope, ParseResults)`, routes rows by row type, skips the stream check and the `Batch` contract, and makes `storage/iceberg` import `fileparse`. Its only caller is the `dev/dev_constructs.go` sketch.
- **Eight LogSource-stamping loops** in dfop00, qcpin and nov000 set the source on rows that `sv3` and `novatel` return unstamped. `novatel.ObsRows(src, epochs)` already takes the source as an argument.
- **Two copies of the selection logic.** `storage/iceberg/selection.go` (`Query`, `Window`, `streamTerms`, `Filter`, `StreamMatcher`, `hasPrefix`) duplicates `storage/selection.go`, and `Adapter.Read` copies one into the other field by field.
- **Readers treat selection fields three ways.** Iceberg applies `Window` and `Columns`, raw refuses them, and the files Reader ignores `Window` without an error. The CLI blocks `--start/--end` for a files source, so the bug is latent.
- **The Writer seam has side channels.** Iceberg reports outputs from `Write`; files and RINEX return nothing there and expose `Outputs()` after `Close`. The RINEX Writer also exposes `Conflict()`, which `cmd/sfg/rinex.go`, `dev/slt1_scratch` and `dev/verify` read to recover a usage error. `convert.Run` probes the Reader for an undeclared `FileType(path)`.

## Decisions

1. **`Sources` decides the tables; `RowType` only finds their rows.** The registry is keyed by file type alone.
2. **A parse failure is reported as one failed Batch per selected table**, as today, so `res.failed` and the result JSON are unchanged.
3. **`Parser`, `Lookup`, `ForFileType`, `ParseFunc`, `Rows[R]` and `home` are deleted**, not kept as a thin descriptor. Callers use `Tables(ft)`.
4. **The source is an argument.** `sv3` row functions and `novatel.Scan` take the LogSource(s) and return stamped rows. The format packages stay: each is its file type's `Parsers` entry and the documented home of its format. dfop00 and qcpin are not merged.
5. **One Selection.** `iceberg.Query` and `iceberg.Window` are deleted; `Iceberg.Scan` takes the storage selection type.
6. **A Reader refuses a selection field it can't serve**, through one shared check on the selection. It never ignores one. Applying `Window` to the files and raw Readers is a separate feature, not part of this plan (DuckDB was considered for it and rejected: `docs/adr/0001-no-duckdb-in-go-binary.md`).
7. **One sentinel, `storage.ErrSelection`**, for "this backend can't serve this selection": the Reader refusal of decision 6 and the RINEX Writer's `ErrMultipleStreams` both wrap it. `convert.Run` records an error wrapping it with `Stage: "usage"`, which `ExitCode` already maps to `ExitUsage`.
8. **Writers report only from `Close`:** `Write(ctx, Batch) error`, `Close() ([]Output, error)`.
9. **The file type travels on the batch's provenance:** `SourceFile.FileType`, tagged `json:"-"` so the `sfg.source-files` snapshot property keeps its shape.
10. **The conversion plan (`Spec`, `NewConversion`) stays in `cmd/sfg`** (`docs/adr/0002-conversion-plan-stays-in-cli.md`).

## Phases

Order: 1, then 2 (it uses phase 1's registry), then 3 (phases 3a and 3b share `ErrSelection`). Each phase leaves the tree building and dev/verify passing. Per the project's Go testing rule there are no new unit tests: the proof of each phase is the existing integration test in `dev/verify` on its fixtures (`go test ./dev/verify/...`, plus `-glue` against `dev_` databases where noted), with `digests*.golden`, `schemas.golden`, `rnxqc.golden` and `baseline.txt` unchanged byte for byte.

### Phase 1: parse each raw file once

`pkg/fileparse/registry/registry.go` becomes:

```go
var Parsers  map[fileid.InputFileType]func(path string) (fileparse.ParseResults, error) // one per file type: 11
var Patterns map[fileid.InputFileType]string                                            // unchanged
func For(path string) (fileid.InputFileType, error)    // file name → type; ErrUnknownFileType
func Tables(ft fileid.InputFileType) []schema.TableRef // tables whose Sources name ft, in their home database, catalog order
func Build(res fileparse.ParseResults, ref schema.TableRef, src fileid.LogSource, scope fileid.Scope) (arrow.Table, error)
func CheckRegistry() error
```

- `Build`:
  - refuses a `src` not in `ref.Def.Sources` for `res.FileType` (`ErrUnknownLogSource`, before reading any row);
  - checks the log sources `res` holds for `ref.Def.RowType` against the declared ones. This replaces `checkStreams`' scan of the built `stream_edid` column, because `ParseResults` is keyed by `LogSource`;
  - builds with `ref.Def.BuildAny(res.RowsOf(RowType) of src or all, scope)`.
- `CheckRegistry` checks only that every file type named in a `Sources` has a parser and every parser's file type is named by some table, and that no database has two tables with one `RowType` (moved from `storage/iceberg/iceberg.go:74`).
- `pkg/storage/raw/raw.go`: one job per file. The job parses once and hashes once, then for each selected table in `Tables(ft)` (and each named log source) calls `Build` and yields a `Batch`. A parse or hash failure yields one failed `Batch` per selected table. `Workers` now counts files.
- Callers move to `Tables(ft)` / `For` / `Parsers` / `Build`: `cmd/sfg/spec.go` (241, 329, 343), `dev/verify/verify_test.go` (128, 1524), `raw.go` (124, 150, 231, 315).
- Deleted: `ParseFunc`, `Rows[R]`, `Parser` and its methods, `Lookup`, `ForFileType`, `FileTypes` (use `Parsers`' keys), `home`, the `Registry` literal; `storage/iceberg/write.go` (`Iceberg.Write`) and with it `storage/iceberg`'s import of `fileparse`; `nov000.Epochs`, `nov770.Epochs`, `qcpin.Epochs` (no live callers); `nov000.Pattern`, `nov770.Pattern` (unused copies of `Patterns`).
- `dev/dev_constructs.go` ingests through `raw.NewReader` + `convert.Run` instead of `Iceberg.Write`.
- Docs: `ARCHITECTURE.md` (the `fileparse` section and rule 3), `pkg/README.md` and `log_sources.md` via `go run ./dev/gen_readme`.
- **Check:** dev/verify goldens unchanged. `TestLayerImports` passes, now that `storage/iceberg` no longer imports `fileparse`.

### Phase 2: the source as an argument

- `utils/sv3`: `TravelTimes`, `Shots`, `Attitudes`, `INSPVA`, `AntennaPositions` take the `fileid.LogSource` their rows carry.
- `novatel.Scan` takes a log type → LogSource map and returns stamped `INSPVA`/`INSSTDEV` rows.
- `utils/gpsa` gains `Lines(r io.Reader, fn func(at time.Time, line string)) (corrupt int, err error)`: packet → UTC time → lines. `tcvr00.readMessages` and `gnss00.readSentences` use it. ahrs00 (a binary Xsens byte stream) and novatel (`gpsaASCIIReader`) stay as they are.
- The eight stamping loops in dfop00, qcpin and nov000 are deleted.
- This is when the planned DFOP00 AHRS and GNSSINS parsing becomes two calls (`sv3.Attitudes(events, <DFOP00 AHRS source>)`, `sv3.AntennaPositions(events, <DFOP00 GNSSINS source>)`) plus the two new `fileid` log sources and their tables' `Sources`, with no extra parse per table.
- **Check:** dev/verify goldens unchanged.

### Phase 3a: one Selection

- Delete `storage/iceberg/selection.go`'s `Query`, `Window`, `streamTerms`, `StreamMatcher`, `Filter` and `hasPrefix`. `Iceberg.Scan(ctx, database, table, sel)` takes the storage selection, and `Adapter.Read` passes it through.
- Move `FileNames` (and `FileNameColumn`) onto the storage selection type. The CLI plan's Job carries `select.file_names`, so it is kept, not deleted.
- Add the shared check: given the fields a Reader serves, it returns an error wrapping `ErrSelection` that names the first field set that the Reader can't serve. Iceberg serves everything. Files serves all but `Window`. Raw serves `Scope`, `Tables` and `LogSources` with a `LogType`.
- Each Reader calls the check first in `Read`. Raw's hand-written refusals (`raw.go:344-353`) are deleted.
- `dev/dev_constructs.go` moves from `sfgiceberg.Query` to the storage type.
- **Check:** dev/verify goldens unchanged.

### Phase 3b: one Writer shape

- `storage.Writer` becomes `Accepts(schema.TableRef) bool`, `Write(context.Context, Batch) error`, `Close() ([]Output, error)`.
- Iceberg's `Adapter` collects its per-commit outputs in commit order and returns them from `Close`. Files and RINEX return what `Outputs()` returns today, and `Outputs()` is deleted.
- `rinex.ErrMultipleStreams` wraps `storage.ErrSelection`. `Conflict()` is deleted, along with its reads in `cmd/sfg/rinex.go:136`, `dev/slt1_scratch/main.go:288` and `dev/verify/verify_test.go:1053`. The CLI prints its "choose one with --type and --log-source" hint when the exit is a usage exit on a RINEX sink, and the test asserts `ExitUsage` plus the usage error instead.
- `convert.Run`:
  - records errors wrapping `ErrSelection` with `Stage: "usage"`;
  - drops both type assertions (`FileType`, `Outputs`);
  - takes `Input.Type` from `b.Source.FileType`;
  - appends `Close`'s outputs. If the run is cancelled, `Close` still runs, so outputs of commits already made are reported.
- `storage.SourceFile` gains `FileType fileid.InputFileType` with `json:"-"`. The raw Reader fills it in, and `raw.Reader.FileType` is deleted.
- **Check:** dev/verify goldens unchanged, and the RINEX multiple-streams test now asserts the usage exit. `verify_test.go:1061` checks one list of outputs, not two.

## Status (2026-12-14)

All four phases are implemented, uncommitted. After each one, the dev/verify
pass/fail set, `go test ./cmd/sfg/...`, `verify.sh local` output and
`gen_readme -check` matched the baseline. Where the code differs from the text
above:

- Phase 1: `nov770.Epochs` is unexported (it is `Parse`'s decoder), not
  deleted. The row-type uniqueness check in `iceberg.checkDef` is dropped,
  not moved. `dev_constructs` writes through `registry.Build` and the Iceberg
  Adapter, not through `raw.Reader` and `convert.Run`.
- Phase 2: `novatel.Scan` takes no new argument. It stamps INSPVA/INSSTDEV
  rows as `{fileType, LogINSPVAA/LogINSSTDEVA}`, which are NOV000's sources.
- Phase 3a: the refusal check is `Selection.Check(reader, serves ...Field)`.
- Phase 3b: the Iceberg Adapter's `Close` no longer satisfies `io.Closer`, so
  cmd/sfg closes Readers through `closeReader`, which accepts either shape.
  The RINEX usage hint is printed for any `usage` error in the Result.

## Interaction with the CLI plan

`plans/sfg-cli-task-verbs-and-jobs.md` (2026-12-10) wins where they overlap:

- **Selection.** That plan names the one selection type `storage.Query` and says it lands first. Phase 3a is that change. Use whichever name lands; this plan says "the storage selection type".
- **Catalog config.** That plan keeps loading and saving the config file in the CLI, and fixes the `ParseConfig` leak by removing the `Configured` kind and `DatabasePrefix`. The review's option to move config resolution into `storage/iceberg` is therefore **dropped**.
- **RINEX as a sink kind.** That plan's Job has `sink.kind: rinex` with `rinex export` as its verb. Folding `sfg rinex` into `NewConversion` is that plan's work, not this one's. Phase 3b only removes `Conflict()`, which the new verb would otherwise inherit.
- **Window-parsing loops in `cmd/sfg`** go with that plan's rewrite of the verbs. (The duplicate `usageError` was merged into `convert.UsageError` on 2026-12-14.)

## Out of scope

- Applying `Window` (or `Columns`) in the files and raw Readers.
- De-duplicating the repeated parse error under one input in `convert.Run` (a one-line follow-up if wanted; it changes the result JSON).
- Merging dfop00 and qcpin.
- Deleting `utils/rowutil` (shallow but harmless).
