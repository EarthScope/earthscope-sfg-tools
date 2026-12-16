# Creating an Iceberg catalog and ingesting data

This example registers a local catalog, ingests raw files into it, and exports
rows. It also shows how to use AWS Glue.

Build the binary as described in the [Go README](../src/go/README.md) and
put it on your `PATH` as `sfg`, or replace `sfg` below with its full path.
The examples use the campaign `cascadia-gorda/GCC1/2025_A_1126`, stored in
`~/data/cascadia-gorda/GCC1/2025_A_1126` with raw files under `raw/` and
unpacked QC tarballs under `qc/`. Change the scope and paths to match your
data.

## 1. Register a local catalog

Every command that uses a catalog finds it in the SFG catalog file: YAML,
selected by `--config PATH` or, if that flag is absent, the exported
`SFG_CONFIG` environment variable. It is separate from iceberg-go's
configuration. A local catalog is an SQLite catalog and table data in a
warehouse directory; no server or credentials are needed.

```bash
export SFG_CONFIG="$HOME/sfg-catalogs.yaml"
sfg catalog add local-dev --type local --warehouse "$HOME/sfg/warehouse"
sfg catalog default local-dev
sfg catalog list
```

`SFG_CONFIG=$(realpath sfg_iceberg.yaml)` by itself is a shell assignment;
use `export SFG_CONFIG="$(realpath sfg_iceberg.yaml)"` to pass it to `sfg`.
For a file that does not exist yet, use an absolute path without `realpath`.
An explicit `sfg --config PATH ...` overrides the environment variable.
The catalog commands edit the YAML; they do not create or alter tables.
(`sfg catalog refresh` connects to the catalog, but only to read it.)

Commands name the catalog with `--catalog` (left out, the default one) and
one of its databases with `--database`. With no `databases` listed under the
entry, the databases are named after the SFG schemas: `gnssa_l0`, `gnssa_l1`,
`gnssa_l2`. `--catalog local-dev:gnssa_l0` is shorthand for the two flags,
and `--catalog local-dev:gnssa_l0:inspva` also gives `--table`.

Building the databases first is optional, since ingest creates the tables it
writes:

```bash
sfg iceberg build --database gnssa_l0,gnssa_l1
```

Omit `--database` to build all declared databases; for a catalog with
database mappings (section 5), only the mapped databases are built. Existing
tables are not dropped; missing tables and added columns are created.

## 2. Ingest the campaign

```bash
sfg ingest --database gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --result ingest-result.json \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126"
```

A directory is searched recursively, so the campaign directory covers both
`raw/` and the QC PIN files (`*.pin`) under `qc/<tarball>/`. Each file's type
is told by its name: files whose names match a recognised pattern are read
and other files are ignored; nothing outside the paths you give is read, and
symlinked directories are not followed. Pass `raw` alone to leave out the QC
PIN files. The scope stamps every parsed row; it is not inferred from the
directory. Files are parsed in parallel, one per CPU by default;
`--workers N` changes that.

To limit the file types or tables, use `--file-type` or `--table`:

```bash
sfg ingest --database gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --file-type DFOP00,NOV000 --table inspva \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126/raw"
```

For one stream, give its log source, `FILE_TYPE.NAME`:

```bash
sfg ingest --database gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --log-source NOV000.INSPVAA \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126/raw"
```

Individual files and shell-expanded globs are also accepted:

```bash
sfg ingest --database gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126/raw/"*DFOP00.raw
```

Each file replaces its streams' rows over its time span, so ingesting the
same files again does not duplicate those rows. The files of one run are
committed together, one snapshot per table (several for a very large one),
so the tables are complete when the command ends, not file by file.
Failures are logged; `--result`
writes a JSON record of the command, inputs, outputs, and errors.

### Level 1 and Level 2

A Level 0 database takes raw files. Above Level 0 nothing is told by name:
give exactly one `--table` of the database.

| Database | `--table` | Files read | Stream |
|---|---|---|---|
| `gnssa_l1` | `gnss_antenna_positions_ppp` | PRIDE kin files, `kin_*` | `NET.STA.CAMP.PRIDE` |
| `gnssa_l1` | `rinex_qc` | RINEX 3 observation files, `*O.rnx` (quality-checked) | `NET.STA.CAMP.RINEXQC` |
| `gnssa_l1`, `gnssa_l2` | any other table | Parquet or CSV files of that table, as they are | as written in the file |

A named file is read as that table whatever its name. A directory gives the
files matching the table's pattern: `kin_*`, `*O.rnx`, or `*.parquet` and
`*.csv`.

```bash
sfg ingest --database gnssa_l1 --table gnss_antenna_positions_ppp \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --log-source NOV770.RANGECMP5B_1 \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126/intermediate"

sfg ingest --catalog local-dev:gnssa_l2:gnssa_garpos \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  "$HOME/sfg/products/garpos"
```

