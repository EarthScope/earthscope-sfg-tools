# Iceberg writer: parse results straight into tables — design

Date: 2026-11-30. Size: small change (short design).

## Intent

Close the gap between what a parser returns (`fileparse.ParseResults`) and
the live Iceberg catalog. Today every caller wires it by hand: a list of one
`writer(schema.XTable)` per table (dev script, 14 lines), then per table
`t.Build(rows, scope)` and `cat.Replace(ctx, "gnssa_l0", name, tbl)`. The
caller should hand the writer a parse result and nothing else; the writer
knows which table each row goes to and which raw files the rows came from.

## Goals

- One call writes everything a parse produced:
  `n, err := w.Write(ctx, earthscope.GNSSA_L0, scope, res)`.
- No registration step. Routing comes from the table definitions that
  already exist.
- Every commit records the raw files behind its rows (path and SHA-256),
  including when several files were merged into one `ParseResults`.

## Non-goals

- An ingest ledger (tracking which files were ingested in order to skip
  them). Provenance in the snapshot summary is enough for now.
- Parsing inside the writer (`Ingest(path)`). It can come later in a package
  above both `fileparse` and `storage/iceberg`.
- Changing how rows are replaced: `Replace` semantics (per stream, over the
  rows' time span, with the time sanity limits) stay as they are.

## Approaches

- **A. Route by row type, from the definitions (chosen).** `schema.Define`
  and `DefineExternal` record each table's Go row type and a type-erased
  builder on its `TableDef`. `ParseResults` already groups rows by Go type,
  so the writer joins the two. No list to maintain; a new table is routed
  as soon as it is declared and listed in a database.
- B. Route by log source, through `TableDef.Sources`. Dropped: a log source
  does not identify one table (`DFOP00.INTG-RPLY` feeds travel_times and
  community_standard), and product tables declare no sources.
- C. One-call ingest (`ingest.File(ctx, w, scope, path)`): parse and write.
  Deferred: it couples writing to the parsers, so it belongs in a package
  above both, built on A, if callers keep writing "parse then write".

## Design

**schema**
- `TableDef` gains `RowType reflect.Type` (the `R` of `Define[R]` /
  `DefineExternal[R]`) and an unexported type-erased builder,
  `build func(rows []any, scope fileid.Scope) (arrow.Table, error)`, which
  converts each element to `R` and calls the typed `Table[R].Build`.
- Exported entry point: `func (d TableDef) BuildAny(rows []any, scope
  fileid.Scope) (arrow.Table, error)`; an error if the definition has no
  builder (not made by `Define`/`DefineExternal`) or a row is not `R`.
- `TableDef` already holds slices and is never compared with `==`, so a
  func field changes nothing for existing code.

**fileparse.ParseResults**
- `Path string` becomes `Paths []string`: the raw files the results were
  parsed from. `NewParseResults(path, ...)` sets one; `Merge` appends
  `src.Paths` to `dst.Paths` (the merge of three NOV770 files records all
  three).
- New `func (res ParseResults) RowTypes() []reflect.Type` and
  `func (res ParseResults) RowsOf(t reflect.Type) []Row` (every log source,
  in sorted source order), so a reader that does not know `R` at compile
  time can iterate. Existing typed `Rows[R]`, `Get[R]`, `Sources[R]` stay.

**storage/iceberg**
- `func (i *Iceberg) Write(ctx, db schema.DatabaseDef, scope fileid.Scope,
  res fileparse.ParseResults) (map[string]int64, error)` returns rows
  written per table name.
  - For each row type in `res`: the table of `db` whose `RowType` is that
    type. A row type with no table in `db` is an error naming both (not a
    silent skip). Within one database a row type maps to at most one table;
    `New` checks that for every database of the definition.
  - Build with `BuildAny`, then the existing `replace`, one commit per
    table.
  - Provenance: hash each of `res.Paths` (`storage.HashFile`) once per
    `Write` and put `storage.SourceProps(...)` in every commit's summary,
    merged with the connection's `Properties`. No paths: no provenance
    keys.
  - Tables are written in the database's declaration order. A failed table
    does not stop the others; the errors are joined and returned with the
    counts of the tables that succeeded.
- The database is an argument because `gnssa_community_standard` is listed
  in both `gnssa_l0` and `gnssa_l2`: row type → table is unique per
  database, not per catalog.
- `storage/iceberg` importing `fileparse` (only its root package, which
  holds `ParseResults` and imports nothing but `fileid`) is allowed; it
  must not import the format packages or `registry`.

**Callers**
- The dev script drops `writers`, `writer` and `writeL0`; its write step is
  one `Write` per file type. `Append`/`Replace(database, table, arrow)` stay
  for callers that already hold Arrow.

## Left to the builder

- Names of the new helpers (`BuildAny`, `RowTypes`, `RowsOf`) and whether
  the per-table counts are a map or a slice.
- Whether the "one table per row type per database" check lives in
  `New` or in `earthscope.CheckDefinitions` (or both).
- The integration test: per the project's testing rule, a Go integration
  test in `dev/verify` (fixtures, local catalog), once `dev/verify` builds
  again; until then a throwaway check is fine.
