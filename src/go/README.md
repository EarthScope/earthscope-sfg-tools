# Go Utilities for EarthScope SFG Tools

This directory builds `sfg`, a single Go binary that parses raw seafloor geodesy instrument files, ingests them and their Level 1/2 products into an Iceberg catalog, exports tables, and writes and checks RINEX. The Python package bundles it in its wheel.

## Building

### Prerequisites

- **Go** (version in `go.mod`)

The binary is pure Go (no CGO), so it needs no C compiler or shared libraries at build or run time.

### Quick Start

```bash
cd src/go/
make build
```

The binary is written to `src/go/build/sfg_<os>_<arch>`. Run `sfg <command> --help` for each command's full flags.

## Commands

| Command | What it does |
|---|---|
| `ingest` | Write files into a catalog's database: raw Level 0 files, the files of one Level 1/2 table, or an Arrow stream on standard input |
| `parse` | Parse raw files into table files, or one table as an Arrow stream |
| `export` | Write rows of a catalog's tables to table files, or one table as an Arrow stream |
| `rinex export` | Write daily RINEX observation files from raw NovAtel files or a catalog |
| `rinex qc` | RINEX observation quality check: full reports, `rinex_qc` rows, or both |
| `convert` | RINEX to Hatanaka-compressed CRINEX, or back |
| `run` | Run a Job document: `sfg run -f JOB\|-` |
| `plan` | Print the Job a verb would run, or its long-form command, and run nothing |
| `schema` | Print the JSON Schema of a Job or of a Result: `sfg schema job\|result` |
| `catalog` | Manage the SFG catalog configuration (`add`, `add-database`, `default`, `list`, `remove`, `set`, `show`), and record what a catalog holds (`refresh`) |
| `iceberg build` | Create the SFG databases and tables in a catalog |

A flag has one name and one meaning on every command:

