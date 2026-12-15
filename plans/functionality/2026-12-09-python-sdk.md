# Functionality Spec: Python SDK over the `sfg` binary

**Date**: 2026-12-09, revised 2026-12-10 to match the new CLI shape
**Status**: Draft
**Scope**: A typed Python client that drives the bundled Go `sfg` binary. Each SDK method sends one complete Job to `sfg run -f -` and gets back a Result. `parse` and `export` also get an Arrow stream. Every call logs the equivalent `sfg` command line, so a human can read it and re-run it. The SDK replaces every Python→Go call site, every Python parser of raw files, and the Python copies of the table schemas. Python may write products to Iceberg, through the SDK.

## Status (2026-12-14): v0 on today's CLI

`earthscope_sfg_tools.sfg` exists, built on the commands that exist now rather than on `sfg run`. It keeps this spec's method names, errors and Result so that moving it onto `sfg run -f -` later changes no caller.

| Method | Runs today |
|---|---|
| `parse`, `parse_files`, `rinex_qc_rows` | `sfg parse`: `--stdout` for one table, `--out-dir` otherwise |
| `ingest`, `write` | `sfg ingest`; `write` sends one Arrow stream to `--stdin` |
| `export`, `export_files` | `sfg export`: `--stdout` for one table, `--out-dir` otherwise |
| `rinex_export` | `sfg rinex export`, into a temp directory, then moved to `out_dir` |
| `rinex_qc` | `sfg rinex qc` (text report beside each file) |
| `convert` | `sfg convert --to-crinex|--to-rinex` |

Deviations, each removed when the Go side of the CLI plan lands:

