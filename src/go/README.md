# Go Utilities for EarthScope SFG Tools

This directory builds `sfg`, a single Go binary for converting NovAtel GNSS data to RINEX and Level 0 tables. The Python package bundles it in its wheel.

## Building

### Prerequisites

- **Go** (version in `go.mod`)

The binary is pure Go (no CGO), so it needs no C compiler or shared libraries at build or run time.

### Quick Start

```bash
cd src/go/
make build
```

The binary is written to `src/go/build/sfg_<os>_<arch>`. Its commands:

- `rinex`: the `gnss_observations` of one stream to daily RINEX observation files, from raw NovAtel files of one `--type` (NOV000, NOV770 or QCPIN; `--source raw`, the default) or from an Iceberg catalog (`--source iceberg` with `--scope`, `--catalog`, `--warehouse`; `--day` limits it to one GPS day). The same Level 0 rows give the same RINEX from either source. Epochs from all files are merged, ordered and de-duplicated, cycle slips are flagged from the receiver lock times (RINEX LLI bit 0), epochs are optionally decimated (`--modulo`), and written one file per day to `--out`. Logs with no time fix are dropped. A RINEX file is one antenna's stream: NOV770 needs `--log-source` to pick the log type and antenna, e.g. `RANGECMP5B` or `RANGECMP5B_1`; without it, several streams are a usage error (exit 2) naming them, and nothing is written:

  ```bash
  sfg rinex --type NOV770 --log-source RANGECMP5B_1 --settings settings.json --out rinex/ raw/*NOV770.raw
  sfg rinex --source iceberg --scope cascadia-gorda/GCC1/2022_A_1065 --type NOV770 --log-source RANGECMP5B --out rinex/
  ```
- `convert`: one source to one sink, every part stated with its own flag. So far: `--source iceberg` (any catalog table, selected by scope, file type, log source and time window) or `--source raw` (raw files of the given types through the Level 0 parsers) to `--sink files` (Parquet, CSV or Arrow) or `--sink iceberg` (re-runs replace rather than duplicate). An Iceberg source with an Iceberg sink copies tables between catalogs, e.g. to sync a local warehouse with a cloud one. `--source-uri` repeats (or takes a shell glob's matches). `--result` writes a JSON record of the run; exit codes are 0 ok, 1 fatal, 2 usage, 3 partial. See `plans/sfg-convert-cli.md`.
- `iceberg ingest`, `iceberg export`: the everyday catalog paths, with the catalog's configuration filled in. `--catalog` defaults to the iceberg-go `default-catalog` and `--warehouse` to its configured warehouse. `ingest` takes raw files, globs or campaign directories as arguments and tells each file's type by its name (files of no type are listed as skipped); `export` writes tables to Parquet, CSV or Arrow files in `--out`. `ingest` parses `--workers` files at once (default: one per CPU) and writes each file as one snapshot that replaces only its own streams' time span. For example:

  ```bash
  sfg iceberg ingest --scope cascadia-gorda/GCC1/2022_A_1065 raw/*
  sfg iceberg export --scope cascadia-gorda/GCC1/2022_A_1065 --table inspva --out out/
  ```
- `level0 rinex`: `sfg rinex --source iceberg` with the scope as `--network`, `--station`, `--campaign` (and `--day` for one GPS day)
- `rnxqc`: RINEX observation quality check
- `crinex`: Hatanaka (CRINEX) compression and decompression

Run `sfg <command> --help` for each command's flags.

Iceberg catalogs are configured the iceberg-go way ([configuration](https://go.iceberg.apache.org/configuration.html)). `--catalog`, `--source-catalog` and `--sink-catalog` take `local`, a warehouse directory with an SQLite `catalog.db`, or the name of a catalog in `.iceberg-go.yaml` (in `$GOICEBERG_HOME`, else the home directory): a `rest`, `glue`, `sql` or `hadoop` catalog over `s3://`, `gs://` or `abfs[s]://` storage. Credentials come from each cloud's default chain (`AWS_REGION`/profile, GCP application default credentials, Azure default credentials).

```yaml
default-catalog: sfg
catalog:
  sfg:                      # AWS Glue over S3
    type: glue
    warehouse: s3://bucket/prefix
  sfg-rest:                 # any Iceberg REST catalog (Polaris, Unity, Lakekeeper, BigLake, ...)
    type: rest
    uri: https://catalog.example.org/api/catalog
    credential: client-id:client-secret
    warehouse: sfg
```

## Python Usage

Building the wheel (`pip install .`, or `pixi run build-go`) compiles the binary and bundles it with the package. The Python wrappers find it with `go_utils.find_binary`:

```python
from earthscope_sfg_tools.novatel_tools.novatel_to_rinex_operations import nov0002rnx
from earthscope_sfg_tools.novatel_tools.novatel_level0_operations import nov000_to_level0
from earthscope_sfg_tools.rinex_tools.crinex import crinex_compress
from earthscope_sfg_tools.rinex_tools.quality_control import rnxqc
```

## Troubleshooting

### Binary not found
If you get `BinaryNotFoundError`, ensure:
1. The binary is built in `src/go/build/`, or the package was installed from a wheel built with Go on the `PATH`
2. The binary matches your platform (check with the `file` command)

## Architecture

- **cmd/sfg/**: the `sfg` binary: CLI entry point and one file per command
- **pkg/fileparse/**: raw-file parsers, one `Parse` per file type returning a `parsed.ParseResults` (rows by type and log source), registered per (file type, Level 0 table); `pkg/fileparse/log_sources.md` maps file types to log sources and tables
- **pkg/edid/**, **pkg/schema/**, **pkg/earthscope/**: identity types; the generic table-definition types and Arrow builder; EarthScope's tables (a Go struct per table), databases, log sources and file types
- **pkg/storage/**: the `Reader`/`Writer` contract and its backends: `raw`, `files` (CSV/Parquet/Arrow), `rinex` (the RINEX Writer: ordering, de-duplication, decimation, day split, naming and writing of daily files) and `iceberg` (Local, Glue or a configured catalog)
- **pkg/convert/**: `convert.Run` (one Reader to one Writer), the `--result` document and exit codes
- **pkg/rinexqc/**: RINEX quality-check analysis behind `sfg rnxqc`
- **Makefile**: Build with platform detection

See [ARCHITECTURE.md](ARCHITECTURE.md) for the layers, the import rules and how to declare a table.
