# soundspeed_level0_operations

`earthscope_sfg_tools.seafloor_site_tools.soundspeed_level0_operations`

Level 0 parsers for sound speed profiles (CTD casts and Sea-Bird files).

Each parser returns a ``pyarrow.Table`` matching the ``sound_speed`` Iceberg
table definition.

Neither file format carries a reliable cast time, so the caller supplies
``cast_time``; every row of a profile gets the same time.

## `ctd_to_sound_speed(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, cast_time: datetime.datetime) -> pyarrow.lib.Table`

Parse a headerless two-column CTD file (comma- or whitespace-separated).

Depths are logged negative-down and flipped to positive-down. Unlike
:func:`.soundspeed_operations.ctd_to_svp_v1`
/ ``_v2``, the profile is not extrapolated or jittered: Level 0 stores
the cast as measured.

## `seabird_to_sound_speed(source: str | pathlib.Path, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, cast_time: datetime.datetime) -> pyarrow.lib.Table`

Parse a Sea-Bird SVP file (data after ``*END*``) into the sound_speed table.