- Above Level 0, `--log-source FILE_TYPE.NAME` is optional. It records the
  Level 0 stream the product was built from, so the stream becomes
  `NET.STA.CAMP.PRODUCT.FILE_TYPE.NAME`. Rows of one stream replace each
  other over their time span. Without it, the products of two antennas for
  the same time overwrite each other; with it, they are kept apart.
- Each kin file's per-epoch `wrms` (mm) comes from the `res_*` file PRIDE
  writes beside it; without one, `wrms` is null.
- A table file fails, and nothing from it is written, if any row's
  `stream_edid` is not of `--scope`, or names a source stream other than
  `--log-source`.
- RINEX 2 short names (`*.26o`) and Hatanaka-compressed files are not
  recognised by a directory search; name them to read them.
- `--stdin` in place of files reads the table's rows as an Arrow IPC stream
  on standard input, for a product computed in another program. The stream
  must have exactly the table's columns and types.

## 3. Check what landed

Export `inspva` rows for one UTC day to CSV:

```bash
sfg export --database gnssa_l0 --table inspva \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --day 2025-08-22 \
  --format csv --out-dir "$HOME/sfg/check"
```

The output is one file per table, directly in `~/sfg/check`, named for the
scope, the table and the span of the rows written:
`cascadia-gorda.GCC1.2025_A_1126.inspva.20250822T0000Z-20250822T2359Z.csv`.
`--file-prefix run1` puts `run1_` in front. The default format is Parquet;
`--format arrow` is also available. `--start` and `--end` (start inclusive,
end exclusive; a date or an RFC 3339 time) select any other window.
`--columns` picks and orders the columns written, and `--result` writes a
JSON record as for ingest. `--scope` may also be a network or station alone
(`cascadia-gorda` or `cascadia-gorda/GCC1`). A table that matches no rows
writes no file, and an export to `--out-dir` in which no table has rows
fails with exit code 1. `--stdout` in place of `--out-dir` writes exactly one
table as an Arrow IPC stream on standard output, with the table's schema
even when it has no rows (exit code 0).

For one stream, give its log source; a file type alone selects all of its
streams. Either needs the full `NET/STA/CAMP` scope:

```bash
sfg export --database gnssa_l0 --table inspva \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --log-source NOV000.INSPVAA \
  --format csv --out-dir "$HOME/sfg/check-nov000"
```

## 4. Use a development Glue catalog

Glue uses the AWS account and credentials from the default AWS chain. One
Glue catalog holds every database of the account and region, so what makes a
set of databases one SFG catalog is their S3 root, the warehouse: for
example `s3://test-sfg-api/sfg-dev/`. Database names are unique across the
whole account, so a development catalog names its own databases, each mapped
to the SFG schema it holds:

```bash
sfg catalog add dev-glue --type glue --region us-east-2 \
  --warehouse s3://test-sfg-api/sfg-dev/
sfg catalog add-database dev-glue dev_gnssa_l0 --schema gnssa_l0
sfg iceberg build --catalog dev-glue
```

The build creates `dev_gnssa_l0` with its location at
`s3://test-sfg-api/sfg-dev/dev_gnssa_l0.db`. Commands name the database as
the catalog does:

```bash
sfg ingest --catalog dev-glue --database dev_gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  --result ingest-result.json \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126/raw"
```

A Glue entry with a warehouse and no `databases` finds its databases by
location instead: each schema's database is the one named after it, with any
prefix, that lies under the root, and `--database` then takes the schema name
(`gnssa_l0`). Commands fail before reading or writing anything when no
database for a schema lies under the root and a database of the plain name
belongs to another root, or when several databases for one schema lie under
the root. List the databases under `databases` in either case.

## 5. More on the configuration file

`sfg catalog add` also takes `--uri` (REST or SQL), `--region` and
`--catalog-id` (Glue), and `--property KEY=VALUE` (repeatable).
`sfg catalog add-database` takes `--location DIR|URI` to place one
database's tables outside the catalog warehouse, and
`sfg catalog show local-dev:gnssa_l0 --json` prints how a database resolves.

Alternatively, edit the SFG file directly:

```yaml
default: local-dev
catalogs:
  local-dev:
    type: local
    warehouse: ./warehouse
  dev-glue:
    type: glue
    region: us-east-2
    warehouse: s3://sfg-dev/warehouse
    databases:
      dev_gnssa_l0: {schema: gnssa_l0}
  team-rest:
    type: rest
    uri: https://catalog.example.org/api/catalog
    warehouse: sfg
```

Relative local warehouses and database locations are resolved relative to the
YAML file. A database key is its actual catalog namespace, the name
`--database` takes; `schema` selects the SFG database definition. If mappings
are present, only mapped schemas can be accessed, and each schema may occur
only once per catalog. With no `databases` entries, the SFG schema names are
used as namespaces. An optional `location` on a database overrides the
warehouse for its tables.

