# models

`earthscope_sfg_tools.sfg.models`

The values the SDK passes to and gets back from ``sfg``.

``Result`` and its parts mirror the JSON that ``sfg convert`` and
``sfg iceberg ingest|export`` write with ``--result`` (``pkg/convert/result.go``)
field for field. The SDK adds ``exit_code`` and ``argv`` to every Result, and
builds one itself for the commands that write none (``rinex``, ``crinex``).

## class `Catalog`

An Iceberg catalog as the CLI names it.

``name`` is ``local``, ``glue`` or a catalog in the SFG configuration file
``config``. ``warehouse`` is the directory for ``local`` and otherwise
overrides the configured one. ``database_prefix`` selects development
databases such as ``dev_gnssa_l0``. The SDK never reads ``$SFG_CONFIG``:
a configured catalog needs ``config``.

**Fields**

| Name | Type | Description |
|---|---|---|
| `name` | `str` |  |
| `warehouse` | `str \| Path \| None` |  |
| `database_prefix` | `str \| None` |  |
| `config` | `str \| Path \| None` |  |

**Methods**

### `Catalog.flags(self) -> 'list[str]'`

The CLI flags that name this catalog.


## class `Endpoint`

_No docstring._

**Fields**

| Name | Type | Description |
|---|---|---|
| `kind` | `str` |  |
| `uri` | `str` |  |
| `uris` | `list` |  |
| `catalog` | `Union` |  |
| `tables` | `list` |  |
| `types` | `list` |  |
| `table_format` | `Union` |  |

## class `Error`

_No docstring._

**Fields**

| Name | Type | Description |
|---|---|---|
| `stage` | `str` |  |
| `subject` | `Union` |  |
| `message` | `str` |  |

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

## class `Result`

What one ``sfg`` run did.

``ok`` is False when some inputs failed (exit 3); usage and fatal errors
raise instead of returning a Result.

**Fields**

| Name | Type | Description |
|---|---|---|
| `schema_` | `int` |  |
| `command` | `str` |  |
| `ok` | `bool` |  |
| `source` | `Union` |  |
| `sink` | `Union` |  |
| `scope` | `Union` |  |
| `selection` | `Union` |  |
| `inputs` | `list` |  |
| `streams` | `list` |  |
| `outputs` | `list` |  |
| `errors` | `list` |  |
| `exit_code` | `int` |  |
| `argv` | `list` |  |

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


## class `Selection`

_No docstring._

**Fields**

| Name | Type | Description |
|---|---|---|
| `log_source` | `Union` |  |
| `start` | `Union` |  |
| `end` | `Union` |  |
| `columns` | `list` |  |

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
