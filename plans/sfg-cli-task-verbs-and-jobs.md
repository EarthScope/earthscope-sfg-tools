# sfg CLI: task verbs, a catalog config file, one job document

Revised 2026-12-10 from the notebook design. Where it disagrees with `.plans/prds/2026-12-07-sfg-cli-task-verbs-and-jobs.md`, this file wins. Replaces `sfg convert`.

## Status (2026-12-15)

The Problem below is out of date: `cmd/sfg` builds, `storage.Selection` is the one selection type (named `Selection`, not `Query`), and the catalog config file (types `local|glue|rest|sql`, `databases` with `schema` and `location`, `catalog show --json`) exists. The rest lands in these phases, each verified on its own with `dev/verify` and the Python SDK (`tests/test_sfg.py`):

1. **Arrow stream sink. Done.** `files.StreamWriter` writes one table as an Arrow IPC stream, with the schema when there are no rows. On today's verbs it is `sfg convert --sink arrow` (raw → arrow, files → arrow) and `sfg iceberg export --stdout` (iceberg → arrow). `--result -` beside it is exit 2. A run that reads nothing is fatal only if the sink wrote nothing, so an empty stream succeeds. The SDK's `parse(table=)` and `export(table=)` use it.
2. **`ingest --stdin`. Done.** `sfg iceberg ingest --stdin --database gnssa_l1|gnssa_l2 --table T` reads one Arrow IPC stream from standard input in place of files (`raw.Stdin`, the same table-file path of the raw Reader, so scope check, `--source-stream` stamping and replace-by-span are shared). The stream must have exactly the table's columns and types, in any order; a different schema, input that is not Arrow, or files given beside `--stdin` are exit 2 before anything is written. No parser runs, so it also writes parser-fed tables such as `rinex_qc`. The snapshot records source file `-` with no hash. The SDK's `write` uses it. Level 0 is refused, and the stream is identified by the rows' own `stream_edid` (no `--log-source` yet: that comes with the verbs in phase 5).
3. **Result. Done.** Result schema 2: `command` is the run as a long-form shell command line (command path, each flag given as `--name value` in name order, arguments; `--result` left out), and `status` (`ok|partial|failed|usage`), `exit_code` and `elapsed_ms` are new; `ok` is gone (`status` says it). One wrapper in `cmd/sfg/result.go` (`reported`) does the logging, the stamping and `--result` for every working command, so `rinex`, `level0 rinex`, `crinex compress|decompress` and `rnxqc` now write a Result too (inputs, outputs of kind `file`, errors), including for usage errors found after flag parsing. `--result -` is exit 2 where standard output carries something else (`rnxqc`'s report, `crinex --output -`, the arrow sink). Not yet: `job`, `inferred`, `qc`, and inputs grouped as `{read, skipped, failed}`, which come with the Job (phase 7) and QC outputs (phase 6); a flag cobra itself rejects still writes no Result.
4. **DFOP00 AHRS → `attitude_ahrs`, GNSSINS → `gnss_antenna_positions`. Done (2026-12-15).** New log sources `DFOP00.AHRS` and `DFOP00.GNSSINS`, declared on the two tables and fed by the decoding QCPIN already used (`sv3.Attitudes`, `sv3.AntennaPositions`). A GNSS block that is not a fix (`ERR3`) gives no row and is counted in the debug log. Baseline, digests and `log_sources.md` updated: the GCC1 fixture gives 132 attitude and 89 position rows. Checked on real files: the 2024-05-03 file (no `NOV_INS`) gives 480 attitude and 482 position rows, SLT1 2026 (`ERR3` throughout) gives 121 attitude rows and no positions, and the GCC1 positions equal Python's `dfop00_to_gnss_antenna_positions` to a few nanometres. Python's two functions are still in `sonardyne_tools/sv3_level0_operations.py`; removing them is Python-side cleanup. Open: the 2024 file gives 104 `travel_times` rows but no `gnssa_community_standard` rows.
5. **The verbs. Done (2026-12-15).** `ingest`, `parse`, `export` (`cmd/sfg/verbs.go`), `rinex export`, `rinex qc` (`rinex.go`) and `convert` (RINEX ↔ CRINEX, `convert.go`) replace `convert --source/--sink`, `iceberg ingest|export`, `rinex`, `level0 rinex`, `rnxqc` and `crinex`, which are removed; `iceberg build` stays. Flags are this plan's, with the shorthands `--catalog CAT:DB[:TABLE]`, `--nprocs`, `--dir`, `--prefix`, `--id`, `-z` and `-d` rewritten to the long flags, so `Result.command` is the long form. `--config`, `--result` and `--verbose` are on every command, and each working command logs its command line before it runs and a summary after. Table files are flat and span-named (`files.Named(scope, prefix)` on the files Writer), RINEX files take the prefix (`rinex.NewWriter(..., prefix)`), and `convert` keeps the input's name with the extension swapped. A table with no rows is listed in the Result with `rows` 0 and no path. `iceberg.Config.DatabasePrefix` and `--database-prefix` are gone: a catalog names its databases under `databases:` and `--database` takes that name. `--catalog` and `--database` resolve only through the configuration file; the `local`/`glue` shortcuts with `--warehouse` are gone, so a catalog command without `--config` or `$SFG_CONFIG` is exit 2. The SDK, `tests/test_sfg.py`, `dev/verify` (test and `verify.sh`) and the docs are on the new verbs. Differences from the text below, and things left: (a) `rinex qc` is today's report (`<file>.S` beside the input, printed to stdout) until phase 6, and `rinex export` has no `--hatanaka`, `--gzip` or `--qc` yet; (b) `convert` needs `--to-rinex` or `--to-crinex` (inference is phase 7) and has no `--strict`/`--plan`; (c) the command line logged before the run is written before `CAT:DB[:TABLE]` is taken apart, so only the Result's `command` is fully long-form; (d) a Glue entry with a warehouse and no `databases` still finds its databases by location, and `--database` then takes the schema name; (e) `parse` with exactly one `--file-type` reads every named file as that type, whatever its name (the SDK relies on it); (f) `--max-files` is dropped, and no CLI path reads table files of Level 0 back (`--source files` is gone), so `verify.sh` lost its `files-to-iceberg` check; `files.Reader` and the Writer's `<database>/<table>/` layout remain in `pkg/storage/files`, used only by `dev/verify` tests; (g) the `cmd/sfg` tests of the removed commands (`convert_test.go`, `iceberg_test.go`) are deleted and `catalog_test.go` is ported; the binary is covered by `dev/verify` (`TestResultRecord`, `TestOutputFileNames`, `TestIngestStdin`, `TestRawToArrowStream`, `TestExportStdoutNoRows`). The Glue path of `verify.sh` is ported but was not run.
6. **QC outputs. Done (2026-12-15).** `rinex qc --output report|table|catalog` and `rinex export --hatanaka --gzip --qc` (`cmd/sfg/qc.go`); the SDK has `QcOptions`, `rinex_qc(paths, out_dir, qc=, scope=, log_source=, file_prefix=)` and `rinex_export(..., start=, end=, compression=, qc=)`. Checked by `TestRinexQCOutputs` and `TestRinexQCGolden` in `dev/verify` and by `tests/test_sfg.py`. Deviations:
   a. **`--qc` values are joined with `=`** (`--qc=table`, `--qc=both,catalog`); a bare `--qc` is `--qc=report`. `--qc table` would leave `table` among the files, so it is exit 2 saying so.
   b. **`Result.qc` is filled now**, by both verbs, not only under `run`: the SDK reads the reports from it.
   c. **`rinex qc` prints nothing on standard output** and no longer writes `<file>.S`; the old text is `--report-format text` (`rnxqc.golden` is that file).
   d. **QC reads plain RINEX only.** `rinex export` checks each file before compressing it; `rinex qc` on a `.crx` or `.gz` file fails that file (decompress with `convert` first).
   e. **`rinex export` lists the QC rows only as outputs**: `Result.streams` stays the observation stream. `rinex qc` lists the `rinex_qc` stream once, whichever sinks it wrote.
   f. **`--qc-catalog` defaults to the source catalog** and is logged as `inferred`; with raw files it defaults to the configuration's default catalog. `--strict` refusing it is phase 7.
   g. **`--qc=table|catalog` on raw files needs `--scope`**; `--log-source` is taken from the one stream found when not given.
7. **Jobs. Done (2026-12-15).** `Job` (`cmd/sfg/job.go`) replaces `Spec` and `Conversion`: every verb is a resolver that fills one, `Job.prepare` (`exec.go`) checks and runs it, `render.go` renders it back as its verb, and `run.go` holds `sfg run -f`, `sfg plan [--command]` and `sfg schema job|result`. `--strict`/`SFG_STRICT=1`, `--plan`, `Result.job` and `Result.inferred` (Result schema 3; `source`, `sink`, `scope` and `selection` are gone, the Job says them). The SDK has `Sfg.run(job)`, `Result.job` and `Result.inferred`. Checked by `TestJobs` and `TestJobSchemasGolden` in `dev/verify` and `test_run_a_job`. Deviations:
   a. **A Job states every key of every block**, `null` or `""` where unused, whatever its kinds; only `exec` is optional. There is no per-kind list of required keys.
   b. **Job keys that differ from the sketch below:** `source.read_as` (read every named file as one type, `parse` with exactly one `--file-type`); `catalog.name` (the renderer needs it); `sink.rinex.settings` is the path of the settings file, not its content; `select.window` is `{start, end}` and there is no `rinex.day`; there is no `select.file_names` and no `exec.max_files` (no flag sets either); `sink.dir: "-"` is standard output for `convert` and for the `rinex_qc` table; the QC outputs are `report`, `table`, `catalog` (`both` is expanded).
   c. **Inferences made and refused under `--strict`:** the default catalog, `--qc-catalog` from the source catalog, the direction of `convert` from the files' names (new), a placeholder scope for `rinex export` of raw files, and the stream `rinex export` finds without `--log-source` (looked for only when run, so `run` and `--strict` refuse the Job that lacks it). **Not inferred:** the scope from a campaign path (`--scope` stays required) and the format from `--stdout`. Telling a raw file's type by its name is what `file_types: null` means, so it is not an inference.
   d. **`plan` writes the inferred values as comments at the top** of the YAML, not beside each key.
   e. **`Result.command` has no `--config` under `run`**, which reads no configuration; a verb's command names it. The Result keeps `streams`, `errors` and the per-input list rather than `inputs {read, skipped, failed}`.
   f. **The SDK's methods still call the verbs**, not `run`; pydantic Job models are not written (`Sfg.run` takes a mapping). The SDK's `strict=` still means "raise on a partial run", not `--strict`.
   g. **The Glue path** of `TestJobs` was not run. A catalog block whose database has its schema's own name and no location is not mapped, so a Glue catalog still finds it under its warehouse.

## Problem

- `cmd/sfg` doesn't build. It imports deleted packages (`convert`, `edid`, the old module path).
- The old design was one `convert` command with about 20 flags. Which flags worked together lived in a hidden table, and pipelines built argv by hand.
- Catalogs are named three ways: `--catalog local|glue|NAME`, a separate `--warehouse`, and `.iceberg-go.yaml`. The database prefix is a separate flag on top of that. None of it is easy to hand to a cloud job.
- There are two selection types. The raw reader takes an undefined `storage.Selection`, the real one is `iceberg.Query`, and `Window` is declared twice.

## Solution

The CLI is both the terminal interface and what the Python SDK binds to (`plans/functionality/2026-12-09-python-sdk.md`).

Every run is one typed **Job**: source → select → sink. Every run returns one **Result** and one exit code.

- **Pipelines and the SDK** use `sfg run -f JOB|-`. It takes JSON or YAML, infers nothing, and a missing key is exit 2.
- **Humans** use the verbs below. Each verb fills in a Job.

### Verbs

| Verb | Does | Source → sink |
|---|---|---|
| `ingest` | Raw files, PRIDE outputs, or an Arrow stream from Python into a catalog's database and tables | raw → iceberg, arrow → iceberg |
| `parse` | Raw files into files defined by the schema, or an Arrow stream on stdout | raw → files, raw → arrow |
| `export` | An Iceberg table into files, or an Arrow stream on stdout | iceberg → files, iceberg → arrow |
| `rinex export` | Daily RINEX from the catalog or from raw files, optionally Hatanaka-compressed | iceberg → rinex, raw → rinex |
| `rinex qc` | QC of RINEX files, as full reports, `rinex_qc` table files, and/or rows in the catalog's `rinex_qc` table | rinex → qc |
| `convert` | File-format conversion, mostly CRINEX → RINEX and back | rinex → rinex |
| `catalog` | Create, read, update and delete entries in the catalog config file | (no Job) |

```sh
sfg ingest       --catalog CAT --database DB --scope NET/STA/CAMP [--file-type FT]... [--log-source FT.LOG]... [--workers N] FILE|GLOB|DIR...
sfg ingest       --catalog CAT --database DB --scope NET/STA/CAMP --table T --log-source FT.LOG --stdin       # one Arrow stream from the SDK
sfg parse        --table T... --scope NET/STA/CAMP [--file-type FT]... [--log-source FT.LOG]... [--format parquet|csv|arrow] [--file-prefix P] (--out-dir D | --stdout) [--workers N] FILE...
sfg export       --catalog CAT --database DB --table T... --scope NET[/STA[/CAMP]] [--log-source FT.LOG]... [--start T] [--end T | --day D] [--columns C,...] [--format F] [--file-prefix P] (--out-dir D | --stdout)
sfg rinex export (--catalog CAT --database DB | FILE...) --scope NET/STA/CAMP [--log-source FT.LOG] [--start T] [--end T | --day D] [--settings FILE] [--modulo-ms MS] [--hatanaka] [--gzip] [--qc report|table|catalog,...] [--qc-catalog CAT --qc-database DB] [--report-format json|text] [--table-format parquet|csv|arrow] [--file-prefix P] --out-dir D
sfg rinex qc     [--output report|table|catalog,...] [--catalog CAT --database DB] [--report-format json|text] [--table-format parquet|csv|arrow] [--scope NET/STA/CAMP --log-source FT.LOG] [--file-prefix P] [--out-dir D | --stdout] FILE...
sfg convert      (--to-rinex | --to-crinex) [--gzip] [--file-prefix P] [--out-dir D | --stdout] FILE...
sfg catalog      list | show CAT[:DB] [--json] | add CAT --type T [--uri U] [--warehouse W] ... | add-database CAT DB --schema S | set CAT KEY VALUE | default CAT | remove CAT
sfg run          -f JOB|-
sfg plan         [--command] VERB ...
sfg schema       job | result
```

Global flags: `--config PATH`, `--strict`, `--result PATH|-`, `--plan`, `--verbose`/`-v`.

**Flag meanings:**
- `--catalog CAT --database DB`: a catalog and one of its databases, from the config file.
- `--table T`: a table name. Repeat the flag, or separate names with commas, for several tables.
- `--file-type FT`: which raw file types to read, e.g. `NOV000`. Repeatable. Leaving it out means every type the registry recognises.
- `--log-source FT.LOG`: which log sources to keep, e.g. `NOV000.RANGEA`. It takes the same spelling on every verb. Repeatable.
- `--start T` / `--end T`: a half-open window `[start, end)`. Each is a date (UTC midnight) or an RFC 3339 time. `--day D` is shorthand for `--start D --end D+1`.
- `--file-prefix P`: put in front of every output file's standard name, joined with `_` (see [Output file names](#output-file-names)).
- `--out-dir D`: the directory output files go in, created if needed. `--stdout` writes one Arrow stream instead, which needs exactly one `--table`.
- `--workers N`: how many files are parsed at once (default: one per CPU).

**Shorthands.** Each is accepted on input. Help text and `plan` always print the long form.

| Shorthand | Long form |
|---|---|
| `--catalog CAT:DB[:TABLE]` | `--catalog CAT --database DB [--table TABLE]` |
| `--nprocs` | `--workers` |
| `--dir` | `--out-dir` |
| `--prefix` | `--file-prefix` |
| `--id FT.LOG` | `--log-source FT.LOG` |
| `-z` | `--gzip` |
| `-d` on `convert` | `--to-rinex` |

### Readability choices

The CLI is read by people more than it is typed, so where readability and brevity pull apart, readability wins and redundancy is allowed.

- **Separate `--catalog`, `--database` and `--table` flags, not only `CAT:DB:TABLE`.**
  - Each flag names itself in help, in `plan` and in `Result.command`. A reader of `dev-glue:dev_gnssa_l0:inspva` has to know the grammar first.
  - The colon form stays as a shorthand for typing (redundant on purpose). Output always uses the long form.
- **`--start` / `--end` / `--day`, not `--date START:STOP`.**
  - RFC 3339 times contain colons, so `2025-06-01T00:00:00Z:2025-06-02T00:00:00Z` can't be split reliably.
  - Two flags also read as "from" and "until". `--day` covers the common case of one day.
- **One name per concept, on every verb.**
  - The notebook's `--log` (on ingest) and `--id` (on export) both select streams, so both become `--log-source`.
  - Streams are always spelled `FT.LOG`. The earlier `FT:LOG` spelling is gone.
  - `--nprocs` becomes `--workers`, to match the Job's `exec.workers`.
  - Old names are kept as shorthands.
- **Flag names say what they act on.**
  - `--file-prefix`, not `--prefix`, which also reads as a database prefix.
  - `--out-dir`, not `--dir`, which could be an input directory.
  - `--file-type`, not `--types`.
  - `--hatanaka`, not `--crx`.
  - `--to-rinex` / `--to-crinex`, not `-d`.
  - `--modulo-ms`, not `--modulo`, so the unit is in the name.
- **`rinex export` and `rinex qc` are nested.** Both start with the thing they act on, so `sfg rinex --help` lists everything RINEX in one place. `convert` stays top-level, because the notebook names it as its own area.
- **`--scope` is required on ingest and parse**, as in the notebook. Taking the scope from a campaign path is still offered to humans, but it's printed as an inference and refused under `--strict`.
- **Every run tells a human what it did.**
  - Before running, a verb prints its resolved command to stderr: the long form, with inferred values marked.
  - After running, it prints one summary line per table (rows, files, path) and every skipped or failed input.
  - `Result.command` holds the same command line, so a Job run through `run -f` can be read as the verb a person would have typed.

### Output file names

Every file sfg writes is named `[<file-prefix>_]<standard suffix>`, inside `--out-dir`.

- The **standard suffix** is fixed by sfg and is the same for the same data, whichever verb or Job wrote it.
- The user controls only two things: the **prefix** (`--file-prefix`) and the **destination** (`--out-dir`).

**Table files** (`parse` and `export`, to the files sink):

```
[<prefix>_]<NET>.<STA>.<CAMP>.<table>.<first>-<last>.<ext>
cascadia-gorda.GCC1.2025_A_1126.inspva.20250601T0000Z-20250601T2359Z.parquet
survey7_cascadia-gorda.GCC1.inspva.20250601T0000Z-20250603T0000Z.csv      # a station-wide export with a prefix
```

- **Scope:** the scope as given (`NET`, `NET.STA` or `NET.STA.CAMP`). Its parts are joined with `.`, the `stream_edid` separator. Scope parts can't contain `.`, so the name splits cleanly even though campaigns like `2025_A_1126` contain `_`.
- **Table:** the table name, without the database. `dev_gnssa_l0` and `gnssa_l0` give the same name, so a development export can be compared file for file with production.
- **Time span:** `<first>-<last>` is the span of the rows actually written, in UTC, in ISO 8601 basic form to the minute (`YYYYMMDDTHHMMZ`). The time is the table's time column, which for `gnss_observations` is GPS time. It is the data's span, not the requested window, so a file says what it holds. The file is written under a temporary name and renamed when the span is known.
- **Extension:** `.parquet`, `.csv` or `.arrow`, from the format.
- **One file per table per run, for `parse` and `export` alike.** `parse` no longer writes a file per raw file and table. A Parquet file lists every raw file its rows came from (path and SHA-256), as `files.WriteFile` already allows.
- **No subdirectories.** The old `<database>/<table>/` layout under the output directory goes. Files land directly in `--out-dir`, and their names say what they hold.
- **Empty tables:** a table with no rows writes no file and appears in the Result with `rows: 0` and no path. If no selected table has rows, the run is fatal ("selection matched no rows"), as today.

**RINEX observation files** (`rinex export`, `convert`):

```
[<prefix>_]<SITE9>_R_<yyyydddhhmm>_01D_<interval>_<sys>O.rnx[.gz]   # plain
[<prefix>_]<SITE9>_R_<yyyydddhhmm>_01D_<interval>_<sys>O.crx[.gz]   # --hatanaka
survey7_GCC100USA_R_20251520000_01D_01S_MO.crx.gz
```

- **Suffix:** the RINEX 3 long name that `rinex.FileName` already builds. It stays an external standard, so it is never changed, only prefixed. `SITE9` is the marker name from `--settings` plus `00USA`, as today.
- **Prefix:** because the prefix comes before `SITE9` with a `_`, the RINEX 3 name can still be read by splitting at the first `_` after the prefix. A tool that expects a bare RINEX 3 name needs the prefix stripped; with no prefix, names are plain RINEX 3.
- **`convert`:** keeps the input's standard name and swaps `.rnx` ↔ `.crx`, adding or removing `.gz`. An input that isn't RINEX 3–named keeps its stem and gets the new extension. There is no `OUT` argument; `--stdout` writes a single file to stdout.

**QC output** (`rinex qc`, `rinex export --qc`) comes in two forms, and the table form can go to a file or into the catalog. Choose any of `report`, `table` and `catalog`, comma-separated or repeated, with `--output` on `rinex qc` or `--qc` on `rinex export`:

- **`report`** is the full QC report of each RINEX file, everything `rinexqc.Analyze` computes:
  - the header
  - the epoch summary
  - per-satellite multipath and SNR by band
  - the ionospheric observation and slip counts
  - every data gap with its start and duration

  It is written as one file per RINEX file:
  ```
  [<prefix>_]<RINEX name without .rnx/.crx/.gz>.qc.json   # --report-format json (default)
  [<prefix>_]<RINEX name without .rnx/.crx/.gz>.qc.txt    # --report-format text: the teqc-style text of Report.String()
  ```
- **`table`** is the same checks as rows of the Iceberg `rinex_qc` schema (`rinexqc.Rows`): one row per file and satellite, with gaps summed into count, total and maximum. All the files checked in one run go into one table file, named by the table-file rule:
  ```
  [<prefix>_]<NET>.<STA>.<CAMP>.rinex_qc.<first>-<last>.<parquet|csv|arrow>
  ```
  `--stdout` writes it as one Arrow stream instead.
  - The rows' `stream_edid` is `NET.STA.CAMP.RINEXQC.<FT>.<LOG>`, so the table form needs the scope and the log source the RINEX was written from.
  - `rinex export --qc table` already knows both.
  - `rinex qc --output table` needs `--scope` and `--log-source`. Leaving them out is exit 2, and they are never inferred from a RINEX file name.
  - `report` alone needs neither.
- **`catalog`** writes the same `rinex_qc` rows into the catalog's `rinex_qc` table, which is declared in `gnssa_l1`, not `gnssa_l0`.
  - On `rinex qc`, the destination is `--catalog CAT --database DB`. On `rinex export`, it is `--qc-catalog CAT --qc-database DB`, because that command's `--catalog`/`--database` already name the Level 0 source.
    - When `--qc-catalog` is left out, it defaults to the source catalog. Humans see this printed as an inference; `--strict` refuses it.
    - `--qc-database` is always required.
  - The database's `schema` in the config file must declare `rinex_qc` (a `gnssa_l1` database). Any other database is exit 2, naming the database and its schema.
  - It writes as ingest does. A file's rows share its first epoch, so each file replaces its stream's rows at that time. Re-checking a file replaces its rows instead of adding them, and missing tables are created.
  - Like `table`, it needs `--scope` and `--log-source`.
- **Defaults:**
  - `rinex qc` with no `--output` writes reports.
  - Bare `rinex export --qc` means `--qc report`.
  - `both` is shorthand for `report,table`.
  - Any combination is done in one pass over each file.
- **Location:** reports go next to their RINEX file unless `--out-dir` is given. The table file goes in `--out-dir` (required for `table` without `--stdout`).
- **Result:** under `run`, `Result.qc` always holds the full reports, whichever files were written. Each file written is listed in `Result.outputs`.
- **Why both forms:**
  - The report is the complete record of one file. It is what a person opens to see why a file is bad: individual gaps, the slip count, the header.
  - The table is the summary shaped for querying across many files, and has the same schema as the catalog's `rinex_qc` table.
  - Each loses something the other keeps, so neither is derived from the other on disk.

**Prefix rules:**
- Characters `A–Z a–z 0–9 . -` only. No `_`, so the join is unambiguous. No `/`, so the destination is always `--out-dir`'s job. Anything else is exit 2.
- The prefix is empty by default. It is never inferred, and the Job carries it as `sink.prefix`.

**Existing files:** a file with the same name in `--out-dir` is replaced. The replacement is atomic, so it happens only once the new file is complete, and stderr says the file was replaced. Re-running an export is safe for the same reason re-running an ingest is.

**Choices weighed:**
- **Prefix joined with `_` vs. prepended as typed.** Prepending as typed gives `survey7cascadia-gorda...`, and the user has to remember the separator. A fixed `_` reads well and makes the prefix strippable.
- **`.` vs. `_` between fields.** `_` is what RINEX 3 uses, but campaign names contain `_`, so table names would not split. `.` matches `stream_edid` and splits cleanly.
- **Data span vs. requested window in the name.** The requested window can be open-ended (no `--start`) or wider than the data. The data span is always concrete and true, at the cost of knowing it only after writing.
- **ISO basic time vs. RINEX `yyyydddhhmm`.** Day-of-year matches RINEX, but `20250601T0000Z` is readable without a calendar. Table files favour readability; RINEX keeps its own standard.

### Catalog config file

The catalog config file is YAML. Its path is `--config`, else `$SFG_CONFIG`.

```yaml
default: local-dev
catalogs:
  local-dev:
    type: local                 # local | glue | rest | sql
    warehouse: ./warehouse
    databases:
      gnssa_l0: {schema: gnssa_l0}
  prod:
    type: glue
    region: us-east-2
    warehouse: s3://sfg-prod/warehouse
    databases:
      gnssa_l0: {schema: gnssa_l0}
  dev-glue:
    type: glue
    region: us-east-2
    warehouse: s3://sfg-dev/warehouse
    databases:
      dev_gnssa_l0: {schema: gnssa_l0, location: s3://sfg-dev/l0}
    properties: {glue.endpoint: http://localhost:4566}
```

**The fields:**
- **`uri`** is where the catalog service lives: a REST endpoint, or a SQL database's connection string. `local` and `glue` take no `uri`. `local` is a SQLite catalog at `<warehouse>/catalog.db`, and `glue` is found by `region` and an optional `catalog_id`.
- **`warehouse`** is where the data files go. It belongs to the catalog, as in Iceberg.
- **`location`** lets one database override the catalog's warehouse.
- **`databases`** keys are the namespace names as they appear in the catalog. `schema` names the declared database whose tables that namespace holds. Because a development catalog just names its database `dev_gnssa_l0`, the database prefix flag and `SFG_DB_PREFIX` go away.
- **`properties`** are free-form Iceberg catalog and FileIO properties. They pass straight into `iceberg.Config.Props` and override everything else.

`sfg catalog show CAT:DB --json` prints the resolved inline block a Job would carry. The Python SDK uses it to resolve config names without a second parser.

`sfg catalog` only edits this file. It never creates or alters tables (`ingest` creates missing tables), and it doesn't hold credentials: those come from each cloud's default chain. Because the file contains no secrets, it can be copied into a cloud job as is.

### Jobs and inference

**A Job carries its catalog inline, fully resolved.** It holds the type, uri, warehouse, region, catalog_id, properties, database, schema and location. Verbs and `plan` look up the catalog and database in the config file and copy the entry into the Job. `run` never reads the config file, so a Job means the same thing on any machine.

**What a verb may infer for a human:**
- the scope, from a campaign path `NET/STA/CAMP` when `--scope` is left out
- each raw file's type, from its filename
- the stream, when the scope has only one (several is exit 2)
- the format, from `--stdout` (arrow)
- the direction of `convert`, from the file suffix
- the catalog, from the config file's `default` when only `--database` is given

Each inferred value is printed to stderr and recorded in the result. `--strict` or `SFG_STRICT=1` refuses all of them. Under strict, the config file must also be given by `--config` and not by `$SFG_CONFIG`.

**`sfg plan VERB ...`** (or `--plan` on any verb) prints the resolved Job as YAML and runs nothing. Each inferred value is commented with where it came from. With `--command`, `plan` prints the long-form verb command instead. `sfg plan --command -f JOB` renders any Job as the verb that would produce it.

**`sfg schema job|result`** prints the JSON Schema of either document.

**Exit codes:** 0 ok · 1 fatal · 2 usage · 3 partial.

## Decisions

- **One selection type.** `storage.Query`, with a single `storage.Window`, replaces `iceberg.Query`. Both the raw and Iceberg backends take it. This change lands first.
- **The catalog config is a library change.** `iceberg.Config` gains `rest` and `sql` types with a `URI`, and a per-database `Location`. The `Configured` kind, which reads `.iceberg-go.yaml` by name, and `DatabasePrefix` both go, because the sfg config file covers what they did. Loading and saving the file belong to the CLI, not to `pkg`.
- **Parser changes** (in the `fileparse` registry; `log_sources.md` changes to match):
  - **DFOP00 AHRS → `attitude_ahrs`, and DFOP00 GNSSINS → `gnss_antenna_positions`.** DFOP00 now feeds the same tables as QCPIN for these blocks.
    - Today the AHRS and GNSS blocks are skipped. The AHRS block is skipped because AHRS00 logs attitude at full rate; the GNSS block because it is a rounded copy of INSPVA. They are kept now because 2024-era DFOP00 files (for example the 2024-05-03 file) have only AHRS and GNSS blocks and no NOV_INS. Without the GNSS block, those campaigns get no DFOP00 positions at all. A campaign may also have DFOP00 without AHRS00, and the blocks are what the SV3 actually used at each event.
    - A GNSS block that isn't a fix (SLT1 2026 logs the string `ERR3`) is skipped and counted, not treated as a parse failure.
    - Their rows have their own streams (`…DFOP00.AHRS`, `…DFOP00.GNSSINS`), so they never mix with AHRS00 or NOV000 rows.
    - This replaces Python's `dfop00_to_attitude_ahrs` and `dfop00_to_gnss_antenna_positions`.
  - **GNSS-A from DFOP00 is already covered.** DFOP00 feeds `travel_times` and `gnssa_community_standard`, so Python's DFOP00 and QC-JSON parsing (`parse_dfop00_lines`, `dfop00_to_sfgdstf_seafloor_acoustic_data`) is replaced by `parse` of those tables. Building GARPOS shot data from them stays in Python (see the SDK plan).
  - **A new `PRIDE` file type** for PRIDE PPP-AR kinematic output (`kin_<yyyyddd>_<site>`), feeding `gnssa_l1.gnss_antenna_positions_ppp`.
    - Its stream is the product stream `NET.STA.CAMP.PRIDE.<FT>.<LOG>`, where `<FT>.<LOG>` is the `gnss_observations` stream the RINEX that PRIDE processed was written from. `ingest` and `parse` of PRIDE files therefore need `--log-source`. Like QC, it is never inferred from a file name, and leaving it out is exit 2.
    - PRIDE is a file type like any other: `sfg ingest --file-type PRIDE --log-source NOV770.RANGECMP5B kin_*` and `sfg parse --table gnss_antenna_positions_ppp ...` work as for raw files.
    - Other PRIDE outputs (residuals, ambiguities, logs) are not parsed.
- **Each database receives only its own tables.** `ingest` checks that the target database's `schema` (from the config file) declares every table the inputs feed:
  - raw files → `gnssa_l0`
  - PRIDE files and `rinex_qc` rows → `gnssa_l1`
  - Python products such as `garpos` → `gnssa_l2`

  Anything else is exit 2, naming the table, the database and its schema.
- **Arrow input from the SDK (`ingest --stdin`).** Products computed in Python, such as GARPOS shot data, are written to Iceberg through Go, the same writer as everything else:
  - one Arrow IPC stream on stdin
  - one `--table`, plus `--scope` and `--log-source` for its stream
  - the stream's schema is checked against the declared table schema (exit 2 if they differ)
  - rows are written with the same replace-by-span as ingest

  Python never needs its own copy of a schema or of the replace logic.
- **Ingest always replaces** each stream's rows over each file's time span, so re-runs are safe. It creates missing tables. There is no mode flag.
- **`parse` and `export` split by source.** `parse` always reads raw files and `export` always reads Iceberg, so there is no `--from`.
- **Allowed source → sink pairs.** Validation rejects any other pair.
  - raw → iceberg (raw and PRIDE files)
  - arrow → iceberg (stdin, one table)
  - raw → files, raw → arrow
  - iceberg → files, iceberg → arrow
  - raw → rinex, iceberg → rinex (with optional Hatanaka, gzip and QC)
  - rinex → rinex
  - rinex → qc (any of: reports, `rinex_qc` table files or an Arrow stream, rows in the catalog's `rinex_qc` table)
- **The `arrow` sink** writes one Arrow IPC *stream* (`ipc.NewWriter`, not the file format) to stdout. It needs exactly one table in `select.tables`. The schema is sent even when there are no rows. Under this sink stdout carries only the stream, and `--result -` is exit 2, so the Result must go to a path.
- **stdout is data only.** Logs go to stderr. Under `run`, the QC report goes in `Result.qc` and is never printed. `storage.Output` gets snake_case json tags.
- **Standard output names.** Every file is named `[<prefix>_]<standard suffix>` inside `--out-dir` (see Output file names). Users set only the prefix and the destination. One file is written per table per run, with no `<database>/<table>/` subdirectories.
- **One job per document.** Batching stays in Python.
- **The Job and Result types belong to the CLI.** The schemas are generated from the Go types.
- **Dropped from the 2026-12-07 version:**
  - `SFG_ROOT` and its campaign-tree defaults
  - `SFG_CATALOG` and `SFG_DB_PREFIX`
  - `--catalog local:DIR|glue:S3|NAME`
  - `export --from raw` (now `parse`)
  - the `crinex` and `qc` top-level verbs (now `convert` and `rinex qc`)

**Job:**

```yaml
apiVersion: sfg/v1
source: {kind: raw|iceberg|rinex|arrow, paths: [...], file_types: [...], catalog: {...}}   # arrow: stdin, one table in select.tables
select: {scope: NET/STA/CAMP, tables: null, log_sources: null, window: null, columns: null, file_names: null}
sink:   {kind: iceberg|files|arrow|rinex|qc, catalog: {...}, dir: ..., format: ..., prefix: ..., rinex: {settings, modulo_ms, day, compression, qc}, qc: {output: [report, table, catalog], report_format: json|text, table_format: parquet|csv|arrow, log_source, catalog: {...} | null}}
# rinex.qc is the same qc block, or null for no QC
exec:   {workers: 0, max_files: 0}   # optional
catalog: {type: local|glue|rest|sql, uri, warehouse, region, catalog_id, properties, database, schema, location}
```

In `run`, every semantic key must be present. `null` means "all"; a missing key is exit 2.

**Result:**

```
status, exit_code, command (long-form verb line), job (resolved), inferred, inputs {read, skipped, failed}, outputs [storage.Output], qc, elapsed_ms
```

## Modules

| Module | What it does |
|---|---|
| `storage.Query` | The one selection type (library change) |
| `iceberg.Config` | Adds the `rest` and `sql` types with `URI`, and per-database `Location`; removes `Configured` and `DatabasePrefix` (library change) |
| Catalog config | Loads, validates and saves the YAML file; resolves `--catalog`, `--database` (or the `CAT:DB[:TABLE]` shorthand) into a Job's inline catalog block. Used by verbs, `plan` and `catalog` |
| Job | Types, Validate, JSON Schema, and the mapping to `storage.Query` and `iceberg.Config` |
| Resolver | Turns a partial Job, the flags and the config file into a full Job plus a list of inferences. Used by verbs and `plan`, never by `run` |
| Command renderer | The inverse of the resolver: renders a Job as its long-form verb command, for `Result.command`, `plan --command` and the stderr echo |
| Output names | The one place output file names are built: the table-file suffix (scope, table, data span, extension), the RINEX 3 name (wrapping `rinex.FileName`), the QC report and `rinex_qc` table names, the `convert` rename, and prefix validation. Used by the files, RINEX and QC sinks |
| Executor | Runs a valid Job: picks backends, streams batches, sorts each input into skipped or failed, gathers outputs and QC, sets the exit code |
| Verbs | Thin: flags → partial Job. `catalog` edits the config file only |
| Removed | `convert` (the old one), `iceberg *`, `level0 rinex`, the old `rinex`, `rnxqc` and `crinex` files, and `spec`/`plan` |

## Testing

There are no new unit tests. New cases go in the `dev/verify` integration test, run locally or against `-glue` with a `dev_` database. Nothing writes to the production databases.

- raw → arrow through `run -f -`: the stdout stream decodes to the same rows as raw → files parquet, and a zero-row selection still yields the schema
- every allowed pair through a strict `run -f`, and the same pair through its verb with `--strict --config`, checking that both produce the same Job
- `plan` output run again through `run -f` produces the same outputs
- for every allowed pair, `Result.command`, run as a verb with `--strict --config`, resolves back to the same Job: the renderer and the resolver are inverses
- each shorthand resolves to the same Job as its long form
- a config file with `local` and `glue` catalogs and a `dev_` database: `--catalog CAT --database DB` and the `CAT:DB` shorthand both resolve to the expected inline block, and `catalog add`, `set` and `remove` round-trip the file
- exit 2 for:
  - a missing key
  - a disallowed pair
  - an inference under strict
  - an ambiguous stream
  - an unknown catalog or database
  - `$SFG_CONFIG` under strict
- exit 3 for a set with one corrupt file
- running ingest twice leaves the same row counts
- output names:
  - `parse` and `export` of the same rows give files with the same name
  - the name's span matches the rows' first and last times
  - a prefix gives `<prefix>_<standard name>`
  - a prefix with `_` or `/` is exit 2
  - a re-run replaces the file rather than adding one
  - a zero-row table writes no file
- parsers and databases:
  - DFOP00 fixtures now give `attitude_ahrs` and `gnss_antenna_positions` rows on their own `…DFOP00.AHRS` and `…DFOP00.GNSSINS` streams, and the baseline counts are updated
  - a PRIDE `kin_` fixture ingests into a local `gnssa_l1` with the product stream
  - PRIDE without `--log-source` is exit 2
  - raw files into a `gnssa_l1` database are exit 2
  - `ingest --stdin` of a `garpos` Arrow stream into `gnssa_l2` writes the rows, and a second run leaves the same count
  - a stream whose schema differs from the declared one is exit 2
  - `convert` round-trips `.rnx` ↔ `.crx.gz` names
- QC output:
  - `--output report` writes one `.qc.json` per file, matching the `rnxqc` golden
  - `--report-format text` writes the text report
  - `--output table` writes one `rinex_qc` table file whose rows equal `rinexqc.Rows` of each report, and whose schema equals the catalog's `rinex_qc` table
  - `--output both` writes both from one pass
  - `--output table` without `--scope` or `--log-source` is exit 2
  - `--output catalog` into a local `gnssa_l1` database writes rows equal to the table file's
  - running `--output catalog` twice on the same files leaves the same row count
  - `--output catalog` into a database whose schema has no `rinex_qc` table (a `gnssa_l0` one) is exit 2
  - `rinex export --qc catalog` with no `--qc-catalog`, under `--strict`, is exit 2
- golden files for `sfg schema job|result`

## Out of scope

- creating, altering or dropping tables from `sfg catalog`
- storing credentials in the config file
- local ↔ Glue sync
- reading exported files back in
- more than one job per document
- URI endpoints. Arrow IPC on stdin is in scope only for `ingest --stdin` (one table).
- time and column filters on raw sources
- Level 1/2 products computed in Go (smoothing, GARPOS shots). PRIDE parsing, `rinex_qc` rows and Python-written products are in scope
- moving `earthscope-sfg-workflows` onto `sfg run` (a follow-up)

## Open questions

- **iceberg-go compatibility.** Could the sfg config file be a superset of `.iceberg-go.yaml`, so one file serves both? That needs checking against iceberg-go's handling of unknown keys first.