If `--config` or `SFG_CONFIG` names a file that does not exist, or neither
is given, every command that uses a catalog fails with exit code 2 until the
file is created (for example by `sfg catalog add`).

For Glue, use the AWS default credential chain. Do not put credentials in the
YAML; catalog properties are for non-secret settings such as
`glue.endpoint`. The supported types are `local`, `glue`, `rest`, and `sql`;
REST and SQL require `uri`, and SQL also needs suitable `sql.driver` and
`sql.dialect` properties. The available SQL drivers depend on the binary.
Set `type`, `uri`, and `warehouse` as catalog fields, not properties.
Use `sfg catalog set CAT KEY VALUE` to change a field (`type`, `uri`,
`warehouse`, `region` or `catalog_id`) or a property (`properties.KEY`), and
`sfg catalog remove CAT` to remove an entry. Editing through these commands
rewrites the whole file: comments are removed and the layout is
normalised. Keep hand-written comments in a separate copy if you need them.

### See what a catalog holds

Each catalog entry can carry an `inventory`: the SFG databases and tables the
catalog held when it was last checked. `sfg iceberg build` writes it after
building a catalog.
`sfg catalog refresh` writes it for any configured catalog, including a remote
Glue or REST one, and prints a summary:

```bash
sfg catalog refresh dev-glue
```

```text
DATABASE      SCHEMA    TABLE                       ROWS   UPDATED
dev_gnssa_l1  gnssa_l1  gnss_antenna_positions_ppp  empty  2026-12-14T22:04:32Z
dev_gnssa_l1  gnssa_l1  rinex_qc                    25     2026-12-14T22:04:33Z
```

`refresh` only reads the catalog, using the same credential chain as the other
commands. It records the namespaces that hold an SFG schema: those named after
the schema, with or without a prefix such as `dev_`, and those mapped under
`databases`. For Glue it keeps only the ones under the entry's warehouse
root, so each Glue entry lists its own catalog and not the rest of the
account. A Glue entry therefore needs its `warehouse`. The YAML then
holds, for each table, what another tool needs to open it:

```yaml
catalogs:
  dev-glue:
    type: glue
    region: us-east-2
    warehouse: s3://sfg-dev/warehouse
    inventory:
      refreshed: 2026-12-14T22:04:33Z
      databases:
        dev_gnssa_l1:
          schema: gnssa_l1
          prefix: dev_
          tables:
            rinex_qc:
              location: s3://sfg-dev/warehouse/dev_gnssa_l1.db/rinex_qc
              metadata: s3://sfg-dev/warehouse/dev_gnssa_l1.db/rinex_qc/metadata/00001-....metadata.json
              format_version: 2
              snapshot_id: 7922516844145993325
              updated: 2026-12-14T22:04:33.191Z
              rows: 25
```

- `metadata` is the table's current metadata file. DuckDB's `iceberg_scan`
  and pyiceberg's `StaticTable` can open it directly, without the catalog.
- `rows` comes from the current snapshot's summary. A table with no snapshot
  has no `snapshot_id` and shows `empty`.
- `undeclared: true` marks a table that is not in the SFG schema, and `error`
  marks one that could not be loaded.

The inventory is a record, not configuration. Commands connect through the
entry's own fields and `databases`, never through `inventory`. It goes stale
as soon as rows are ingested, so run `refresh` again to update it.
`sfg catalog set` removes it, because a changed connection makes it describe
another catalog.

## Run it again as a Job

Every run of a verb is one Job: a document that says what is read, what is
kept and where it is written, with the catalog copied in whole. `sfg plan`
prints the Job of a verb without running it, and `sfg run -f` runs one:

```bash
sfg plan ingest --catalog local --database gnssa_l0 \
  --scope cascadia-gorda/GCC1/2025_A_1126 \
  "$HOME/data/cascadia-gorda/GCC1/2025_A_1126" > ingest.yaml
sfg run -f ingest.yaml --result ingest-result.json
```

`run` reads no configuration and infers nothing, so the Job does the same on
another machine or in a pipeline. A verb does infer a little for a person at
a terminal, such as the default catalog when `--catalog` is left out, as step
2 does; each inferred value is logged, and `--strict` (or `SFG_STRICT=1`)
refuses them instead.

## Results and limitations

Every verb logs its long-form command line before it runs.
`--result PATH` writes a JSON record of the run, with that command line,
the Job, what was inferred, its status and exit code; `--result -` writes it
to standard output.
The exit codes are:

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Fatal error, including an export to `--out-dir` that matches no rows |
| 2 | Invalid or missing arguments |
| 3 | Partial: some inputs failed and the others were done |

`sfg ingest` is the only way rows enter a catalog; `sfg parse` and
`sfg export` write files or a stream only. See `sfg --help` and each
command's `--help` for the available commands and options, and
`sfg schema job` for the Job document `sfg plan` writes and `sfg run` takes.
From Python, `earthscope_sfg_tools.sfg.Sfg` runs the same commands.