| Flag | Meaning |
|---|---|
| `--catalog CAT`, `--database DB` | A catalog of the SFG catalog configuration (default: its default catalog) and one of its databases, by the name it has there (`gnssa_l0`, or `dev_gnssa_l0` in a catalog that maps it). `--catalog CAT:DB[:TABLE]` is shorthand. |
| `--scope NET/STA/CAMP` | The scope stamped on rows written, or selected when reading (`export` also takes `NET` or `NET/STA`) |
| `--table T` | Tables, by bare name |
| `--file-type FT` | Raw file types (`NOV000`, `DFOP00`, …) or products (`PRIDE`, `RINEXQC`) |
| `--log-source FT.NAME` | A stream, e.g. `NOV770.RANGECMP5B_1` (shorthand `--id`) |
| `--start`, `--end`, `--day` | `[start, end)` on the table's time column, each a date (UTC midnight) or RFC 3339 time; `--day D` is that one day |
| `--out-dir DIR` | Where files go, created if needed (shorthand `--dir`) |
| `--file-prefix P` | Put before every output file's name, joined with `_`; letters, digits, `.` and `-` only (shorthand `--prefix`) |
| `--stdout` | One table as an Arrow IPC stream on standard output, in place of files |
| `--workers N` | Files parsed at once; 0 is one per CPU (shorthand `--nprocs`) |
| `--strict` | Refuse every value a verb would infer (also `SFG_STRICT=1`); see [Jobs](#jobs) |
| `--plan` | Print the verb's Job as YAML and run nothing; see [Jobs](#jobs) |
| `--result PATH` | Write the JSON record of the run (`-` for standard output) |
| `--config`, `--result PATH`, `--verbose` | On every command: the catalog configuration (default `$SFG_CONFIG`), a JSON record of the run, and debug logs |

Every command that does work logs its long-form command line before it runs, and `--result PATH` (or `-` for standard output, where the command writes nothing else there) writes a JSON record of the run: that command line (`command`, shorthands written out), `status` (`ok`, `partial`, `failed` or `usage`), `exit_code`, `elapsed_ms`, and the inputs, streams, outputs and errors. Exit codes are 0 ok, 1 fatal, 2 usage, and 3 partial (some inputs failed and the rest were done).

### Output files

`parse` and `export` write one file per table, directly in `--out-dir`:

```
[<file-prefix>_]<NET>[.<STA>[.<CAMP>]].<table>.<first>-<last>.<format>
cascadia-gorda.GCC1.2022_A_1065.inspva.20220601T0000Z-20220601T2359Z.parquet
```

The scope is as given, and `<first>-<last>` is the span of the rows written, by the table's time column, in UTC to the minute. A file is written under a temporary name and renamed into place, and replaces a file of the same name. A table with no rows writes no file and is listed in the Result with `rows` 0 and no path; if no table has rows the run fails ("selection matched no rows"). A Parquet file from `parse` records the raw files its rows came from (path and SHA-256). `rinex export` names files `[<file-prefix>_]<RINEX 3 name>`, and `convert` keeps each input's name with the extension swapped.

### `ingest`

`ingest` is the only command that writes rows to a catalog, and every row it writes is of `--scope NET/STA/CAMP`. Missing tables are created. Each file replaces its own streams' rows over its own time span, so ingesting a file again adds no duplicates. The files of a run are committed together, a table at a time: one snapshot per table, or one per 8 million rows of a large table, with the tables written at the same time. The Result lists one output per commit. A commit that fails is an error of the run (`sink`), and none of its files' rows for that table are in the catalog; run it again.

**Level 0** (a database of schema `gnssa_l0`): raw instrument files, parsed and stamped with `--scope`. Arguments are files, globs or directories. Each file's type is told by its name (e.g. `*NOV000.bin`, `*DFOP00.raw`); a directory is searched recursively for matching files, nothing outside the given paths is read, and a named file whose name matches no type is listed as skipped. `--file-type` limits the file types read, `--table` the tables written, and `--log-source` the streams kept.

**Level 1 and Level 2**: nothing is told by name. Give exactly one `--table` of the database:

| Schema | `--table` | Files read | Stream EDID |
|---|---|---|---|
| `gnssa_l1` | `gnss_antenna_positions_ppp` | PRIDE kin files, `kin_*`; per-epoch `wrms` (mm) from the `res_*` file beside each, null without one | `NET.STA.CAMP.PRIDE` |
| `gnssa_l1` | `rinex_qc` | RINEX 3 observation files, `*O.rnx`, quality-checked | `NET.STA.CAMP.RINEXQC` |
| `gnssa_l1`, `gnssa_l2` | any other table | Parquet or CSV files of that table, written as they are | as in the file |

A named file is read as that table, whatever its name; a directory gives the files matching the table's pattern (`kin_*`, `*O.rnx`, or `*.parquet` and `*.csv`). A Parquet or CSV file fails, and nothing from it is written, if a row's `stream_edid` is not of `--scope`.

Above Level 0, `--log-source FT.NAME` (optional, one) records the Level 0 stream a product was built from, making its stream EDID `NET.STA.CAMP.PRODUCT.FT.NAME`. Rows of one stream replace each other over their time span, so without it the products of two antennas for the same time overwrite each other. It must be a log source a Level 0 table lists.

`--stdin` (above Level 0, in place of files) reads the one `--table`'s rows as an Arrow IPC stream on standard input, e.g. a product computed in Python. The stream must have exactly the table's columns, each of its type, in any order; anything else is a usage error before anything is written. No parser runs, whatever the table.

```bash
sfg ingest --database gnssa_l0 --scope cascadia-gorda/GCC1/2022_A_1065 raw/
sfg ingest --catalog dev:gnssa_l1:gnss_antenna_positions_ppp --scope cascadia-gorda/GCC1/2022_A_1065 \
  --log-source NOV770.RANGECMP5B_1 pride/
sfg ingest --database gnssa_l2 --table gnssa_garpos --scope cascadia-gorda/GCC1/2022_A_1065 garpos/*.parquet
```

### `parse`

Parses raw files through the parsers and writes their rows, stamped with the full `--scope`, as table files in `--out-dir` (`--format parquet`, `csv` or `arrow`), or with `--stdout` exactly one `--table` as an Arrow stream (with the table's schema even when there are no rows). Nothing touches a catalog. Each file's type is told by its name; several `--file-type` limit the types read, and exactly one reads every named file as that type, whatever its name. Besides the raw types, `PRIDE` reads PRIDE kin files and `RINEXQC` quality-checks RINEX 3 observation files. `--table` picks tables (default: every table the types feed). A file that fails to parse is reported and the rest are written (exit 3).

```bash
sfg parse --scope cascadia-gorda/GCC1/2022_A_1065 --out-dir tables/ raw/
sfg parse --scope cascadia-gorda/GCC1/2022_A_1065 --file-type DFOP00 --table inspva --stdout raw/day1_DFOP00.raw > inspva.arrows
```

### `export`

Writes the rows `--scope NET[/STA[/CAMP]]` selects from each `--table` of `--database` as table files in `--out-dir`, or with `--stdout` exactly one table as an Arrow stream. With the full scope, `--log-source FT.NAME` picks one stream, and a file type alone (`NOV770`) or, above Level 0, a product alone (`PRIDE`, `RINEXQC`, `SMOOTHED`, `GNSSA`) all of its streams. `--start`/`--end`/`--day` bound the table's time column (GPS time for `gnss_observations`). `--columns` picks and orders columns.

```bash
sfg export --database gnssa_l0 --table inspva --scope cascadia-gorda/GCC1/2022_A_1065 --day 2022-06-01 --format csv --out-dir out/
```

### `rinex export`

Writes the `gnss_observations` of one stream to daily RINEX observation files in `--out-dir`, from raw NovAtel files given as arguments (all of one type, NOV000, NOV770 or QCPIN, told by their names or by `--log-source`; `--settings` required) or from a catalog (`--catalog`, `--database`, the full `--scope`; `--start`/`--end`/`--day` limit it, in GPS time). The same Level 0 rows give the same RINEX from either source. Epochs from all files are merged, ordered and de-duplicated, cycle slips are flagged from the receiver lock times (RINEX LLI bit 0), epochs are optionally decimated (`--modulo-ms`), and each day is written. Logs with no time fix are dropped. A RINEX file is one antenna's stream: NOV770 needs `--log-source` to pick the log type and antenna, e.g. `NOV770.RANGECMP5B_1`; without it, several streams are a usage error (exit 2) naming them, and nothing is written.

`--hatanaka` writes each file Hatanaka-compressed (`.crx`), `--gzip` (`-z`) gzipped (`.rnx.gz`), both `.crx.gz`. `--qc` quality-checks each file written, before it is compressed, and writes the QC outputs in `--out-dir` too (see `rinex qc`): a bare `--qc` is `--qc=report`, and other values are joined with `=` (`--qc=table`, `--qc=both,catalog`). `--qc=catalog` writes into `--qc-database` of `--qc-catalog` (default: the source catalog); `table` and `catalog` need `--scope`.

```bash
sfg rinex export --log-source NOV770.RANGECMP5B_1 --settings settings.json --out-dir rinex/ raw/*NOV770.raw
sfg rinex export --database gnssa_l0 --scope cascadia-gorda/GCC1/2022_A_1065 --log-source NOV770.RANGECMP5B --day 2022-06-01 --out-dir rinex/
sfg rinex export --database gnssa_l0 --scope cascadia-gorda/GCC1/2022_A_1065 --log-source NOV770.RANGECMP5B --hatanaka --gzip --qc=both,catalog --qc-database gnssa_l1 --out-dir rinex/
```

### `rinex qc`

Quality-checks each RINEX observation file given, once, and writes what `--output` asks for (comma-separated; default `report`):

| Output | What is written |
|---|---|
| `report` | The full report of each file (header, epoch summary, per-satellite multipath and SNR, slip counts, every data gap) as `[<file-prefix>_]<RINEX name>.qc.json`, or `.qc.txt` with `--report-format text`, beside the RINEX file or in `--out-dir` |
| `table` | The `rinex_qc` rows of all the files, one per file and satellite, as one table file in `--out-dir`, named as `export` names it (`--table-format parquet\|csv\|arrow`), or with `--stdout` as one Arrow stream |
| `catalog` | The same rows into the `rinex_qc` table of `--database`, a Level 1 database of `--catalog`; checking a file again replaces its rows |

`both` is `report,table`. The rows' stream is `NET.STA.CAMP.RINEXQC.FILE_TYPE.NAME`, so `table` and `catalog` need `--scope` and `--log-source`, the stream the RINEX was written from; neither is read from a file name. A file that fails is reported and the rest are still checked (exit 3). Nothing is printed on standard output; the Result (`--result`) holds every full report under `qc`. The files must be plain RINEX: decompress `.crx` and `.gz` files with `convert` first.

```bash
sfg rinex qc rinex/*.rnx
sfg rinex qc --output both,catalog --database gnssa_l1 --scope cascadia-gorda/GCC1/2022_A_1065 --log-source NOV770.RANGECMP5B --out-dir qc/ rinex/*.rnx
```

### `convert`

`--to-crinex` Hatanaka-compresses RINEX observation files (`--gzip`, `-z`, also gzips them) and `--to-rinex` (`-d`) decompresses CRINEX; a `.gz` input is read as gzip. Each output keeps its input's name with `.rnx` and `.crx` swapped and `.gz` added or removed, beside its input or in `--out-dir`; `--stdout` writes the one file given to standard output.

```bash
sfg convert --to-crinex --gzip rinex/*.rnx
sfg convert -d --out-dir rinex/ archive/*.crx.gz
```

### Jobs

Every run of a verb is one **Job**: a document with a `source` (what is read), a `select` (what is kept) and a `sink` (where it is written). A verb fills a Job from its flags and the catalog configuration and runs it; `sfg run -f JOB` runs the document itself, JSON or YAML, and `-f -` reads it on standard input. A Job carries its catalogs whole (type, warehouse, database, schema, location), so `run` reads no configuration and a Job means the same on any machine.

```bash
sfg plan export --catalog local --database gnssa_l0 --table inspva --scope cascadia-gorda/GCC1/2022_A_1065 --out-dir out/ > job.yaml
sfg run -f job.yaml --result result.json
sfg plan --command -f job.yaml      # the long-form verb command of a Job
```

```yaml
apiVersion: sfg/v1
source: {kind: iceberg, paths: null, file_types: null, read_as: "", catalog: {name: local, type: local, uri: "", warehouse: /data/warehouse, region: "", catalog_id: "", properties: null, database: gnssa_l0, schema: gnssa_l0, location: ""}}
select: {scope: cascadia-gorda/GCC1/2022_A_1065, tables: [inspva], log_sources: null, window: null, columns: null}
sink: {kind: files, catalog: null, dir: out/, format: parquet, prefix: "", rinex: null, qc: null}
```

| Source | Sink | Verb |
|---|---|---|
| `raw` | `iceberg` | `ingest` |
| `arrow` (standard input) | `iceberg` | `ingest --stdin` |
| `raw` | `files`, `arrow` (standard output) | `parse` |
| `iceberg` | `files`, `arrow` | `export` |
| `raw`, `iceberg` | `rinex` | `rinex export` |
| `rinex` | `rinex` | `convert` |
| `rinex` | `qc` | `rinex qc` |

- **`run` infers nothing.** A Job states every key: `null`, or `""` for text, where the run does not use one (`exec` alone is optional). A missing or unknown key, a pair not in the table, or a `rinex` sink without its one log source is exit 2. `sfg schema job` prints the JSON Schema.
- **`sfg plan VERB ...`**, or `--plan` on a verb, prints the verb's Job and runs nothing; `plan --command` prints the long-form command instead. The Result of every run holds both: `command` and `job`.
- **What a verb infers** is logged, listed in the Result under `inferred`, and written as a comment at the top of a planned Job: the catalog when only `--database` is given (the configuration's default), `--qc-catalog` (the source catalog), the direction of `convert` (from the files' names), a placeholder scope for `rinex export` of raw files, and the one stream `rinex export` finds without `--log-source`.
- **`--strict`**, or `SFG_STRICT=1`, makes each of those a usage error, and requires the configuration from `--config` rather than `$SFG_CONFIG`.
- In a Job, `sink.dir: "-"` is standard output where one file can go there (`convert --stdout`, `rinex qc --stdout`), `source.read_as` reads every named file as one type (`parse` with exactly one `--file-type`), `select.window` is `{start, end}` in RFC 3339, and `sink.rinex.compression` is `none`, `crx`, `gz` or `crx.gz` (for `convert`, `none` decompresses).

### `iceberg build`

Creates every database and table the SFG catalog declares (`gnssa_l0`, `gnssa_l1`, `gnssa_l2`), or those of `--database`, in a configured catalog; a catalog that names its databases builds those. Existing tables gain the columns their definitions added; nothing is dropped, so running it again changes nothing. It then records the catalog's inventory (see below). `ingest` also creates the tables it writes.

### Catalogs

Catalogs use the SFG YAML file selected by `--config` or exported `SFG_CONFIG`; without one, the commands that use a catalog are a usage error. `--catalog` takes the name of a configured `local`, `glue`, `rest`, or `sql` catalog, and `--database` the name of one of its databases: a key of its `databases`, or with none listed a schema name (`gnssa_l0`). Cloud credentials come from provider chains, not the YAML. See the [catalog tutorial](../../examples/iceberg-catalog-and-ingest.md#5-add-named-catalogs-to-the-configuration-file).

```yaml
default: local-dev
catalogs:
  local-dev:
    type: local
    warehouse: ./warehouse
    databases:
      dev_gnssa_l0: {schema: gnssa_l0}
```

A Glue catalog holds every database of the AWS account and region, so an SFG catalog in Glue is identified by its warehouse, the S3 root its databases lie under (e.g. `s3://test-sfg-api/sfg-dev/`). A Glue entry needs `warehouse`. Without `databases` mappings, each schema's database is the one named after it, with any prefix (`dev_gnssa_l0`), whose location lies under the root, so the root alone finds `dev_` databases. `iceberg build` creates new Glue databases with their location under the root. A schema whose plain name belongs to another root needs a `databases` mapping (e.g. `dev_gnssa_l0`) before its first build.

`sfg catalog refresh [CAT]` connects to a catalog, local or remote (Glue, REST), and only reads it. It records the SFG databases it holds under the entry's `inventory`, and prints one line per table. A database is recorded if it is named after an SFG schema, with any prefix such as `dev_`, or is mapped in `databases`; for Glue, only if it also lies under the warehouse root. Each database records its `schema`, `prefix` and `location`. Each table records its `location`, its current `metadata` file (open it directly with DuckDB `iceberg_scan` or pyiceberg `StaticTable`), `format_version`, `snapshot_id`, `updated`, `rows`, `data_files` and `bytes`. `iceberg build` records it too. The inventory is a record: nothing connects through it, `catalog set` removes it, and it is stale after an ingest until the next refresh.

## Python Usage

The Python client is `earthscope_sfg_tools.sfg.Sfg`. A platform wheel (built by `hatch_build.py`, or `scripts/build_wheels.sh` for every platform) bundles the binary at `earthscope_sfg_tools/bin/sfg`. `find_binary` looks for it in this order: `$SFG_BINARY`, the wheel's bundled binary, `src/go/build/sfg_<os>_<arch>` in a source checkout (`make`, or `pixi run build-go`), then `sfg` on `PATH`.

```python
from earthscope_sfg_tools.sfg import Catalog, Sfg

client = Sfg(Catalog.local("./warehouse"))
obs = client.parse_table("data/", scope="NET/STA/CAMP", table="gnss_observations")
client.ingest("data/", scope="NET/STA/CAMP")
inspva = client.read_table("NET/STA/CAMP", "inspva")
```

## Troubleshooting

### Binary not found
If you get `BinaryNotFoundError`, ensure:
1. The binary is built in `src/go/build/`, the package was installed from a platform wheel (one built with Go on the `PATH`), or `SFG_BINARY` points at it
2. The binary matches your platform (check with the `file` command)

## Architecture

- **cmd/sfg/**: the `sfg` binary: CLI entry point and one file per command
- **pkg/fileparse/**: raw-file parsers, one `Parse` per file type returning a `fileparse.ParseResults` (rows by type and log source), registered per (file type, Level 0 table) in `pkg/fileparse/registry`; `pkg/fileparse/log_sources.md` maps file types to log sources and tables
- **pkg/fileid/**, **pkg/schema/**, **pkg/earthscope/**: identity types and every file type, log type and log source name; the table-definition types, Arrow builder and the tables themselves (a Go struct and definition per table); the catalog's databases and refs
- **pkg/storage/**: the `Reader`/`Writer` contract and its backends: `raw`, `files` (CSV/Parquet/Arrow), `rinex` (the RINEX Writer: ordering, de-duplication, decimation, day split, naming and writing of daily files) and `iceberg` (Local, Glue or a configured catalog)
- **pkg/convert/**: `convert.Run` (one Reader to one Writer), the `--result` document and exit codes
- **pkg/rinexqc/**: RINEX quality-check analysis behind `sfg rinex qc`
- **Makefile**: Build with platform detection

See [ARCHITECTURE.md](ARCHITECTURE.md) for the layers, the import rules and how to declare a table.
