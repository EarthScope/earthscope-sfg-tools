# Iceberg Writer Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `w.Write(ctx, earthscope.GNSSA_L0, scope, res)` writes everything a parser returned into the right Iceberg tables, with the raw files recorded in each commit.

**Architecture:** `schema.Define`/`DefineExternal` record each table's Go row type and a type-erased builder on `TableDef`. `fileparse.ParseResults` exposes its rows by `reflect.Type` and keeps every source path. `storage/iceberg` matches the two per database and reuses the existing `replace`.

**Tech Stack:** Go 1.24+, apache/iceberg-go, arrow-go v18. All paths below are relative to `src/go/`.

**Spec:** `docs/superpowers/specs/2026-11-30-iceberg-writer-design.md`

## Global Constraints

- No commits: never run `git commit` (the user commits). No commit steps below.
- No unit tests in this repo's Go plans. Verification is `go build`/`go vet` plus a throwaway check program under `dev/tmp*/` that is deleted after it passes. The lasting test is a `dev/verify` integration test, which waits until `dev/verify` builds again (out of scope here).
- Never write to production Glue. Checks use a local catalog (`t.TempDir()` or `os.MkdirTemp`), or the dev script's local `icebergRoot`.
- `storage/iceberg` may import `pkg/fileparse` (root package only), never the format packages or `pkg/fileparse/registry`.
- `Replace` semantics (per stream, over the rows' time span, 1980 / now+24 h limits) do not change.
- `pkg/storage/raw` is already broken; leave it. Build/vet with `$(go list ./pkg/... | grep -v storage/raw)`.

## Review Focus

1. A row type in `res` that the target database has no table for (DFOP00 results, which hold `CommunityStandard`, `TWTT` and `INSPVA`, written to `GNSSA_L1`): `Write` returns an error naming the type and database, and still writes the row types that do have tables. Task 3, check (c).
2. A raw file that is gone or unreadable when `Write` hashes it: `Write` fails before any commit; nothing is half-written without provenance. Task 3, check (d).
3. A `ParseResults` with no rows (the NOV000 fixture, all of whose records predate a time fix): `Write` returns an empty count map, nil error, and makes no commit. Task 3, check (e).
4. The same file merged twice, or a `ParseResults` with no paths: paths are recorded once each; no paths means no `sfg.source-*` summary keys. Task 2, check (b), and Task 3, check (f).
5. `gnss_observations` (`DefineExternal`, its own builder) goes through `BuildAny` like the others: a NOV770 `Write` produces the same row count as `schema.GNSSObsTable.Build` on the same rows. Task 3, check (a).

---

### Task 1: Row type and type-erased builder on `TableDef`

**Files:**
- Modify: `pkg/schema/schema.go` (`TableDef`)
- Modify: `pkg/schema/define.go` (`Define`, `DefineExternal`)

**Interfaces:**
- Produces:
  - `TableDef.RowType reflect.Type`: the `R` of `Define[R]` / `DefineExternal[R]`; nil for a `TableDef` built by hand.
  - unexported field `TableDef.build func(rows []any, scope fileid.Scope) (arrow.Table, error)`
  - `func (d TableDef) BuildAny(rows []any, scope fileid.Scope) (arrow.Table, error)`: errors if `d.build` is nil (`"<name>: no row type; define it with schema.Define"`) or if a row is not `RowType` (`"<name>: row <i> is <type>, want <RowType>"`). Otherwise it converts to `[]R` and calls `Table[R].Build`.

- [ ] **Step 1: Add the two fields and `BuildAny`.** `Define` and `DefineExternal` set `def.RowType = reflect.TypeFor[R]()` and `def.build` to a closure that converts each `any` to `R` (with an index-bearing error on mismatch) and calls the `Table[R]` being returned. Set the closure after `def` is final; it captures the `Table[R]` value. Doc comments: `RowType` and `BuildAny` say they are how a caller holding rows of unknown static type (`fileparse.ParseResults`) builds a table.

- [ ] **Step 2: Verify.** Run: `go build $(go list ./pkg/... | grep -v storage/raw) && go vet ./pkg/schema/ && go run ./dev/gen_readme -check`. Expected: no output from build/vet; gen_readme exits 0, which means every `Define` still runs at init.

- [ ] **Step 3: Throwaway check.** In `dev/tmpschema/main.go` (package main): build 3 `schema.INSPVA` rows (LogSource `fileid.NOV000INSPVAA`, distinct times) for scope `{n,S,c}` with both `schema.INSPVATable.Build(rows, scope)` and `schema.INSPVATable.Def().BuildAny([]any{rows[0], rows[1], rows[2]}, scope)`. Assert equal `NumRows()` (3) and equal schemas. Assert `Def().RowType == reflect.TypeFor[schema.INSPVA]()` and `schema.GNSSObsTable.Def().RowType == reflect.TypeFor[schema.GNSSObs]()`. Assert `BuildAny([]any{schema.TWTT{}}, scope)` errors and the message contains `"want schema.INSPVA"`. Assert `schema.TableDef{Name: "x"}.BuildAny(nil, scope)` errors. Run `go run ./dev/tmpschema`; expected output `ok`. Then `rm -r dev/tmpschema`.

### Task 2: `ParseResults` by row type, with every source path

**Files:**
- Modify: `pkg/fileparse/parsed.go`

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces:
  - `ParseResults.Paths []string` replaces `Path string`. `NewParseResults(path, fileType)` keeps its signature and sets `Paths: []string{path}` (nil when `path == ""`).
  - `Merge(dst, src)` appends those of `src.Paths` not already in `dst.Paths`, in order. The doc comment no longer says dst's Path is kept.
  - `func (res ParseResults) RowTypes() []reflect.Type`: the row types present, sorted by `Type.String()`.
  - `func (res ParseResults) RowsOf(t reflect.Type) []Row`: every row of type `t`, across log sources in `sortedSources` order, each source's rows in insertion order; nil when absent.

- [ ] **Step 1: Make the changes above.** The typed `Rows[R]`, `Get[R]`, `Sources[R]`, `AddAll`, `Add` and `GetRows` are unchanged.

- [ ] **Step 2: Fix callers of `.Path`.** Run `grep -rn '\.Path\b' --include='*.go' pkg dev | grep -i parse`. Expected: no use of `ParseResults.Path` outside `parsed.go`. The dev script's own prototype `ParseResults` type is unrelated, so leave it. Then `go build $(go list ./pkg/... | grep -v storage/raw) && go vet ./pkg/fileparse/... ./dev/`. Expected: clean.

- [ ] **Step 3: Throwaway check.** In `dev/tmpparsed/main.go`:
  (a) `nov770.Parse` on `../../tests/data/test_20260331_174553_00030_NOV770.raw` gives `Paths` of length 1, `RowTypes()` = `[schema.GNSSObs]`, and `len(RowsOf(GNSSObs type)) == len(fileparse.Rows[schema.GNSSObs](res, fileid.AllLogSources))`.
  (b) `Merge` that result into an empty `ParseResults` twice, plus a DFOP00 parse of `../../tests/data/test_gcc1_20250822_DFOP00.raw`. `Paths` has exactly 2 entries (NOV770 then DFOP00), and `RowTypes()` lists `CommunityStandard`, `GNSSObs`, `INSPVA`, `TWTT` in `String()` order.
  Run `go run ./dev/tmpparsed`; expected `ok`. Then `rm -r dev/tmpparsed`.

### Task 3: `Iceberg.Write`

**Files:**
- Create: `pkg/storage/iceberg/write.go`
- Modify: `pkg/storage/iceberg/iceberg.go` (`New`: per-database row-type uniqueness check; package doc mentions `Write`)
- Modify: `pkg/storage/iceberg/table.go` (`LiveTable.Snapshot`)

**Interfaces:**
- Consumes: `TableDef.RowType`, `TableDef.BuildAny` (Task 1); `ParseResults.RowTypes`, `RowsOf`, `Paths` (Task 2); existing `(*LiveTable).replace(ctx, arrow.Table, iceberg.Properties) (int64, error)`, `storage.HashFile`, `storage.SourceProps`.
- Produces:
  - `func (i *Iceberg) Write(ctx context.Context, db schema.DatabaseDef, scope fileid.Scope, res fileparse.ParseResults) (map[string]int64, error)`, returning rows written by table name.
  - `func (t *LiveTable) Snapshot() (id int64, summary map[string]string, ok bool)`: the table's current snapshot as of the connection's last read or commit (ok false when it has none). The summary map is a copy.

- [ ] **Step 0: Add `LiveTable.Snapshot`** in `table.go`, next to `Def` and `Location`. It reads `t.tbl.CurrentSnapshot()` and copies `Summary.Properties`.

- [ ] **Step 1: Uniqueness check in `New`.** Before opening the catalog, for every database of `def`, two tables with the same non-nil `RowType` are an error: `"database <db>: tables <a> and <b> both have row type <T>"`. Put it in `checkDef`.

- [ ] **Step 2: Implement `Write`** in this order:
  0. If `len(res.RowTypes()) == 0`, return an empty map and nil: no hashing, no commit.
  1. Hash every `res.Paths` with `storage.HashFile`. Any error is returned immediately, wrapped with the path, before any commit.
  2. Build props: the connection's `Properties`, plus `storage.SourceProps(sources...)` when there are sources.
  3. Resolve each `res.RowTypes()` to the table of `db` whose `Def().RowType` matches. Use `i.tables` keyed by `{db.Name, def.Name}`; a declared-but-absent table gives the existing `ErrNotInCatalog` error. A type with no table in `db` is an error `"<T>: no table in database <db>"`, collected without stopping.
  4. For the resolved tables, in `db.Tables` declaration order: `BuildAny(rowsAsAny, scope)`, then `replace(ctx, tbl, props)`, then `Release`. Record `counts[name] = n`, and collect errors without stopping.
  5. Return `counts, errors.Join(errs...)`.
  
  Doc comment: one commit per table; the database is an argument because a row type maps to one table per database, not per catalog (`gnssa_community_standard` is in L0 and L2); provenance comes from `res.Paths`.

- [ ] **Step 3: Verify.** Run: `go build $(go list ./pkg/... | grep -v storage/raw) && go vet ./pkg/storage/iceberg/`, then `go list -deps ./pkg/storage/iceberg | grep 'fileparse/'`. Expected: build/vet clean, and the deps grep prints nothing (only the root `fileparse` package, no format packages or registry).

- [ ] **Step 4: Throwaway check.** In `dev/tmpwrite/main.go`, open a local catalog in `os.MkdirTemp` with `iceberg.NewLocal(ctx, dir, earthscope.SFG, iceberg.Create())`, scope `{verify, VRFY, 2026_A_0001}`:
  (a) NOV770 fixture parse → `Write(ctx, earthscope.GNSSA_L0, scope, res)` returns `{"gnss_observations": n}` with `n == schema.GNSSObsTable.Build(rows, scope).NumRows()`. `Tables()["gnssa_l0"]["gnss_observations"].Snapshot()` returns a summary with `sfg.source-file` equal to the fixture path and a 64-hex `sfg.source-sha256`.
  (b) Write the same result again: the row count in the table (`Scan` with `Query{Scope: scope}`) is unchanged.
  (c) DFOP00 fixture parse → `Write` to `earthscope.GNSSA_L1` returns a non-nil error mentioning `gnssa_l1` and `schema.TWTT`. Writing it to `GNSSA_L0` returns counts for `travel_times`, `inspva` and `gnssa_community_standard` and a nil error.
  (d) The NOV770 result with `Paths` replaced by a missing file: `Write` errors, and the `gnss_observations` `Snapshot()` id is the same before and after.
  (e) NOV000 fixture parse (no rows): `Write` returns an empty map and nil.
  (f) NOV770 and DFOP00 results merged into one: one `Write` to `GNSSA_L0`; the `gnss_observations` `Snapshot()` summary has `sfg.source-files` (a JSON array) listing both fixture paths.
  Run `go run ./dev/tmpwrite`; expected `ok`. Then `rm -r dev/tmpwrite`.

### Task 4: Dev script uses `Write`

**Files:**
- Modify: `dev/dev_constructs.go`

**Interfaces:**
- Consumes: `(*Iceberg).Write` (Task 3).

- [ ] **Step 1: Replace the write step.** Delete `writeL0`, `writer` and `writers`. In `main`'s per-file-type loop, after the summaries, call `counts, err := icebergCatalog.Write(ctx, earthscope.GNSSA_L0, scope, res)`. Log the error with the file type, and print one `wrote gnssa_l0.<table> <n> rows` line per entry of `counts`, sorted by table name. Keep `summaries`, `scanAll`, `exportRINEX` and `exportTable`.

- [ ] **Step 2: Verify.** Run: `go vet ./dev/ && go run ./dev/ -n 1 -campaign 2025_A_1126 2>&1 | grep -cE '^\s+wrote '`. Expected: `16`, the same count the script printed before this change. Also check: `go run ./dev/ -n 1 -campaign 2025_A_1126 2>&1 | grep -E 'no table|rror'` prints nothing except NovAtel decoder warnings.
