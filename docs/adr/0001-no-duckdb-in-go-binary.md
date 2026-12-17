# ADR 0001: No DuckDB in the Go binary

Status: accepted, 2026-12-14

## Context

The Go Readers handle selection fields three different ways (`plans/go-deepening-parse-select-write.md`). DuckDB was suggested as one query engine over Iceberg, Parquet and CSV. A `storage` selection would compile to one SQL `WHERE` clause and column list, and every file-based source would get time windows and column pruning for free.

## Decision

Don't link DuckDB into `sfg` or any package under `src/go`. Inside Go, selection stays an iceberg-go predicate plus each Reader's own filtering. A Reader refuses any selection field it can't serve.

## Reasons

- **cgo.** `build-go.yml` builds `sfg` with `CGO_ENABLED=0` for Linux, macOS and Windows. The local SQLite catalog uses `sqliteshim`, which falls back to pure-Go `modernc.org/sqlite`, to keep it that way. DuckDB's Go driver links libduckdb through cgo. That would mean native toolchains per OS and architecture and a much larger binary inside the Python wheel.
- **Reads only.** Writes have to stay on iceberg-go: replace-by-span (delete and append in one snapshot), the `sfg.source-*` snapshot properties, and build/evolve. Two Iceberg engines would then share one catalog.
- **Catalog coverage.** The local warehouse is an iceberg-go SQL (SQLite) catalog. DuckDB's Iceberg extension attaches REST catalogs, not that one, so local warehouses would need their own scan-by-metadata path.
- **Run-time extension downloads**, unless they are bundled. That doesn't suit offline or field use.
- **No logic removed.** The write path still needs an iceberg-go predicate for the replaced span, so a SQL compiler would be a second selection compiler, not a replacement.

The DuckDB points come from knowledge as of mid-2026. Its Iceberg support changes quickly, so check the write and catalog limits again before revisiting.

## Consequences

- Windowed reads of CSV/Parquet in Go, if ever needed, are an Arrow filter in the files Reader.
- DuckDB fits on the Python side as a consumer of what `sfg` writes. `pip install duckdb` needs no cgo, and it can read the exported Parquet or the Glue catalog directly.
- Revisit if the build drops `CGO_ENABLED=0`, or if a Go reader needs SQL over many tables at once (joins, aggregations) that iceberg-go can't do.
