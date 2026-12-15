# sv3_level0_operations

`earthscope_sfg_tools.sonardyne_tools.sv3_level0_operations`

Level 0 parsers for Sonardyne SV3 event logs (DFOP00 JSONL and QCPIN JSON).

Each SV3 event carries several observation blocks, so one source file feeds
three Level 0 tables: travel times (range + interrogation events), GNSS
antenna positions (``GNSS`` block) and attitude (``AHRS`` block).

Unlike :mod:`.sv3_operations`, these parsers keep the raw two-way range
and do not require a ``NOV_INS`` block: travel-time correction and QC
belong to Level 1. Each ``*_to_*`` function returns a ``pyarrow.Table``
matching the Iceberg table definition in
:mod:`earthscope_sfg_tools.datamodels.iceberg.schemas`.

## `ahrs_rows(events: collections.abc.Iterable[earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneInterrogationEvent | earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneRangeEvent]) -> list[dict[str, typing.Any]]`

Extract one row per distinct AHRS time from the events' AHRS blocks.

## `antenna_position_rows(events: collections.abc.Iterable[earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneInterrogationEvent | earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneRangeEvent]) -> list[dict[str, typing.Any]]`

Extract one row per distinct GNSS fix time from the events' GNSS blocks.

## `dfop00_to_attitude_ahrs(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `dfop00_to_gnss_antenna_positions(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `dfop00_to_travel_times(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `qcpin_to_attitude_ahrs(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `qcpin_to_gnss_antenna_positions(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `qcpin_to_travel_times(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope) -> pyarrow.lib.Table`

_No docstring._

## `read_dfop00_events(source: str | pathlib.Path) -> list[earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneInterrogationEvent | earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneRangeEvent]`

Read a DFOP00 JSONL file into SV3 events, skipping invalid lines.

## `read_qcpin_events(source: str | pathlib.Path) -> list[earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneInterrogationEvent | earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneRangeEvent]`

Read a QCPIN JSON file into SV3 events: its interrogation, then its ranges.

Blocks that fail model validation are skipped. Falls back to latin-1 when
the file is not valid UTF-8.

## `travel_time_rows(events: collections.abc.Iterable[earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneInterrogationEvent | earthscope_sfg_tools.datamodels.observationdata.parsing.sv3_models.SonardyneRangeEvent]) -> list[dict[str, typing.Any]]`

Pair each range event with the most recent preceding interrogation.

Range events with no preceding interrogation are dropped.

## `unix_to_utc(seconds: decimal.Decimal | float) -> datetime.datetime`

Convert SV3 ``time.common`` UNIX seconds to an aware UTC datetime (µs).

Uses a local Decimal context because ``datamodels.observationdata.constants``
sets the global precision to 10 digits, which would round a UNIX time to
whole seconds.
