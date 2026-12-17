# Go layers: concerns inventory (working notes)

Status: step 1 of define-layers-and-abstractions, 2026-11-23. Working notes for the rework discussion; the current contract is `src/go/ARCHITECTURE.md`. Supersedes nothing yet.

## Layers as built (2026-11-19 refactor, d07ef19)

```
edid ← catalog ← datamodels ← fileparse ← storage/{raw,files,iceberg,rinex} ← convert ← cmd/sfg
```

| Package | LOC | Imports (in-repo + heavy deps) |
|---|---|---|
| edid | 117 | none |
| catalog | 1464 | edid, iceberg-go (catalog, glue, sql, rest, io), arrow |
| datamodels | 1867 | edid, catalog, arrow, iceberg-go, gnsstools (gnss, gnsstime, observation, gnssiceberg) |
| fileparse (registry) | 262 | edid, catalog, datamodels, arrow, every format package |
| fileparse/<format> | 60–570 each | edid, datamodels, internal/{gpsa,sv3,rowutil}, gnsstools codecs; nov770 and novatel also import gnssiceberg |
| storage | 215 | edid, catalog, arrow, iceberg-go |
| storage/raw | 378 | catalog, datamodels, edid, fileparse, storage |
| storage/files | 628 | catalog, datamodels, storage, arrow (csv, parquet, ipc) |
| storage/iceberg | 491 | catalog, edid, storage, arrow |
| storage/rinex | 650 | catalog, datamodels, edid, storage, gnsstools rinex |
| convert | 1147 | catalog, datamodels, edid, fileparse, storage, storage/{files,iceberg,raw} |
| cmd/sfg | 1456 | catalog, convert, datamodels, edid, storage, storage/{files,iceberg,raw,rinex}, gnsstools rinex and crinex, arrow |

## Concerns, and where each lives today

| Concern | Lives in | Fit |
|---|---|---|
| Identity: Scope, stream EDID, LogSource | edid | clean |
| Definition types: TableDef, DatabaseDef, CatalogDef, TableRef | catalog | the types sit in the data-access package, so the spec layer imports it |
| Definitions: the table, database and log-source vars | datamodels | clean |
| Row structs (one per table) | datamodels/rows_*.go | clean |
| Rows → Arrow builders (`Build<X>`) | datamodels/rows_*.go, rows_build.go | a factory mixed into the spec package |
| gnsstools observation table definition | datamodels/gnsstools.go | does I/O (a throwaway SQLite catalog in a temp dir) inside the spec package |
| Record decoding per file format | fileparse/<format> | clean, except that epoch validation comes from gnssiceberg (a storage package) |
| Parser registry, stream check | fileparse | depends on catalog (TableRef, StreamEDIDName) and on Arrow |
| Catalog connection, Glue/SQL config | catalog | clean |
| Table lifecycle: build, evolve, load | catalog | clean |
| Replace-by-span, provenance, time-sanity check | catalog | clean |
| Reader/Writer contract, Batch, Selection | storage | clean |
| Backends: raw, files, iceberg, rinex | storage/* | clean; raw is a Reader adapter over fileparse |
| Arrow → RINEX epochs (`ToEpochs`, lock-time inference) | storage/rinex | a domain transform inside a writer |
| Pipeline run, counts, exit codes | convert/run.go, result.go | clean |
| Flag parsing into Spec/Conversion, choosing backends | convert/spec.go, convert.go | CLI concern in the service layer (deferred M1); makes convert import concrete backends |
| RINEX pipeline assembly | cmd/sfg/rinex.go | known exception (deferred M1) |
| RINEX QC (multipath, SNR, slips, gaps) | cmd/sfg/rnxqc.go (616 lines) | domain logic in the CLI, with its own RINEX parser |
| CRINEX compress/decompress | cmd/sfg/compress_rinex.go | thin, fine |

## Boundaries (where the program meets the outside world)

- **Filesystem, read:** raw files (fileparse via storage/raw), CSV/Parquet (storage/files), RINEX for QC (cmd/sfg/rnxqc.go).
- **Filesystem, write:** CSV/Parquet, RINEX, the local SQLite warehouse, and the temp catalog in datamodels/gnsstools.go.
- **Network:** Glue and S3 (catalog), reached only through storage/iceberg.
- **User:** cobra flags in cmd/sfg; the Python caller runs `sfg convert` and reads Parquet.
