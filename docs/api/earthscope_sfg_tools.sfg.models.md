# models

`earthscope_sfg_tools.sfg.models`

The values the SDK passes to and gets back from ``sfg``.

``Result`` and its parts mirror the JSON that every ``sfg`` command that does
work writes with ``--result`` (``pkg/convert/result.go``), field for field.
The SDK builds one itself only when ``sfg`` wrote none (it crashed, or could
not read its flags).

## class `Catalog`

A catalog of an SFG catalog configuration file.

``config`` is the YAML file (``sfg catalog add`` writes one) and ``name``
one of its catalogs; ``None`` is its default. The SDK never reads
``$SFG_CONFIG``. Methods name the database to use (``gnssa_l0``, or the
name the catalog gives it, such as ``dev_gnssa_l0``).

**Fields**

| Name | Type | Description |
|---|---|---|
| `config` | `str \| Path` |  |
| `name` | `str \| None` |  |

**Methods**

### `Catalog.flags(self) -> 'list[str]'`

The CLI flags that name this catalog.


## class `Error`

_No docstring._

**Fields**

| Name | Type | Description |
|---|---|---|
| `stage` | `str` |  |
| `subject` | `Union` |  |
| `message` | `str` |  |

## class `Inferred`

A value ``sfg`` filled in for a flag that was not given.

**Fields**

| Name | Type | Description |
|---|---|---|
| `flag` | `str` |  |
| `value` | `str` |  |
| `from_` | `str` |  |

## class `Input`

One input file and what became of it: ``ok``, ``skipped`` or ``failed``.

**Fields**

| Name | Type | Description |
|---|---|---|
| `path` | `str` |  |
| `type` | `str` |  |
| `status` | `str` |  |
| `error` | `Union` |  |

## class `Output`

One thing written: a file (``path``) or an Iceberg commit (``table``).

**Fields**

| Name | Type | Description |
|---|---|---|
| `kind` | `str` |  |
| `path` | `Union` |  |
| `table` | `Union` |  |
| `rows` | `int` |  |
| `bytes` | `Union` |  |

## class `QcOptions`

What to write of the quality check of RINEX files.

``output`` is any of ``report`` (the full report of each file, as
``<RINEX name>.qc.json`` or ``.qc.txt``), ``table`` (the ``rinex_qc``
rows of all the files, as one table file) and ``catalog`` (those rows
into the ``rinex_qc`` table of ``database``, a Level 1 database of the
client's catalog); ``both`` is ``report`` and ``table``. ``table`` and
``catalog`` need the scope and the log source the RINEX was written
from.

**Fields**

| Name | Type | Description |
|---|---|---|
| `output` | `str \| tuple[str, ...]` |  |
| `report_format` | `str` |  |
| `table_format` | `str` |  |
| `database` | `str \| None` |  |

**Methods**

### `QcOptions.flags(self) -> 'list[str]'`

The CLI flags of the two formats.


## class `Result`

What one ``sfg`` run did.

``command`` is the run as a long-form shell command line, to read or
re-run, and ``job`` the same run as a Job document, which
:meth:`Sfg.run` runs again. ``status`` is ``ok``, or ``partial`` when some inputs failed
(exit 3); ``usage`` and ``failed`` runs raise, with the Result on the
exception. ``elapsed_ms`` is how long ``sfg`` took.

**Fields**

| Name | Type | Description |
|---|---|---|
| `schema_` | `int` |  |
| `command` | `str` |  |
| `status` | `str` |  |
| `exit_code` | `int` |  |
| `elapsed_ms` | `int` |  |
| `job` | `Union` |  |
| `inferred` | `list` |  |
| `inputs` | `list` |  |
| `streams` | `list` |  |
| `outputs` | `list` |  |
| `errors` | `list` |  |
| `qc` | `list` |  |

## class `RinexMetadata`

Validated, immutable metadata for any NovAtel-to-RINEX conversion.

Use ``RinexMetadata.load()`` as the single entry point regardless of
whether the source is a dict, a JSON file path, an existing instance,
or just a site code.  Call ``write()`` explicitly when a JSON file is
needed on disk (e.g. to pass to a Go binary via ``-settings``).

**Fields**

| Name | Type | Description |
|---|---|---|
| `marker_name` | `str` | Site name |
| `rinex_version` | `Union` |  |
| `rinex_type` | `Union` |  |
| `rinex_system` | `Union` |  |
| `marker_number` | `Union` |  |
| `marker_type` | `Union` |  |
| `observer` | `Union` |  |
| `agency` | `Union` |  |
| `program` | `Union` |  |
| `run_by` | `Union` |  |
| `date` | `Union` |  |
| `receiver_model` | `Union` |  |
| `receiver_serial` | `Union` |  |
| `receiver_firmware` | `Union` |  |
| `antenna_model` | `Union` |  |
| `antenna_serial` | `Union` |  |
| `antenna_position` | `Union` |  |
| `antenna_offsetHEN` | `Union` |  |

**Methods**

### `RinexMetadata.write(self, path: 'Path | str') -> 'Path'`

Serialise to JSON and return the resolved path.


## class `Scope`

A network, station and campaign: ``NET/STA/CAMP`` on the command line.

Station and campaign may be left out where a command takes a partial
scope (``export``); every command that stamps rows needs all three.

**Fields**

| Name | Type | Description |
|---|---|---|
| `network` | `str` |  |
| `station` | `str \| None` |  |
| `campaign` | `str \| None` |  |

**Methods**

### `Scope.as_columns(self, names: 'tuple[str, str, str]' = ('Network', 'Station', 'Campaign')) -> 'dict[str, str]'`

Scope values keyed by the (network, station, campaign) column names.


## class `Stream`

_No docstring._

**Fields**

| Name | Type | Description |
|---|---|---|
| `edid` | `str` |  |
| `table` | `str` |  |
| `rows` | `int` |  |
| `start` | `datetime` |  |
| `end` | `datetime` |  |