- **`Sfg.run(job)` takes a mapping (2026-12-15)**, the Job as `Result.job` holds it; there are no pydantic Job models, the other methods still call the verbs, and `Result` (schema 3) has `job` and `inferred` in place of `source`, `sink`, `scope` and `selection`. No `Catalog.from_config` or `SfgVersionError`. `Catalog(config, name=None)` names a catalog of an SFG configuration file (2026-12-15: `warehouse` and `database_prefix` are gone with the CLI's flags); `Catalog.local(dir)` writes `dir/sfg.yaml` for a local warehouse. The SDK drops `$SFG_CONFIG` from the child's environment. `ingest`, `export`, `export_files` and `rinex_export` take `database` (default `gnssa_l0`; `write` defaults to `gnssa_l2`), the name the catalog gives it, and tables are bare names.
- **One `log_source`, not a list.** It is `FILE_TYPE.NAME` on every method (2026-12-15). `export`'s `file_type` and `rinex_export`'s `file_type` are gone: a file type alone is a `log_source` for `export`, and `rinex_export` tells the type from the file names or the log source. `ingest`'s and `write`'s `source_stream` is `log_source`. `file_types` is optional on `parse`.
- **`convert(paths, *, to, gz, out_dir, file_prefix)`** (2026-12-15) has no output path: each output keeps its input's name with the extension swapped. `parse_files`, `export_files` and `rinex_export` take `file_prefix`.
- **Result (2026-12-15).** `Result` mirrors Result schema 2: `command` (the long-form command line, replacing the SDK's own `argv`/`command_line`), `status`, `exit_code`, `elapsed_ms`; `ok` is a property (`status == "ok"`). `rinex_export`, `rinex_qc` and `convert` return the Result `sfg` wrote instead of one the SDK built.
- **Zero-row tables.** `parse(table=...)` and `export(table=...)` read one Arrow stream (`parse --stdout`, `export --stdout`), which carries the schema without rows. The dict forms (`tables=`) still read files, and the files sink writes none for a table without rows (the Result lists it with `rows` 0 and no path), so such a table is left out.
- **`rinex_export` and `rinex_qc` (2026-12-15).** `rinex_export` takes `start`/`end`, `compression` (`none|crx|crx.gz|gz`) and `qc: QcOptions | None` as keywords beside `settings`, `modulo_ms` and `day`; there is no `RinexOptions`. `QcOptions(output, report_format, table_format, database)` names the Level 1 database of the client's own catalog (`database`) instead of carrying a `Catalog`. `Result.qc` holds the full reports as dicts.
- **`parse` and `export` always raise `SfgPartialError` on a partial run**: they return tables, not a Result.
- **Removed as specified:** `utils/go_runner.py`, `utils/go_utils.py`, `utils/system_utils.py`, `novatel_level0_operations.py`, `novatel_to_rinex_operations.py`, the Go-calling functions of `novatel_ascii_operations.py` (ASCII NovAtel input has no `sfg rinex` path; QCPIN is read directly), `rinex_tools/crinex.py` and `quality_control.py`, and their tests. `RinexMetadata` moved to `sfg.models`. Not yet removed: the Python parsers of SV3 and CTD, `datamodels/iceberg/schemas`, and `tiledb_integration` (its `go_binaries` import fails now that `go_utils` is gone; TileDB is retired).
- **Packaging:** each wheel is built for one platform and carries that platform's `sfg` at `earthscope_sfg_tools/bin/sfg` (`scripts/build_wheels.sh`, `hatch_build.py`). A source checkout uses `src/go/build/sfg_<os>_<arch>`.

Tests: `tests/test_sfg.py` (scenarios 1, 2, 5 in part, 6, 7, 11 of the list below, plus `write`), against the real binary and local warehouses only.

## Context and dependencies

- **Go contract (blocking).** The SDK depends on the CLI in [`plans/sfg-cli-task-verbs-and-jobs.md`](../sfg-cli-task-verbs-and-jobs.md), as revised on 2026-12-10:
  - `sfg run -f -`, `sfg schema job|result`, `--strict` and `--result PATH`
  - the `arrow` sink
  - exit codes 0 ok · 1 fatal · 2 usage · 3 partial
  - the catalog config file and `sfg catalog show --json`
  - `Result.command`

  None of this exists yet, and `cmd/sfg` doesn't build right now (it imports the deleted `pkg/convert` and `pkg/edid`).
- **The engine stays a subprocess.** We rejected cgo `c-shared`, gopy and a gRPC/Flight server for v1. The wheel already bundles `sfg_{os}_{arch}` (`hatch_build.py`).
- **Many current call sites are already broken.** `nova2rnx`, `nov0002rnx` and `novb2rnx` (in `novatel_to_rinex_operations.py` and `novatel_ascii_operations.py`) are no longer Go subcommands. `novatel_tools/go_binaries.py` survives only as a `.pyc`.

## Design choices

The CLI puts human readability first and allows redundancy. These are the SDK decisions that follow from that, each with the options weighed.

### 1. How the SDK calls the binary: job document or verbs

- **A. `sfg run -f -` with a JSON Job** (the 2026-12-09 choice).
  - **For:** the input is typed, and `sfg schema job` checks it. The catalog travels inline, so no config file is needed. A usage error names the Job key at fault.
  - **Against:** the SDK's calls are JSON blobs, which a human reading the logs can't paste into a terminal.
- **B. The SDK calls the verbs with flags** (`sfg ingest --catalog ... --scope ...`).
  - **For:** there is one surface, every call can be copied into a terminal, and SDK methods map one-to-one onto verbs.
  - **Against:**
    - Argv has no schema, so the flag contract can only be checked by parsing `--help`.
    - An inline catalog would need either a temporary config file or a dozen extra `--catalog-*` flags.
    - Quoting lists and times in argv gets fiddly.
- **C. A, plus a readable echo.** Go renders every Job as the verb command that would produce it and returns it in `Result.command`. The SDK logs that line at INFO before the run, through `sfg plan --command`, and again from the Result after.

**Chosen: C.** The SDK keeps the typed contract. Humans get a command they can read and re-run, and the CLI being redundant (Job and verbs side by side) is what makes that possible. The cost is a Job → argv renderer in Go, the inverse of the resolver. The integration test that compares verbs with `run` keeps the two in step.

### 2. Catalogs: inline only, or the config file as well

- **A. Inline only** (the 2026-12-09 choice). The caller builds a `Catalog` model by hand. This is explicit, but a notebook user then retypes what is already in their catalog config file.
- **B. Python reads the config file itself.** It works, but there would be two parsers of one file, which will drift.
- **C. Go resolves the entry, Python keeps the result.** `Catalog.from_config("dev-glue", "dev_gnssa_l0", config=PATH)` runs `sfg catalog show dev-glue:dev_gnssa_l0 --json --config PATH`. It returns the same inline block a Job carries.

**Chosen: C, and A stays.** There is one parser, in Go. The Job still carries the inline block, so `run` stays self-contained. Humans and the SDK name catalogs the same way. The config path is always explicit, because the SDK never reads `$SFG_CONFIG`; this matches `--strict`.

### 3. Reading Iceberg: pyiceberg or `sfg export`

- **A. pyiceberg in Python** (`Level0Reader`, the 2026-12-09 choice).
  - **For:** there is no subprocess, and the scan is lazy.
  - **Against:** Python needs the table's time column and `stream_edid` rules without Go's `TableDef`. Both were open questions, and the `stream_edid()` helper duplicates Go's `fileid`.
- **B. `sfg export --stdout`** (iceberg → arrow).
  - **For:** Go applies the scope, stream and window, exactly as the CLI does. The time column and the EDID rules stay in Go, and both open questions go away.
  - **Against:** a subprocess per read, and no lazy scan.

**Chosen: B as the default, A kept.** `Sfg.export` is the way to read a table. `Level0Reader` stays as a thin pyiceberg reader for ad-hoc, lazy work, and takes `namespace` and `time_column` explicitly rather than guessing. This is redundant on purpose: one path is checked against the CLI, the other is quick to explore with.

### 4. Parallelism: Python fan-out or Go workers

- **A. One `sfg` process per file, then `pa.concat_tables`** (the 2026-12-09 choice). This adds process spawning, concatenation code, and a test that `workers=4` equals `workers=1`.
- **B. One process, with Go's `exec.workers`.** Go already parses files in parallel and streams them in file order.

**Chosen: B.** `workers=` on an SDK method maps to `exec.workers` (the CLI's `--workers`), and the fan-out code is dropped.

### 5. Several tables from one parse

The `arrow` sink sends one table per stream, and NOV000 feeds three.

- **A. One process per table.** Simple, but each file is parsed once per table.
- **B. Concatenated IPC streams.** Plain pyarrow readers see only the first one, and the format becomes a contract to version.
- **C. One table → the arrow stream. Several → the files sink** (Parquet in a temp directory), read back into a dict of tables.

**Chosen: C.** `parse(..., table="inspva")` returns a `pa.Table`. `parse(..., tables=[...])` returns `dict[str, pa.Table]`. The temp directory is the price of parsing each file once.

### 6. SDK method names

- **A. Names by task** (`qc`, `crinex`, the 2026-12-09 choice).
- **B. Names that mirror the CLI verbs:** `ingest`, `parse`, `export`, `rinex_export`, `rinex_qc`, `convert`.

**Chosen: B.** A reader who knows `sfg rinex qc` finds `Sfg.rinex_qc`, and `Result.command` reads as the same verb.

### 7. Python-computed products into Iceberg

GARPOS shot data and other Level 1/2 products are computed in Python, and they belong in the catalog.

- **A. Python writes them with pyiceberg.**
  - **For:** there's no subprocess and no new Go input.
  - **Against:** Python then needs its own schemas, which is the `TableDef` copy this plan deletes. It also needs its own replace-by-span, stream EDIDs and table creation. Two writers drift.
- **B. Python sends an Arrow table to `sfg ingest --stdin`.** Go checks the stream's schema against the declared table and writes it with the same replace-by-span as every other ingest.
  - **For:** one writer, one set of schemas.
  - **Against:** one more Go input (Arrow on stdin, one table per call).

**Chosen: B.** Python does write Iceberg, which the "no Python writes Iceberg" rule ruled out, but it does so through the one Go writer. `Sfg.write` is that path.

## Input / Output

### Inputs

| Name | Type | Source | Required | Notes |
|------|------|--------|----------|-------|
| `binary` | `Path \| None` | caller | no | Defaults to the bundled `sfg_{os}_{arch}` (lookup order of `find_binary`: wheel, source tree, `PATH`) |
| `catalog` | `Catalog` (`type: local\|glue\|rest\|sql`, `uri`, `warehouse`, `region`, `catalog_id`, `properties`, `database`, `schema`, `location`) | caller, built inline or by `Catalog.from_config(cat, db, config=PATH)` | for ingest, export and RINEX from the catalog | Matches the Job's inline catalog block. The SDK never reads `$SFG_CONFIG` and always runs with `--strict` |
| `paths` | `Sequence[str \| Path]` | caller | for raw and RINEX sources | Files only. The SDK expands nothing: globs and directories are the caller's job |
| `scope` | `Scope(network, station, campaign)` | caller | yes | Moves here from `datamodels/iceberg/schemas` |
| `file_types` | `Sequence[str] \| None` | caller | no | `None` means every file type the registry recognises |
| `table` / `tables` | `str` / `Sequence[str]` | caller | `parse`, `export` | `table` gives one Arrow stream; `tables` gives a dict via Parquet |
| `log_sources` | `Sequence[str] \| None` | caller | no | `FT.LOG`, e.g. `NOV770.RANGECMP5B_1`; the CLI's `--log-source`. `None` means all |
| `start` / `end` | `datetime \| date \| None` | caller | no | `[start, end)`; the CLI's `--start` / `--end` |
| `rinex` | `RinexOptions` (settings, modulo_ms, day, compression `none\|crx\|crx.gz\|gz`, qc: `QcOptions \| None`) | caller | `rinex_export` only | Mirrors the Job's `sink.rinex` |
| `qc` | `QcOptions` (output: any of `report`, `table`, `catalog`; report_format `json\|text`; table_format `parquet\|csv\|arrow`; catalog: `Catalog \| None`) | caller | `rinex_qc`, or inside `RinexOptions` | Mirrors the Job's `sink.qc`. The default is `report`. `catalog` needs `QcOptions.catalog`, pointing at a `gnssa_l1` database |
| `out_dir` | `Path` | caller | when writing files | The CLI's `--out-dir`. Files land directly in it, with standard names |
| `file_prefix` | `str \| None` | caller | no | The CLI's `--file-prefix`: `A–Z a–z 0–9 . -`, joined to the standard name with `_`. `None` gives bare standard names |
| `workers` | `int \| None` | caller | no | The Job's `exec.workers`. `None` means one per CPU |
| `job` | `Job` | caller | `run` only | A complete hand-built Job: the escape hatch for any allowed pair |

### Outputs

| Name | Type | Destination | Notes |
|------|------|-------------|-------|
| `Result` | pydantic model: `status ok\|partial\|failed`, `exit_code`, `command`, `job`, `inputs {read, skipped, failed[{path, error}]}`, `outputs[]`, `qc`, `elapsed_ms`; property `ok` | return value | Read from a temporary `--result PATH` file, never from stdout |
| Table data | `pa.Table`, or `dict[str, pa.Table]` | return value of `parse` and `export` | One table: `pa.ipc.open_stream(proc.stdout).read_all()`. Several: Parquet from a temp directory. A zero-row result still has the full schema. Always whole tables (no batch iterator in v1) |
| Command line | `str` | `logging.getLogger("earthscope_sfg_tools.sfg")` at INFO | `Result.command`, e.g. `sfg ingest --catalog dev-glue --database dev_gnssa_l0 --scope ... FILE...` |
| Go logs | Python `logging` records | same logger | stderr is forwarded **line by line while the run is going**, at each line's logrus `level=` |
| Files | Table files, RINEX, CRINEX, QC reports | `out_dir` | Named `[<file_prefix>_]<standard suffix>`, as in the CLI plan's Output file names. The SDK never builds or parses names: it takes paths from `Result.outputs` |

### Error Conditions

| Condition | Behavior | Caller Responsibility |
|-----------|----------|-----------------------|
| Binary not found | `BinaryNotFoundError` from `Sfg()` | Install the wheel with the binary, or pass `binary=` |
| Exit 2 (usage: missing key, disallowed pair, an inference under strict) | `SfgUsageError(message, result)`. The message names the Job key path and includes `command` | Fix the Job. This always means an SDK or Job bug, never bad data |
| Unknown catalog or database in `Catalog.from_config` | `SfgUsageError` from `sfg catalog show` | Fix the name, or the config file |
| Exit 1 (fatal) | `SfgError(message, result \| None)`, with the stderr tail attached | Investigate. Ingest can be retried, because it replaces by span |
| Exit 3 (partial: some inputs failed) | Return the `Result` with `ok == False` and per-file `inputs.failed`. With `strict=True` on the call, raise `SfgPartialError(result)` instead | Check `result.ok` |
| Arrow stream truncated or undecodable (Go died mid-stream) | `SfgError`. A partial table is never returned | Retry |
| `Result.apiVersion` is not `sfg/v1` | `SfgVersionError` | The binary and the SDK are out of step: reinstall |
| `KeyboardInterrupt` | Send SIGINT to `sfg`, wait up to 10 s, then SIGKILL, then re-raise | Re-run. Ingest is idempotent |

## Performance

| Constraint | Target | Rationale |
|------------|--------|-----------|
| Data path | One table: an Arrow IPC stream over a pipe, with no temp files. Several tables: one Parquet temp directory | Each file is parsed once either way |
| Memory | Each call returns whole tables | Chosen for simplicity. A campaign-sized `gnss_observations` needs that much RAM; split by file or log source if it doesn't fit |
| Parallelism | One `sfg` process per call; `workers=` sets Go's `exec.workers` | Go already parses in parallel. Ingest stays one process, so there are no concurrent Iceberg commits |
| Ingest idempotency | Re-running the same ingest leaves the same rows | Comes from the Go side (replace by span) |
| Timeout | None in v1 | Not requested. Ctrl-C covers interactive use |

## API Surface

### Public Interface

Package: `earthscope_sfg_tools.sfg`.

- `Sfg(catalog: Catalog | None = None, *, binary: Path | None = None)`: holds the configuration and finds the binary at construction.
- `Catalog.from_config(catalog: str, database: str, *, config: Path, binary: Path | None = None) -> Catalog`: the resolved entry, from `sfg catalog show --json`.
- `Sfg.run(job: Job, *, strict: bool = False) -> Result`: runs any complete Job (`sfg run -f - --strict --result TMP`). Every method below goes through it.
- `Sfg.ingest(paths, scope, *, file_types=None, log_sources=None, workers=None, strict=False) -> Result`: raw → iceberg; needs `catalog`. Replaces `_run_level0`'s ingest path.
- `Sfg.parse(paths, scope, *, table=None, tables=None, file_types=None, log_sources=None, workers=None) -> pa.Table | dict[str, pa.Table]`: raw → arrow, or raw → files for several tables. It replaces:
  - `nov000_to_level0` and `nov770_to_gnss_observations`
  - the SV3 (DFOP00/QCPIN) parsers
  - the sound-speed (CTD) parsers
- `Sfg.export(scope, *, table=None, tables=None, log_sources=None, start=None, end=None, columns=None) -> pa.Table | dict[str, pa.Table]`: iceberg → arrow; needs `catalog`. The default way to read a table.
- `Sfg.export_files(scope, out_dir, *, tables, format="parquet", file_prefix=None, log_sources=None, start=None, end=None, columns=None) -> Result`: iceberg → files, with standard names. `Sfg.parse_files(paths, scope, out_dir, *, tables, format="parquet", file_prefix=None, ...)` does the same from raw files.
- `Sfg.rinex_export(scope, options: RinexOptions, out_dir, *, file_prefix=None, paths=None, log_sources=None, start=None, end=None, strict=False) -> Result`: from raw files when `paths` is given, otherwise from the catalog. Replaces `novatel_binary_2rinex`, `novatel_ascii_2rinex` and `qcpin_to_rinex`.
- `Sfg.rinex_qc(paths, out_dir=None, *, qc=QcOptions(), scope=None, log_source=None, file_prefix=None) -> Result`: rinex → qc. Writes the full reports (`.qc.json` or `.qc.txt`), a `rinex_qc` table file, or both. The full reports are always in `Result.qc`. It can also write rows into the catalog's `rinex_qc` table (`gnssa_l1`), replacing each file's rows on a re-check. `scope` and `log_source` are required when `qc.output` includes `table` or `catalog`. Replaces `rnxqc`.
- `Sfg.rinex_qc_rows(paths, scope, log_source) -> pa.Table`: the checks as `rinex_qc` rows, read from the Arrow stream, with the same schema as the catalog's `rinex_qc` table.
- `Sfg.convert(paths, out_dir, *, to: "rinex" | "crinex", gz=False, file_prefix=None) -> Result`: rinex → rinex. Replaces `crinex_compress` and `crinex_decompress`.
- `Sfg.write(data: pa.Table, table, scope, log_source, *, strict=False) -> Result`: arrow → iceberg through `sfg ingest --stdin`; needs `catalog`. For products computed in Python, such as `garpos` into `gnssa_l2`. Go rejects a table whose schema differs from the declared one, or a database whose schema doesn't declare the table, with `SfgUsageError`. A second write of the same stream and span replaces the first.
- **PRIDE outputs** go through the existing methods: `Sfg.ingest(kin_paths, scope, file_types=["PRIDE"], log_sources=["NOV770.RANGECMP5B"])` into a `gnssa_l1` database, or `Sfg.parse(..., table="gnss_antenna_positions_ppp")`. `log_sources` names the observation stream PRIDE processed, and is required.
- Models, written by hand in pydantic and matching the Go Job/Result field for field: `Job`, `Source`, `Select`, `Sink`, `Catalog`, `RinexOptions`, `QcOptions`, `Scope`, `Result`.
- Errors: `SfgError`, with the subclasses `SfgUsageError`, `SfgPartialError`, `SfgVersionError` and `BinaryNotFoundError`.

### Internal (hidden)

- Spawning the process, writing the Job to stdin, the temporary result file and Parquet directory, reading the Arrow stream on stdout while a thread forwards stderr, logging `command`, mapping exit codes, and the Ctrl-C handling.
- Binary discovery (moved from `utils/go_utils.find_binary`).
- logrus level mapping (kept from `_forward_logrus`). Error-string sniffing (`WARNINGS_DICT`, `raise_exception`) is **dropped**: errors come from exit codes and the Result.

### Callers

- Python pipelines and notebooks, and `catalog/` (posfilter, cli).
- `earthscope-sfg-workflows`, later: moving it is a follow-up in the Go plan.

### Removed

Everything is replaced, with no compatibility wrappers:

- `utils/go_runner.py` (`GoBinaryRunner`, `SubprocessRunner`)
- `utils/go_utils.py`: its log scraping is deleted, and `find_binary` moves into the SDK
- `novatel_tools/novatel_level0_operations.py`, `novatel_to_rinex_operations.py` and `novatel_ascii_operations.py`: the functions that call Go
- `rinex_tools/crinex.py` and `rinex_tools/quality_control.py`
- `sonardyne_tools/sv3_level0_operations.py` and `seafloor_site_tools/soundspeed_level0_operations.py`: Python parsers that duplicate the Go `dfop00`/`qcpin`/`ctd` parsers. DFOP00 attitude and antenna positions are now parsed in Go too (the CLI plan's Parser changes).
- The raw-file parsing in `sonardyne_tools/sv3_operations.py` and `sv3_qc_operations.py` (`parse_jsonl_lines`, `parse_dfop00_lines`, `dfop00_to_sfgdstf_seafloor_acoustic_data`, `parse_qcjson_dict`). The GNSS-A data comes from Go's `travel_times` and `gnssa_community_standard` (DFOP00), and from `travel_times`, `gnss_antenna_positions` and `attitude_ahrs` (QCPIN). **Pairing and GARPOS shot-data building stay** (`SV3PairingRules`, `pair_events`, `build_shotdata`, `batch_qc_by_day`): they now take the tables from `Sfg.parse` or `Sfg.export`, and can store their result with `Sfg.write`.
- The CTD and Seabird parsing in `seafloor_site_tools/soundspeed_operations.py` (`parse_seabird_lines`, `seabird_to_soundvelocity`, `ctd_to_svp_v1`, `ctd_to_svp_v2`) is replaced by `Sfg.parse(table="sound_speed")`. `interpolate_svp` stays.
- **`datamodels/iceberg/schemas/`** (`TableDef`, `LEVEL0_TABLES`, the derived tables, `conform_arrow`, `to_arrow`) and `datamodels/iceberg/parsers/`. Python still writes products (through `Sfg.write`), but Go checks them against its declarations, so Python needs no copy. Table schemas come from Go, through the Arrow stream or `Sfg.export`.
- `catalog/reader.py`:
  - **`Level0Reader` is kept** as the lazy pyiceberg path, but no longer uses `TableDef`. It takes `namespace` and `time_column` explicitly, and filters scope by a `stream_edid` prefix (every table is stream_edid-only).
  - **The `stream_edid()` helper is dropped**, along with the open questions about the time column and EDIDs, because `Sfg.export` is the checked path.
- Tests:
  - `tests/test_go_log_parsing.py` and `tests/test_iceberg_schemas.py`
  - the mocked-wrapper parts of `test_nov000_to_rinex.py` and `test_nov770_dual_antenna.py`
  - the old `workers=4`-equals-`workers=1` fan-out test
- `tiledb_integration/` is not part of this work: it goes with the TileDB retirement.

## Testability

### Key Scenarios

Integration tests run against the real binary, built in CI, and are skipped when it is absent. They use a local SQLite Iceberg catalog in `tmp_path`, set up through a config file written in the test, and **never Glue prod**.

1. `parse(table="inspva")` on the NOV000 fixture returns rows. `parse(tables=[inspva, insstdev, gnss_observations])` returns all three from one process. A zero-row selection (for example the NOV770 second antenna on a single-antenna file) returns a table with the full schema.
2. Running `ingest` of the NOV000 + DFOP00 fixtures twice leaves the same row counts, and `export` sees them by scope and window.
3. `export` and `Level0Reader.read` return the same rows for the same scope and window.
4. `Catalog.from_config` on the test config file gives the block `sfg plan` puts in a Job. An unknown database raises `SfgUsageError`.
5. `rinex_export` from raw NOV000 writes a RINEX file. With `qc=QcOptions(output="both")`, it also writes a `.qc.json` and a `rinex_qc` table file, and fills in `Result.qc`. `rinex_qc_rows` on that file returns rows whose schema matches the catalog's `rinex_qc` table, and `rinex_qc(output="table")` without `scope` raises `SfgUsageError`. `rinex_qc(output=["catalog"])` into a local `gnssa_l1` database, run twice, leaves the same rows, and `export` reads them back. Pointing it at a `gnssa_l0` database raises `SfgUsageError`.
6. A `convert` compress → decompress round trip is byte-identical.
7. One corrupt file among good ones gives `status == "partial"` and `ok == False`, with the bad path in `inputs.failed`. With `strict=True`, it raises `SfgPartialError`.
8. A Job with a disallowed pair (rinex → iceberg) raises `SfgUsageError` naming the key.
9. **Standard names:** `parse_files` and `export_files` of the same rows give the same file name in `out_dir`, and `file_prefix="survey7"` gives `survey7_<name>`. `rinex_export` names are RINEX 3 long names, plus the prefix when one is given.
10. **Readable echo:** for each method, the logged `Result.command`, run as is in a shell with `--strict --config`, produces the same outputs.
11. Go's stderr reaches `caplog` at the right levels.
12. **DFOP00 parity:** `parse` of the DFOP00 fixture returns `attitude_ahrs` and `gnss_antenna_positions`. Those rows, and the `gnssa_community_standard` rows, match what the removed Python functions produced for the same file. This is checked once, before deleting them.
13. **Shot data on Go tables:** `build_shotdata` from `Sfg.parse` output gives the same GARPOS shot data as `dfop00_to_shotdata` did. `Sfg.write` of it into a local `gnssa_l2` database, run twice, leaves the same rows, and `export` reads them back.
14. **PRIDE:** ingesting a `kin_` fixture into `gnssa_l1` puts rows on `NET.STA.CAMP.PRIDE.<FT>.<LOG>`, and leaving out `log_sources` raises `SfgUsageError`.
15. **Sound speed:** `Sfg.parse(table="sound_speed")` on the CTD and Seabird fixtures matches the removed `ctd_to_svp_v1/v2` and `seabird_to_soundvelocity` output, and `interpolate_svp` runs on it.

**Model drift test:** compare the hand-written pydantic models' `model_json_schema()` with `sfg schema job` and `sfg schema result`: the same property names, required keys and enums at every level. A Go change that breaks the Python models fails CI.

### Test Boundaries

- Nothing is mocked. There is no fake runner; tests use the real binary only.
- Fixtures: the existing `tests/data/` (NOV000, NOV770, DFOP00, `.kin`), plus one deliberately corrupt raw file to add.

### Verification

- Parsed row counts and the first and last timestamps match the Go `dev/verify` goldens for the same fixtures.
- The drift test passes against the binary in the same build.

## Open Questions

- **Order of work:** the Go plan's `storage.Query` change, then `sfg run`, then the `arrow` sink and `Result.command`, then this SDK. Can `parse` land early on `sink: files` to unblock the Python deletions?
- **Fan-out granularity for `rinex_export`:** one job per call (as specified) or one per day?
- **`Level0Reader`:** keep it as a second read path (the current plan), or delete it once `export` covers notebook use?
