# Python package inventory and removal candidates

Inventory date: 2026-12-16. Scope: every class, function, and method defined
in `src/earthscope_sfg_tools`, including private and nested definitions, in
the current working tree (which contains uncommitted changes). Tests, scripts,
examples, Go code, generated methods and assignments are not inventoried as
definitions. Re-exports and dynamically created callables are noted separately.
Descriptions below summarize source docstrings and implementation; they are not
a guarantee that an API works or is used.

## How to interpret removal candidates

An unreferenced symbol can still be imported by notebooks, downstream projects,
plugins, or reflection. A test proves a behavior is exercised, not that anyone
needs it. A Go operation covering a similar task is not necessarily equivalent
in format, filtering, edge cases, time handling, or metadata. Confirm
downstream requirements and compare output semantics before deletion.

### Strong candidates for discussion

1. **QCPIN to NovAtel ASCII:** [`qcpin_to_novatelpin`](../src/earthscope_sfg_tools/novatel_tools/novatel_ascii_operations.py)
   writes sorted, deduplicated raw `RANGEA` lines. Its only in-repository
   callers found are its public re-export and its test
   ([`test_qcpin_rinex.py`](../tests/test_qcpin_rinex.py)). QCPIN can instead
   produce RINEX directly through `Sfg.export_rinex` and can be ingested or
   parsed by Go, but these do **not** replace the raw ASCII output. Remove only
   if that output is unnecessary; retain direct QCPIN support. The existing
   QCPIN conversion and direct-RINEX tests both passed during this review.
2. **Broken duplicate sound-speed module:**
   [`datamodels/iceberg/parsers/sound_speed.py`](../src/earthscope_sfg_tools/datamodels/iceberg/parsers/sound_speed.py)
   duplicates functions in
   [`soundspeed_level0_operations.py`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_level0_operations.py).
   Its import currently fails because `parsers._arrow` is missing; the latter
   module imports successfully and is exercised by
   [`test_soundspeed_level0.py`](../tests/test_soundspeed_level0.py). No source
   or test caller of the broken module was found in the searches performed.
   Consider removing the broken copy after checking downstream imports; do not
   discard the remaining measured-cast functionality without a parity check.
3. **Metadata compatibility shims:**
   [`novatel_tools/utils.py`](../src/earthscope_sfg_tools/novatel_tools/utils.py)
   explicitly calls `MetadataModel`, `get_metadatav2`, `get_metadata`,
   `check_metadata_path`, `check_metadata`, `resolve_metadata`, and
   `write_metadata_json` compatibility aliases or wrappers around
   `RinexMetadata`. Some are re-exported by
   [`rinex_tools/metadata.py`](../src/earthscope_sfg_tools/rinex_tools/metadata.py).
   Consolidation is plausible given the stated low priority of backwards
   compatibility, but compare defaults, input/output shapes and error
   behavior before replacing each call.
4. **Legacy TileDB bridge and stubs:**
   [`tiledb_integration`](../src/earthscope_sfg_tools/tiledb_integration)
   includes compatibility wrappers and two dynamically generated
   `NotImplementedError` stubs, `tile2rinex` and `rinex_qc`. Its Go wrappers
   import the absent `utils.go_utils` and invoke historical TileDB commands
   absent from the current `sfg` command definitions. `tiledb` is not present
   in the declared optional dependencies; importing this package in the
   inspected Pixi environment fails earlier because `tiledb` is missing.
   Existing TileDB tests and potential downstream TileDB data/workflows mean
   removal of the **whole** package is a product decision, not a proof of
   redundancy. Iceberg is not a drop-in reader for existing TileDB arrays.
5. **Compatibility aliases:**
   [`soundspeed_operations.py`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py)
   retains `CTD_to_svp_v1` and `CTD_to_svp_v2` aliases for the lowercase
   functions. These appear specifically for backwards compatibility. Confirm
   external callers before removal.

### Investigate; not established as redundant

- **Python SV3 Level 0 parsers** in
  [`sv3_level0_operations.py`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py)
  overlap the Go DFOP00/QCPIN parser's travel-time, attitude and position
  coverage. Python tests depend on their schema and handling, including
  no-reply events. Compare outputs and use cases before replacing them.
- **Python Iceberg schemas and native reader** in
  [`datamodels/iceberg/schemas`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas)
  and [`catalog/reader.py`](../src/earthscope_sfg_tools/catalog/reader.py)
  overlap Go schemas and the SDK reader, but the catalog reader is used by
  [`catalog/posfilter.py`](../src/earthscope_sfg_tools/catalog/posfilter.py)
  and offers pandas/extra expression features with distinct time semantics.
  Avoid replacing it merely because the SDK can read Arrow.
- **SVP conversions** have genuinely different purposes: the measured
  sound-speed Level 0 path differs from CTD interpolation and extrapolation in
  [`soundspeed_operations.py`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py).
- **GNATSS posfilter export, site metadata and Sonardyne shot-data processing**
  represent workflows beyond the Go CLI wrapper. Treat their functionality
  and the models they depend on as in scope until an equivalent is established.
- [`rinex_tools/metadata.py`](../src/earthscope_sfg_tools/rinex_tools/metadata.py)
  has a separate `get_metadata` that returns a legacy nested placeholder
  shape, rather than the flat `RinexMetadata` model. Its removal would drop
  that output shape, even if the hard-coded placeholders are undesirable.

## Inventory

Each module section links to its source; symbol links point to the definition
line. Nested names use dot notation. Descriptions for undocumented definitions
are based on their bodies. Module-level constants, dataclass-generated
methods, model fields, imported symbols and aliases are not separate
definitions in this list. The inventory includes unreachable or broken code
and does not imply endorsement.

### [catalog/cli.py](../src/earthscope_sfg_tools/catalog/cli.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_export_posfilter`](../src/earthscope_sfg_tools/catalog/cli.py#L26) | function | Runs the posfilter export selected by CLI arguments. |
| [`main`](../src/earthscope_sfg_tools/catalog/cli.py#L71) | function | Defines and runs the catalog command-line interface. |

### [catalog/posfilter.py](../src/earthscope_sfg_tools/catalog/posfilter.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SolverOptions`](../src/earthscope_sfg_tools/catalog/posfilter.py#L75) | class | GNATSS solver settings an export writes to `config.yaml`. |
| [`ExportSummary`](../src/earthscope_sfg_tools/catalog/posfilter.py#L91) | class | What an export wrote, kept and dropped (also written as summary.json). |
| [`novatel_crc32`](../src/earthscope_sfg_tools/catalog/posfilter.py#L114) | function | NovAtel's CRC-32 of a log's text between '#' and '*' (zlib's CRC-32 without the initial and final inversion). |
| [`_novatel_line`](../src/earthscope_sfg_tools/catalog/posfilter.py#L120) | function | Formats a NovAtel ASCII log and appends its CRC. |
| [`_status`](../src/earthscope_sfg_tools/catalog/posfilter.py#L125) | function | Uses a nonempty status string or the supplied default. |
| [`write_inspvaa`](../src/earthscope_sfg_tools/catalog/posfilter.py#L129) | function | Write inspva rows as INSPVAA logs; returns how many GNATSS keeps. Rows without a logged status are written as UNKNOWN and so dropped. |
| [`write_insstdeva`](../src/earthscope_sfg_tools/catalog/posfilter.py#L148) | function | Write insstdev rows as INSSTDEVA logs; returns how many GNATSS keeps. |
| [`write_gps_pos_freed`](../src/earthscope_sfg_tools/catalog/posfilter.py#L166) | function | Write antenna positions as GPS_POS_FREED; rows without sigmas are dropped (GNATSS needs them). Returns (written, dropped). |
| [`inspva_positions`](../src/earthscope_sfg_tools/catalog/posfilter.py#L182) | function | `inspva` rows as antenna positions: ECEF from lat/lon/alt (WGS84, ellipsoidal height), one row per time, null sigmas (`inspva` has none; take them from :func:`insstdev_sigmas`). |
| [`_file_types`](../src/earthscope_sfg_tools/catalog/posfilter.py#L196) | function | The file type of each stream EDID (network.station.campaign.file_type.log_source). |
| [`insstdev_sigmas`](../src/earthscope_sfg_tools/catalog/posfilter.py#L201) | function | `gps` with its ECEF sigmas replaced by the INS position sigmas. |
| [`_nearest`](../src/earthscope_sfg_tools/catalog/posfilter.py#L241) | function | The row of `df` (sorted by `time`) nearest each of `times`, all null where none is within `tolerance` seconds. |
| [`internal_delays`](../src/earthscope_sfg_tools/catalog/posfilter.py#L256) | function | Each transponder's turn-around time [s] for GNATSS `internal_delay`, and warnings. |
| [`write_pxp_tt`](../src/earthscope_sfg_tools/catalog/posfilter.py#L298) | function | Write travel times as pxp_tt (J2000 transmit time, µs per transponder in `site.transponders` order, 0 = no reply): the logged range minus the trigger delay, TAT left in for GNATSS's `internal_delay`. |
| [`write_sound_speed`](../src/earthscope_sfg_tools/catalog/posfilter.py#L336) | function | Write one profile as GNATSS reads it: `depth speed`, depth negative down. |
| [`gnatss_config`](../src/earthscope_sfg_tools/catalog/posfilter.py#L345) | function | The GNATSS configuration for an export in `out_dir`. |
| [`export_posfilter`](../src/earthscope_sfg_tools/catalog/posfilter.py#L416) | function | Export a GNATSS posfilter run for `site`'s window into `out_dir`. |
| [`export_posfilter.read`](../src/earthscope_sfg_tools/catalog/posfilter.py#L475) | method / nested function | Reads one table for the requested window during export. |

### [catalog/reader.py](../src/earthscope_sfg_tools/catalog/reader.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`open_catalog`](../src/earthscope_sfg_tools/catalog/reader.py#L35) | function | Open the catalog the Go ingest writes. |
| [`stream_edid`](../src/earthscope_sfg_tools/catalog/reader.py#L70) | function | The stream EDID of a Level 0 stream: network.station.campaign.file_type.log_source. |
| [`Level0Reader`](../src/earthscope_sfg_tools/catalog/reader.py#L77) | class | Scope- and time-windowed reads of the Level 0 tables. |
| [`Level0Reader.__init__`](../src/earthscope_sfg_tools/catalog/reader.py#L86) | method / nested function | Stores the catalog and indexes Level 0 table definitions. |
| [`Level0Reader.table_def`](../src/earthscope_sfg_tools/catalog/reader.py#L90) | method / nested function | Looks up a Level 0 table definition by name. |
| [`Level0Reader.read`](../src/earthscope_sfg_tools/catalog/reader.py#L96) | method / nested function | Rows of a Level 0 table for one scope and UTC window, sorted by time. |
| [`Level0Reader._scope_filter`](../src/earthscope_sfg_tools/catalog/reader.py#L165) | method / nested function | Builds a scope expression appropriate to the table. |

### [catalog/site.py](../src/earthscope_sfg_tools/catalog/site.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`PosfilterTransponder`](../src/earthscope_sfg_tools/catalog/site.py#L20) | class | A seafloor transponder as GNATSS names and places it. |
| [`PosfilterSite`](../src/earthscope_sfg_tools/catalog/site.py#L34) | class | Everything a posfilter run needs from the site metadata. |
| [`PosfilterSite.by_mt_id`](../src/earthscope_sfg_tools/catalog/site.py#L52) | method / nested function | Transponders keyed by travel_times.MT_ID, e.g. `IR5209`. |
| [`PosfilterSite.from_metadata`](../src/earthscope_sfg_tools/catalog/site.py#L57) | method / nested function | Build the site parameters for a survey of `campaign`, or a window. |
| [`_covers`](../src/earthscope_sfg_tools/catalog/site.py#L194) | function | Whether [start, end) (open where None) overlaps the window [t0, t1). |
| [`_one`](../src/earthscope_sfg_tools/catalog/site.py#L201) | function | Requires exactly one matching item and returns it. |

### [catalog/timescales.py](../src/earthscope_sfg_tools/catalog/timescales.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_utc_index`](../src/earthscope_sfg_tools/catalog/timescales.py#L33) | function | t (datetime, Timestamp, Series or array of them) as a UTC DatetimeIndex in nanoseconds, the unit the leap table and the arithmetic below assume. |
| [`gps_minus_utc`](../src/earthscope_sfg_tools/catalog/timescales.py#L40) | function | GPS-UTC in whole seconds at UTC instant(s) t (0 before 1981-07-01). |
| [`utc_to_gps_clock`](../src/earthscope_sfg_tools/catalog/timescales.py#L45) | function | The GPS clock reading (naive) at UTC instant(s) t. |
| [`gps_week_tow`](../src/earthscope_sfg_tools/catalog/timescales.py#L51) | function | GPS week and time of week [s] at UTC instant(s) t. |
| [`utc_to_j2000`](../src/earthscope_sfg_tools/catalog/timescales.py#L58) | function | GNATSS J2000 seconds (GPS calendar since 2000-01-01T12:00) at UTC t. |
| [`as_utc`](../src/earthscope_sfg_tools/catalog/timescales.py#L63) | function | t as an aware UTC datetime; naive values and ISO strings are taken as UTC. |

### [datamodels/iceberg/parsers/sound_speed.py](../src/earthscope_sfg_tools/datamodels/iceberg/parsers/sound_speed.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_profile_rows`](../src/earthscope_sfg_tools/datamodels/iceberg/parsers/sound_speed.py#L19) | function | Converts measured depth and speed to rows at an aware cast time. |
| [`seabird_to_sound_speed`](../src/earthscope_sfg_tools/datamodels/iceberg/parsers/sound_speed.py#L28) | function | Parse a Sea-Bird SVP file (data after `*END*`) into the sound_speed table. |
| [`ctd_to_sound_speed`](../src/earthscope_sfg_tools/datamodels/iceberg/parsers/sound_speed.py#L37) | function | Parse a headerless two-column CTD file (comma- or whitespace-separated). |

### [datamodels/iceberg/schemas/_base.py](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`level_namespace`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L61) | function | Catalog namespace holding the tables of `level`, e.g. `gnssa_l0`. |
| [`Column`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L67) | class | A single table column plus the constraints enforced at ingest. |
| [`PartitionKey`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L102) | class | One partition field: a transform applied to a source column. |
| [`_identity_partitions`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L110) | function | Creates identity partition keys for column names. |
| [`Scope`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L115) | class | Partition scope stamped onto every row: Network, Station, Campaign. |
| [`Scope.as_columns`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L122) | method / nested function | Scope values keyed by the (network, station, campaign) column names. |
| [`TableDef`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L128) | class | An Iceberg table definition: name, level, ordered columns and layout. |
| [`TableDef.__post_init__`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L150) | method / nested function | Indexes columns and validates the table definition. |
| [`TableDef.__getitem__`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L170) | method / nested function | Looks up a column definition by name. |
| [`TableDef.column_names`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L174) | method / nested function | Returns the table's column names. |
| [`TableDef.namespace`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L178) | method / nested function | Catalog namespace of this table's level. |
| [`TableDef.identifier`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L183) | method / nested function | Catalog identifier `(namespace, name)`. |
| [`TableDef.qualified_name`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L188) | method / nested function | Dotted catalog name, e.g. `gnssa_l1.garpos`. |
| [`TableDef.scope_filter`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L192) | method / nested function | Row filter on this table's scope columns; `None` fields match all. |
| [`TableDef.schema`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L211) | method / nested function | The Iceberg schema, with field IDs assigned in declaration order. |
| [`TableDef.to_arrow`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L225) | method / nested function | Build an Arrow table with this table's schema from parsed rows. |
| [`TableDef.conform_arrow`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L245) | method / nested function | Conform a columnar table of parsed rows to this table's schema. |
| [`TableDef.partition_spec`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L294) | method / nested function | The partition spec built from `partition_by`. |
| [`TableDef.sort_order`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/_base.py#L310) | method / nested function | Ascending, nulls-first sort on `sort_by`; unsorted when empty. |

### [datamodels/iceberg/schemas/derived.py](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/derived.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_community_epoch_columns`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/derived.py#L84) | function | Optional antenna position and sigma columns at one epoch. |
| [`_community_attitude_columns`](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/derived.py#L109) | function | Builds community attitude columns for a labeled suffix. |

### [datamodels/metadata/community/site.py](../src/earthscope_sfg_tools/datamodels/metadata/community/site.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SFGDTSFSite`](../src/earthscope_sfg_tools/datamodels/metadata/community/site.py#L7) | class | Community-standard site metadata for a GNSS-A seafloor site. |

### [datamodels/metadata/earthscope/benchmark.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`ExtraSensors`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L16) | class | Auxiliary sensor (e.g. pressure, temperature) attached to a transponder. |
| [`BatteryVoltage`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L25) | class | Single battery-voltage reading for a transponder, with timestamp. |
| [`TAT`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L39) | class | Turn-around-time (TAT) value for a transponder, valid over a date interval. |
| [`Transponder`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L59) | class | Acoustic transponder deployed at a benchmark, with TAT history and metadata. |
| [`Transponder.get_tat_by_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L104) | method / nested function | Get the turn around time (TAT) for a given datetime. |
| [`Benchmark`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L131) | class | Seafloor benchmark: a survey-marked location hosting one or more transponders. |
| [`Benchmark.get_transponder_by_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/benchmark.py#L160) | method / nested function | Get the transponder for a given datetime. |

### [datamodels/metadata/earthscope/campaign.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`campaign_checks`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L25) | function | Checks the campaign year, interval, and vessel code for validity. |
| [`SurveyType`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L63) | class | Enumeration of supported GNSS-A survey patterns. |
| [`classify_survey_type`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L75) | function | Classifies the survey type based on the provided string. |
| [`Survey`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L110) | class | Represents a single survey within a campaign. |
| [`Survey._validate_survey_type`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L148) | method / nested function | Converts or validates the survey type. |
| [`Survey._serialize_survey_type`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L156) | method / nested function | Serializes the survey type, preserving its original input when present. |
| [`Campaign`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L163) | class | Represents a campaign, which is a collection of surveys. |
| [`Campaign.check_survey_times`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L214) | method / nested function | Checks that survey times within the campaign do not overlap. |
| [`Campaign.get_survey_by_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/campaign.py#L244) | method / nested function | Returns the survey that encompasses the given datetime. |

### [datamodels/metadata/earthscope/catalogs.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`CatalogType`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L13) | class | Distinguishes a metadata catalog from a TileDB-data catalog. |
| [`StationData`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L20) | class | TileDB URIs for one station's observation data arrays. |
| [`NetworkData`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L43) | class | A named network of stations (sites or data references). |
| [`MetaDataCatalog`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L52) | class | Top-level catalog of all networks/stations, in metadata or data mode. |
| [`MetaDataCatalog.load_data`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L61) | method / nested function | Load a data catalog from a path or dictionary. |
| [`MetaDataCatalog.load_metadata`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L109) | method / nested function | Load a metadata catalog from a path. |
| [`MetaDataCatalog.show`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L169) | method / nested function | Displays an abridged structured representation of the catalog data. |
| [`MetaDataCatalog.serialize_type`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/catalogs.py#L257) | method / nested function | Serialize the `CatalogType` enum as its string value. |

### [datamodels/metadata/earthscope/site.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`TopLevelSiteGroups`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L28) | class | Top-level collection names within a `Site` (used for generic CRUD). |
| [`SubLevelSiteGroups`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L36) | class | Nested collection names within `Site` children (campaigns/benchmarks). |
| [`import_site`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L43) | function | Import site data from a JSON file. |
| [`ReferenceFrame`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L49) | class | Geodetic reference frame used at a site over a time interval. |
| [`Site`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L71) | class | GNSS-A site: container for benchmarks, campaigns, and reference frames. |
| [`Site.export_site`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L113) | method / nested function | Write this site to `filepath` as indented JSON. |
| [`Site.from_json`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L119) | method / nested function | Load a `Site` from a JSON file at `filepath`. |
| [`Site.print_json`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L124) | method / nested function | Pretty-print this site as indented JSON to stdout. |
| [`Site.validate_components`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L128) | method / nested function | If there are no benchmarks, transponders, campaigns, or surveys, print a warning. |
| [`Site.return_tats_for_campaign`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L165) | method / nested function | Return all TATs for a given campaign |
| [`Site.run_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L196) | method / nested function | Generic add, update or delete equipment for the site |
| [`Site._new_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L225) | method / nested function | Add a new equipment to the site dictionary |
| [`Site._update_existing_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L255) | method / nested function | Update an existing equipment in the site dictionary |
| [`Site._delete_equipment`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L278) | method / nested function | Delete an equipment from the site dictionary |
| [`Site.run_sub_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L294) | method / nested function | Generic add, update or delete sub-components (e.g Transponder attached to Benchmark, Survey to campaign) for the site. |
| [`Site._new_sub_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L357) | method / nested function | Add a new sub-component (Transponder, Survey) to the site dictionary |
| [`Site._update_existing_sub_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L422) | method / nested function | Update an existing sub-component(Transponder, Survey) in the site dictionary |
| [`Site._delete_sub_component`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L471) | method / nested function | Delete a sub-component from the site dictionary |
| [`Site._serialize_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/site.py#L500) | method / nested function | Serializes a datetime in ISO format. |

### [datamodels/metadata/earthscope/utils.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`parse_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L9) | function | Parse a datetime string. |
| [`check_dates`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L39) | function | Check that the end date is after the start date. |
| [`if_zero_than_none`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L69) | function | If the value is 0, return None. |
| [`check_fields_for_empty_strings`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L90) | function | Check if the field is an empty string and replace it with None. |
| [`AttributeUpdater`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L111) | class | Mixin providing recursive `update_attributes` for Pydantic metadata models. |
| [`AttributeUpdater.update_attributes`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L114) | method / nested function | Update the class attributes based on the provided dictionary. |
| [`AttributeUpdater.set_value`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L140) | method / nested function | Set the value of an attribute and update the class instance. |
| [`only_one_is_true`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L158) | function | Check that only one of the arguments is True. |
| [`convert_to_datetime`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L174) | function | Convert ISO string format to datetime if a string is provided. |
| [`convert_custom_objects_to_dict`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L210) | function | Recursively convert custom objects in a dictionary to dictionaries. |
| [`Location`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/utils.py#L234) | class | Geographic location: latitude, longitude, and (optional) elevation. |

### [datamodels/metadata/earthscope/vessel.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`EquipmentType`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L20) | class | Identifiers for vessel equipment collections (used for generic CRUD). |
| [`AtdOffset`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L31) | class | The offset of the transducer from the GNSS antenna |
| [`GnssAntenna`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L51) | class | GNSS antenna mounted on the vessel for a given time interval. |
| [`GnssReceiver`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L73) | class | GNSS receiver installed on the vessel for a given time interval. |
| [`AcousticTransducer`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L113) | class | Acoustic transducer (transmit/receive element) deployed on the vessel. |
| [`AcousticTransceiver`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L133) | class | Acoustic transceiver (modem electronics) used to drive the transducer. |
| [`ImuSensor`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L165) | class | Inertial measurement unit installed on the vessel. |
| [`Vessel`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L185) | class | Vessel metadata: identity, deployment dates, and onboard equipment lists. |
| [`Vessel.check_required_fields`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L228) | method / nested function | Reject empty strings for the required identity fields. |
| [`Vessel.export_vessel`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L234) | method / nested function | Export vessel data to a JSON file. |
| [`Vessel.from_json`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L246) | method / nested function | Import vessel data from a JSON file. |
| [`Vessel.print_json`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L262) | method / nested function | Print the vessel data as a JSON string. |
| [`Vessel.run_equipment`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L266) | method / nested function | Add, update, or delete a survey vessel equipment. |
| [`Vessel._new_equipment`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L308) | method / nested function | Add a new survey vessel equipment. |
| [`Vessel._update_equipment`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L354) | method / nested function | Update the attributes of a survey vessel equipment. |
| [`Vessel._delete_equipment`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L393) | method / nested function | Delete a survey vessel equipment. |
| [`import_vessel`](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/vessel.py#L424) | function | Import vessel data from a JSON file. |

### [datamodels/observationdata/community/community_standards.py](../src/earthscope_sfg_tools/datamodels/observationdata/community/community_standards.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SFGDSTFSeafloorAcousticData`](../src/earthscope_sfg_tools/datamodels/observationdata/community/community_standards.py#L14) | class | Pandera schema for the SFG DSTF seafloor acoustic exchange format. |

### [datamodels/observationdata/community/posfilter_models.py](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`INSPVAASchema`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L19) | class | Schema for the INSPVAA (NovAtel Level-0) DataFrame. |
| [`INSPVAASchema.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L53) | class | Configures the enclosing Pandera dataframe schema. |
| [`INSSTDEVSchema`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L59) | class | Schema for the INSSTDEVA (NovAtel Level-0) DataFrame. |
| [`INSSTDEVSchema.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L99) | class | Configures the enclosing Pandera dataframe schema. |
| [`IMUPositionDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L105) | class | Combined IMU + GNSS position/velocity/attitude solution (community schema). |
| [`IMUPositionDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L204) | class | Configures the enclosing Pandera dataframe schema. |
| [`IMUPositionDataFrame.parse_time`](../src/earthscope_sfg_tools/datamodels/observationdata/community/posfilter_models.py#L210) | method / nested function | Coerce integer/float epoch-millisecond `time` values to `datetime64[ns]`. |

### [datamodels/observationdata/garpos/observables.py](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`AcousticDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L12) | class | Base Pandera schema for raw acoustic ranging data. |
| [`AcousticDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L39) | class | Configures the enclosing Pandera dataframe schema. |
| [`GARPOSShotDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L44) | class | Pandera schema for a GARPOS-ready shot DataFrame. |
| [`GARPOSShotDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L71) | class | Configures the enclosing Pandera dataframe schema. |
| [`IMUPositionDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L77) | class | IMU/INS position and orientation solution stored in TileDB IMUPosition arrays. |
| [`IMUPositionDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/observables.py#L129) | class | Configures the enclosing Pandera dataframe schema. |

### [datamodels/observationdata/parsing/log_models.py](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/log_models.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SV3InterrogationData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/log_models.py#L12) | class | GARPOS-formatted interrogation record for one acoustic ping. |
| [`SV3ReplyData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/log_models.py#L32) | class | GARPOS-formatted reply record for one acoustic return. |

### [datamodels/observationdata/parsing/ppp.py](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/ppp.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`KinPositionDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/ppp.py#L8) | class | Kinematic GNSS position solution stored in TileDB KinPosition arrays. |
| [`KinPositionDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/ppp.py#L34) | class | Configures the enclosing Pandera dataframe schema. |

### [datamodels/observationdata/parsing/sv3_models.py](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SV3GPSQuality`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L13) | class | GPS fix quality codes reported in Sonardyne GNSS data. |
| [`SonardyneSolutionStatus`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L27) | class | NovAtel/Sonardyne position solution status codes. |
| [`SonardynePositionType`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L47) | class | NovAtel/Sonardyne position type identifiers. |
| [`TimeData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L82) | class | Timestamp block from a Sonardyne SV3 event JSON. |
| [`SonardyneHeadingData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L93) | class | GNSS dual-antenna heading solution from a Sonardyne event log. |
| [`SonardyneINSData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L117) | class | NovAtel SPAN INS attitude and velocity solution from a Sonardyne event log. |
| [`SonardyneRangeData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L140) | class | Raw range string and timestamp from a Sonardyne acoustic reply. |
| [`SonardyneGNSSData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L147) | class | GNSS position fix and standard deviations from a Sonardyne event log. |
| [`SonardyneGNSSData._coerce_negative_sd_to_none`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L177) | method / nested function | Convert Sonardyne's -1.0 'not available' sentinel to None. |
| [`SonardyneAHRSData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L189) | class | AHRS attitude (heading, pitch, roll) and acceleration from a Sonardyne event log. |
| [`SonardyneRangeDiagnosticData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L226) | class | Acoustic signal quality diagnostics for one transponder reply. |
| [`SonardyneRangeDiagnosticData.convert_from_list`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L235) | method / nested function | Unwrap single-element lists and coerce numeric inputs to `Decimal`. |
| [`SonardyneRangeReplyData`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L242) | class | Acoustic range reply from one transponder, including TAT and diagnostics. |
| [`SonardyneRangeReplyData.convert_tat`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L252) | method / nested function | Convert TAT from milliseconds (raw log units) to seconds as `float`. |
| [`SonardyneObservations`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L257) | class | Bundle of all sensor observations attached to one Sonardyne event. |
| [`SonardyneObservations._coerce_error_code_to_none`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L274) | method / nested function | Treat a sensor error code (e.g. `"ERR3"` for no GNSS fix) as a missing block. |
| [`SonardyneRangeEvent`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L285) | class | Full Sonardyne range (reply) event parsed from a DFOP00 JSONL log. |
| [`SonardyneInterrogationEvent`](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/sv3_models.py#L297) | class | Full Sonardyne interrogation event parsed from a DFOP00 JSONL log. |

### [datamodels/observationdata/soundvelocity.py](../src/earthscope_sfg_tools/datamodels/observationdata/soundvelocity.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SoundVelocityDataFrame`](../src/earthscope_sfg_tools/datamodels/observationdata/soundvelocity.py#L7) | class | Pandera schema for a sound velocity profile DataFrame. |
| [`SoundVelocityDataFrame.Config`](../src/earthscope_sfg_tools/datamodels/observationdata/soundvelocity.py#L25) | class | Configures the enclosing Pandera dataframe schema. |

### [novatel_tools/novatel_ascii_operations.py](../src/earthscope_sfg_tools/novatel_tools/novatel_ascii_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`qcpin_to_novatelpin`](../src/earthscope_sfg_tools/novatel_tools/novatel_ascii_operations.py#L12) | function | Write the RANGEA logs in a QCPIN JSON file to a NovAtel ASCII file. |

### [novatel_tools/rangea_parser.py](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`GNSSSystem`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L21) | class | GNSS constellation identifiers from NovAtel channel tracking status. |
| [`SignalType`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L33) | class | Common GNSS signal types (simplified mapping). |
| [`Observation`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L49) | class | A single GNSS observation for one signal from one satellite. |
| [`Satellite`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L156) | class | GNSS satellite with all its observations. |
| [`Satellite.add_observation`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L177) | method / nested function | Add an observation for a specific signal type. |
| [`GNSSEpoch`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L182) | class | A GNSS observation epoch containing all satellite measurements at one time. |
| [`GNSSEpoch.add_satellite`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L208) | method / nested function | Add or update a satellite in this epoch. |
| [`GNSSEpoch.get_satellite`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L217) | method / nested function | Get a satellite by system and PRN. |
| [`GNSSEpoch.satellite_count`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L223) | method / nested function | Return the number of unique satellites in this epoch. |
| [`GNSSEpoch.get_systems`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L227) | method / nested function | Return list of GNSS systems present in this epoch. |
| [`_decode_channel_tracking_status`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L238) | function | Decode the 32-bit NovAtel channel tracking status word. |
| [`_parse_header`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L279) | function | Parse the RANGEA message header to extract GPS time. |
| [`_gps_to_utc`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L325) | function | Convert GPS week and seconds to UTC datetime. |
| [`deserialize_rangea`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L343) | function | Parse a NovAtel RANGEA ASCII log string into an Epoch object. |
| [`parse_rangea_epochs_from_dict`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L469) | function | Extract and parse all RANGEA logs from a pre-decoded QC PIN dict. |
| [`extract_rangea_strings_from_qcpin_dict`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L483) | function | Extract raw RANGEA strings from a decoded QC PIN dict. |
| [`extract_rangea_strings_from_qcpin_dict._extract_nov_range`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L499) | method / nested function | Recursively collects raw RANGEA logs from NOV_RANGE blocks. |
| [`extract_rangea_from_qcpin`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L521) | function | Extract and parse all RANGEA logs from a QC PIN JSON file. |
| [`extract_rangea_strings_from_qcpin`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L542) | function | Extract raw RANGEA strings from a QC PIN JSON file. |
| [`epoch_to_dict`](../src/earthscope_sfg_tools/novatel_tools/rangea_parser.py#L562) | function | Convert an Epoch object to a dictionary for serialization. |

### [novatel_tools/utils.py](../src/earthscope_sfg_tools/novatel_tools/utils.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`get_metadatav2`](../src/earthscope_sfg_tools/novatel_tools/utils.py#L23) | function | Build a RinexMetadata dict with sensible defaults. |
| [`check_metadata_path`](../src/earthscope_sfg_tools/novatel_tools/utils.py#L62) | function | Validate a JSON metadata file path and return it as a string. |
| [`check_metadata`](../src/earthscope_sfg_tools/novatel_tools/utils.py#L79) | function | Validate a metadata dict or model and return a plain dict. |
| [`resolve_metadata`](../src/earthscope_sfg_tools/novatel_tools/utils.py#L95) | function | Resolve and validate metadata from any supported source. |
| [`write_metadata_json`](../src/earthscope_sfg_tools/novatel_tools/utils.py#L115) | function | Write a metadata dict to a JSON file and return the path. |

### [rinex_tools/metadata.py](../src/earthscope_sfg_tools/rinex_tools/metadata.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`get_metadata`](../src/earthscope_sfg_tools/rinex_tools/metadata.py#L15) | function | Return a placeholder RINEX metadata dict for a given site. |

### [seafloor_site_tools/soundspeed_level0_operations.py](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_level0_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_profile_rows`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_level0_operations.py#L21) | function | Converts measured depth and speed to rows at an aware cast time. |
| [`seabird_to_sound_speed`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_level0_operations.py#L30) | function | Parse a Sea-Bird SVP file (data after `*END*`) into the sound_speed table. |
| [`ctd_to_sound_speed`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_level0_operations.py#L39) | function | Parse a headerless two-column CTD file (comma- or whitespace-separated). |

### [seafloor_site_tools/soundspeed_operations.py](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`parse_seabird_lines`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py#L19) | function | Parse Seabird CTD SVP lines into a validated DataFrame. |
| [`seabird_to_soundvelocity`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py#L64) | function | Parse a Seabird CTD sound velocity profile file into a DataFrame. |
| [`ctd_to_svp_v1`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py#L92) | function | Load a comma-separated CTD SVP file and extend it via interpolation. |
| [`ctd_to_svp_v2`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py#L114) | function | Load a whitespace-separated CTD SVP file and extend it via interpolation. |
| [`interpolate_svp`](../src/earthscope_sfg_tools/seafloor_site_tools/soundspeed_operations.py#L137) | function | Extend a sound velocity profile by linear extrapolation. |

### [sfg/_binary.py](../src/earthscope_sfg_tools/sfg/_binary.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`go_platform`](../src/earthscope_sfg_tools/sfg/_binary.py#L21) | function | This machine as Go names it: `(GOOS, GOARCH)`, e.g. `("darwin", "arm64")`. |
| [`find_binary`](../src/earthscope_sfg_tools/sfg/_binary.py#L28) | function | The `sfg` binary to run. |

### [sfg/_native.py](../src/earthscope_sfg_tools/sfg/_native.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`available`](../src/earthscope_sfg_tools/sfg/_native.py#L46) | function | Whether pyiceberg and PyYAML are installed (the `iceberg` extra). |
| [`load_job`](../src/earthscope_sfg_tools/sfg/_native.py#L56) | function | The Job document `sfg plan` printed, as YAML. |
| [`unsupported`](../src/earthscope_sfg_tools/sfg/_native.py#L63) | function | Why the Job's read is not served here, or `None` if it is. |
| [`read`](../src/earthscope_sfg_tools/sfg/_native.py#L80) | function | Every table the Job selects, by name, with or without rows. |
| [`stream_filter`](../src/earthscope_sfg_tools/sfg/_native.py#L134) | function | The `stream_edid` filter of a scope and log sources, as `storage.Selection.Filter` makes it. |
| [`_empty`](../src/earthscope_sfg_tools/sfg/_native.py#L161) | function | A table with no rows, with the schema `sfg export` writes for one. |
| [`_small`](../src/earthscope_sfg_tools/sfg/_native.py#L171) | function | table with large strings, binaries and lists as their 32-bit kinds, as `sfg` writes them. |
| [`_small_type`](../src/earthscope_sfg_tools/sfg/_native.py#L179) | function | Recursively converts large Arrow string, binary and list types to smaller equivalents. |

### [sfg/_process.py](../src/earthscope_sfg_tools/sfg/_process.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`level_of`](../src/earthscope_sfg_tools/sfg/_process.py#L50) | function | The logging level of one line of `sfg` standard error. |
| [`_Exit`](../src/earthscope_sfg_tools/sfg/_process.py#L60) | class | How one `sfg` process ended. |
| [`run`](../src/earthscope_sfg_tools/sfg/_process.py#L68) | function | Run the work command `sfg ARGS`; return its Result and standard output. |
| [`call`](../src/earthscope_sfg_tools/sfg/_process.py#L121) | function | Run `sfg ARGS`, a command that writes no Result; return its standard output. |
| [`_spawn`](../src/earthscope_sfg_tools/sfg/_process.py#L142) | function | Run argv to its end, forwarding its standard error to logging. |
| [`_env`](../src/earthscope_sfg_tools/sfg/_process.py#L173) | function | Builds the subprocess environment without inherited SFG_CONFIG or SFG_STRICT. |
| [`_forward`](../src/earthscope_sfg_tools/sfg/_process.py#L182) | function | Forwards stderr lines to the logger and records a bounded tail. |
| [`_feed`](../src/earthscope_sfg_tools/sfg/_process.py#L190) | function | Write data to pipe and close it; sfg may exit before reading it all. |
| [`_text`](../src/earthscope_sfg_tools/sfg/_process.py#L199) | function | Wraps a binary stream as replacement-decoded UTF-8 text. |
| [`_message`](../src/earthscope_sfg_tools/sfg/_process.py#L203) | function | Extracts a useful failure message from the result or stderr. |
| [`_stderr_message`](../src/earthscope_sfg_tools/sfg/_process.py#L211) | function | Extracts an error message from the stderr tail. |
| [`_stop`](../src/earthscope_sfg_tools/sfg/_process.py#L218) | function | Interrupt `sfg`, then kill it if it is still running after 10 s. |

### [sfg/client.py](../src/earthscope_sfg_tools/sfg/client.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`Sfg`](../src/earthscope_sfg_tools/sfg/client.py#L86) | class | A client of the `sfg` binary. |
| [`Sfg.__init__`](../src/earthscope_sfg_tools/sfg/client.py#L106) | method / nested function | Stores the catalog and resolves the binary for this client. |
| [`Sfg.parse_table`](../src/earthscope_sfg_tools/sfg/client.py#L116) | method / nested function | Parse raw files into one table, stamped with the full `scope`. |
| [`Sfg.parse_tables`](../src/earthscope_sfg_tools/sfg/client.py#L150) | method / nested function | Parse raw files into several tables in one run. |
| [`Sfg.parse_files`](../src/earthscope_sfg_tools/sfg/client.py#L182) | method / nested function | Parse raw files into one file per table in `out_dir`. |
| [`Sfg._parse_args`](../src/earthscope_sfg_tools/sfg/client.py#L207) | method / nested function | Builds CLI arguments common to parse operations. |
| [`Sfg.read_table`](../src/earthscope_sfg_tools/sfg/client.py#L222) | method / nested function | Read rows of one table of the catalog's `database`. |
| [`Sfg.read_tables`](../src/earthscope_sfg_tools/sfg/client.py#L269) | method / nested function | Read several tables of the catalog's `database` in one run. |
| [`Sfg.export_files`](../src/earthscope_sfg_tools/sfg/client.py#L306) | method / nested function | Export tables of the catalog's `database` to one file per table in `out_dir`, with `sfg export`. |
| [`Sfg._export_args`](../src/earthscope_sfg_tools/sfg/client.py#L332) | method / nested function | Builds CLI arguments common to catalog export operations. |
| [`Sfg._native_job`](../src/earthscope_sfg_tools/sfg/client.py#L346) | method / nested function | The planned Job of the `sfg export` args if pyiceberg is to read it, else `None` for `sfg export`. |
| [`Sfg.ingest`](../src/earthscope_sfg_tools/sfg/client.py#L384) | method / nested function | Write files into the catalog, replacing each file's streams over its span, so ingesting again replaces. |
| [`Sfg.write_table`](../src/earthscope_sfg_tools/sfg/client.py#L421) | method / nested function | Write rows computed in Python into a table of the catalog. |
| [`Sfg.build_catalog`](../src/earthscope_sfg_tools/sfg/client.py#L463) | method / nested function | Create the SFG databases and tables in the catalog. |
| [`Sfg.export_rinex`](../src/earthscope_sfg_tools/sfg/client.py#L488) | method / nested function | Write one stream's daily RINEX observation files into `out_dir`, named `[&lt;file_prefix&gt;_]&lt;RINEX 3 name&gt;`. |
| [`Sfg.check_rinex`](../src/earthscope_sfg_tools/sfg/client.py#L601) | method / nested function | Quality-check RINEX observation files, each once. |
| [`Sfg.rinex_qc_rows`](../src/earthscope_sfg_tools/sfg/client.py#L631) | method / nested function | Quality-check RINEX 3 observation files into `rinex_qc` rows. |
| [`Sfg.convert_rinex`](../src/earthscope_sfg_tools/sfg/client.py#L641) | method / nested function | Hatanaka-compress RINEX (`to="crinex"`, gzipped with `gz`) or decompress CRINEX (`to="rinex"`). A `.gz` input is read as gzip. |
| [`Sfg.run`](../src/earthscope_sfg_tools/sfg/client.py#L670) | method / nested function | Run a Job document (`sfg run`). |
| [`Sfg.schema`](../src/earthscope_sfg_tools/sfg/client.py#L696) | method / nested function | The JSON Schema of the Job document :meth:`run` takes, or of the Result every run returns. |
| [`Sfg._catalog`](../src/earthscope_sfg_tools/sfg/client.py#L705) | method / nested function | Returns catalog flags or raises if no catalog is configured. |
| [`Sfg._stream`](../src/earthscope_sfg_tools/sfg/client.py#L710) | method / nested function | Run a command that writes one Arrow stream to stdout; return it. |
| [`Sfg._run`](../src/earthscope_sfg_tools/sfg/client.py#L718) | method / nested function | Runs a work command and returns its structured result. |
| [`_scope`](../src/earthscope_sfg_tools/sfg/client.py#L728) | function | Normalizes a scope and optionally requires all three components. |
| [`_paths`](../src/earthscope_sfg_tools/sfg/client.py#L735) | function | Normalizes one or more paths and rejects an empty selection. |
| [`_opt`](../src/earthscope_sfg_tools/sfg/client.py#L744) | function | Builds a flag and value when a value is supplied. |
| [`_list`](../src/earthscope_sfg_tools/sfg/client.py#L748) | function | Builds a comma-separated flag for a nonempty string sequence. |
| [`_columns`](../src/earthscope_sfg_tools/sfg/client.py#L752) | function | Builds a comma-separated column-selection flag. |
| [`_time`](../src/earthscope_sfg_tools/sfg/client.py#L756) | function | Formats a date or datetime for the CLI. |
| [`_matched_no_rows`](../src/earthscope_sfg_tools/sfg/client.py#L766) | function | Whether a file export failed only because no table had rows, which `sfg export --out-dir` reports as a failure and :meth:`Sfg.read_tables` returns as no tables. |
| [`_read_arrow_files`](../src/earthscope_sfg_tools/sfg/client.py#L779) | function | The Arrow table files of a run, by table name; one with no rows has no file, so is left out. |

### [sfg/errors.py](../src/earthscope_sfg_tools/sfg/errors.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SfgError`](../src/earthscope_sfg_tools/sfg/errors.py#L8) | class | `sfg` failed (exit 1), its output could not be read, or a native catalog read failed. |
| [`SfgError.__init__`](../src/earthscope_sfg_tools/sfg/errors.py#L17) | method / nested function | Stores a failure message, structured result and stderr. |
| [`SfgUsageError`](../src/earthscope_sfg_tools/sfg/errors.py#L23) | class | `sfg` refused the call as stated (exit 2): a missing, inapplicable or invalid argument, found before anything was written. Fix the call. |
| [`SfgPartialError`](../src/earthscope_sfg_tools/sfg/errors.py#L28) | class | Some inputs failed (exit 3) on a call that returns tables, or that was made with `raise_on_partial=True`. `result.failed` lists them. |
| [`BinaryNotFoundError`](../src/earthscope_sfg_tools/sfg/errors.py#L33) | class | No `sfg` binary was found (see :func:`find_binary`). |

### [sfg/models.py](../src/earthscope_sfg_tools/sfg/models.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`Scope`](../src/earthscope_sfg_tools/sfg/models.py#L23) | class | A network, station and campaign: `NET/STA/CAMP` on the command line. |
| [`Scope.parse`](../src/earthscope_sfg_tools/sfg/models.py#L35) | method / nested function | Read `NET[/STA[/CAMP]]`. |
| [`Scope.full`](../src/earthscope_sfg_tools/sfg/models.py#L43) | method / nested function | Whether station and campaign are both given. |
| [`Scope.__str__`](../src/earthscope_sfg_tools/sfg/models.py#L47) | method / nested function | Formats the populated scope components with slashes. |
| [`Scope.as_columns`](../src/earthscope_sfg_tools/sfg/models.py#L50) | method / nested function | Scope values keyed by the (network, station, campaign) column names. |
| [`Catalog`](../src/earthscope_sfg_tools/sfg/models.py#L56) | class | A catalog of an SFG catalog configuration file. |
| [`Catalog.local`](../src/earthscope_sfg_tools/sfg/models.py#L69) | method / nested function | A local SQLite catalog in the directory `warehouse`. Its configuration is written there, as `sfg.yaml`. |
| [`Catalog.flags`](../src/earthscope_sfg_tools/sfg/models.py#L81) | method / nested function | The CLI flags that name this catalog. |
| [`QcOptions`](../src/earthscope_sfg_tools/sfg/models.py#L90) | class | What to write of the quality check of RINEX files. |
| [`QcOptions.outputs`](../src/earthscope_sfg_tools/sfg/models.py#L108) | method / nested function | Normalizes selected QC outputs to a list. |
| [`QcOptions.flags`](../src/earthscope_sfg_tools/sfg/models.py#L111) | method / nested function | The CLI flags of the two formats. |
| [`Inferred`](../src/earthscope_sfg_tools/sfg/models.py#L121) | class | A value `sfg` filled in for a flag that was not given. |
| [`Input`](../src/earthscope_sfg_tools/sfg/models.py#L131) | class | One input file and what became of it: `ok`, `skipped` or `failed`. |
| [`Stream`](../src/earthscope_sfg_tools/sfg/models.py#L140) | class | Records a stream's table, row count and time span. |
| [`Output`](../src/earthscope_sfg_tools/sfg/models.py#L148) | class | One thing written: a file (`path`) or an Iceberg commit (`table`). |
| [`Error`](../src/earthscope_sfg_tools/sfg/models.py#L158) | class | Records a failure stage, subject and message. |
| [`Result`](../src/earthscope_sfg_tools/sfg/models.py#L164) | class | What one `sfg` run did. |
| [`Result.ok`](../src/earthscope_sfg_tools/sfg/models.py#L194) | method / nested function | Whether every input was read and written. |
| [`Result.failed`](../src/earthscope_sfg_tools/sfg/models.py#L199) | method / nested function | The inputs that failed. |
| [`Result.paths`](../src/earthscope_sfg_tools/sfg/models.py#L204) | method / nested function | The files written, in order. |
| [`RinexMetadata`](../src/earthscope_sfg_tools/sfg/models.py#L209) | class | Validated, immutable metadata for any NovAtel-to-RINEX conversion. |
| [`RinexMetadata.load`](../src/earthscope_sfg_tools/sfg/models.py#L244) | method / nested function | Resolve and validate metadata from any supported source. |
| [`RinexMetadata.write`](../src/earthscope_sfg_tools/sfg/models.py#L289) | method / nested function | Serialise to JSON and return the resolved path. |

### [sonardyne_tools/sv3_level0_operations.py](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`unix_to_utc`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L46) | function | Convert SV3 `time.common` UNIX seconds to an aware UTC datetime (µs). |
| [`read_dfop00_events`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L64) | function | Read a DFOP00 JSONL file into SV3 events, skipping invalid lines. |
| [`read_qcpin_events`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L70) | function | Read a QCPIN JSON file into SV3 events: its interrogation, then its ranges. |
| [`travel_time_rows`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L102) | function | Pair each range event with the most recent preceding interrogation. |
| [`_enu_sigmas_to_ecef`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L131) | function | Rotate diagonal ENU std devs to ECEF std devs (correlations dropped). |
| [`antenna_position_rows`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L149) | function | Extract one row per distinct GNSS fix time from the events' GNSS blocks. |
| [`_float_or_none`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L177) | function | Converts a present value to float, preserving None. |
| [`ahrs_rows`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L181) | function | Extract one row per distinct AHRS time from the events' AHRS blocks. |
| [`dfop00_to_travel_times`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L206) | function | Parses DFOP00 events to an Arrow travel-times table. |
| [`qcpin_to_travel_times`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L212) | function | Parses QCPIN events to an Arrow travel-times table. |
| [`dfop00_to_gnss_antenna_positions`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L218) | function | Parses DFOP00 GNSS positions to an Arrow table. |
| [`qcpin_to_gnss_antenna_positions`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L226) | function | Parses QCPIN GNSS positions to an Arrow table. |
| [`dfop00_to_attitude_ahrs`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L234) | function | Parses DFOP00 AHRS attitudes to an Arrow table. |
| [`qcpin_to_attitude_ahrs`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_level0_operations.py#L238) | function | Parses QCPIN AHRS attitudes to an Arrow table. |

### [sonardyne_tools/sv3_operations.py](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`SV3PairingRules`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L41) | class | Thresholds governing interrogation/reply pair validation. |
| [`RejectionReason`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L52) | class | Reasons an interrogation/reply pair may be rejected during validation. |
| [`PairResult`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L61) | class | Outcome of pairing one interrogation with one reply. |
| [`_validate_pair`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L68) | function | Validate one interrogation/reply pair against pairing rules. |
| [`parse_jsonl_lines`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L96) | function | Parse raw JSONL strings into typed event objects. |
| [`pair_events`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L120) | function | Convert events to internal types and yield matched (interrogation, reply) pairs. |
| [`build_shotdata`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L143) | function | Validate pairs, assemble a DataFrame, and run Pandera schema validation. |
| [`novatel_interrogation_to_garpos_interrogation`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L182) | function | Convert a Novatel interrogation event to a GARPOS-compatible interrogation record. |
| [`novatel_reply_to_garpos_reply`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L223) | function | Convert a Novatel range event to a GARPOS-compatible reply record. |
| [`merge_interrogation_reply`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L276) | function | Validate and merge a matched interrogation/reply pair into a single dict. |
| [`parse_dfop00_lines`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L319) | function | Parse DFOP00 JSONL lines into a validated shot-data DataFrame. |
| [`dfop00_to_shotdata`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L340) | function | Parse a DFOP00 JSONL log file into a validated shot-data DataFrame. |
| [`dfop00_to_sfgdstf_seafloor_acoustic_data`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_operations.py#L364) | function | Convert a DFOP00 log file to the SFG DSTF seafloor acoustic data format. |

### [sonardyne_tools/sv3_qc_operations.py](../src/earthscope_sfg_tools/sonardyne_tools/sv3_qc_operations.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`parse_qcjson_dict`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_qc_operations.py#L28) | function | Parse a decoded QC JSON dict into a validated shot-data DataFrame. |
| [`parse_qcjson_dict._pairs`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_qc_operations.py#L68) | method / nested function | Iterates matching interrogation and range events in a QC JSON object. |
| [`qcjson_to_shotdata`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_qc_operations.py#L83) | function | Parse a Sonardyne QC JSON file into a validated shot-data DataFrame. |
| [`batch_qc_by_day`](../src/earthscope_sfg_tools/sonardyne_tools/sv3_qc_operations.py#L119) | function | Group a list of shot-data DataFrames into per-day batches. |

### [tiledb_integration/__init__.py](../src/earthscope_sfg_tools/tiledb_integration/__init__.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`novatel_770_2tile`](../src/earthscope_sfg_tools/tiledb_integration/__init__.py#L44) | function | Workflow-facing wrapper around :func:`novb2tile` for NovAtel NOV770 logs. |
| [`nov0002tile`](../src/earthscope_sfg_tools/tiledb_integration/__init__.py#L55) | function | Workflow-facing wrapper around the underlying `sfg nov0002tile` call. |
| [`_not_yet_implemented`](../src/earthscope_sfg_tools/tiledb_integration/__init__.py#L73) | function | Build a placeholder callable for parser symbols not yet ported into earthscope-sfg-tools. These keep import-time compatibility for downstream consumers (e.g. earthscope-sfg-workflows) while the implementations are being moved over from the legacy `earthscope_sfg` package. |
| [`_not_yet_implemented._stub`](../src/earthscope_sfg_tools/tiledb_integration/__init__.py#L79) | method / nested function | Raises NotImplementedError for an unported TileDB callable. |

### [tiledb_integration/arrays.py](../src/earthscope_sfg_tools/tiledb_integration/arrays.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`as_py_datetime_object_col`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L37) | function | Convert a pandas Series of datetime-like objects to Python datetime objects. |
| [`TBDArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L54) | class | A base class for interacting with a TileDB array. |
| [`TBDArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L73) | method / nested function | Initializes the TBDArray object and creates the TileDB array if it does not already exist. |
| [`TBDArray.write_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L88) | method / nested function | Write a pandas DataFrame to the array. |
| [`TBDArray.read_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L110) | method / nested function | Read a DataFrame from the array between a start and end date. |
| [`TBDArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L165) | method / nested function | Gets the unique dates from a specified datetime field in the array. |
| [`TBDArray.consolidate`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L184) | method / nested function | Consolidates and vacuums the TileDB array to improve performance. |
| [`TBDArray.view`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L198) | method / nested function | Generates a plot showing the dates for which data is available. |
| [`TDBAcousticArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L231) | class | Handles TileDB storage for acoustic ranging data. |
| [`TDBAcousticArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L237) | method / nested function | Initializes the acoustic TileDB array wrapper. |
| [`TDBAcousticArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L240) | method / nested function | Gets unique dates from the 'triggerTime' field. |
| [`TDBAcousticArray.write_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L244) | method / nested function | Writes an acoustic data DataFrame to the array. |
| [`TDBAcousticArray.read_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L249) | method / nested function | Reads acoustic data for a given time range. |
| [`TDBKinPositionArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L261) | class | Handles TileDB storage for kinematic GNSS position data. |
| [`TDBKinPositionArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L268) | method / nested function | Initializes the kinematic-position TileDB array wrapper. |
| [`TDBKinPositionArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L271) | method / nested function | Gets unique dates from the 'time' field. |
| [`TDBIMUPositionArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L276) | class | Handles TileDB storage for IMU position and orientation data. |
| [`TDBIMUPositionArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L282) | method / nested function | Initializes the IMU-position TileDB array wrapper. |
| [`TDBIMUPositionArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L285) | method / nested function | Gets unique dates from the 'time' field. |
| [`TDBShotDataArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L290) | class | Handles TileDB storage for processed shot data. |
| [`TDBShotDataArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L297) | method / nested function | Initializes the shot-data TileDB array wrapper. |
| [`TDBShotDataArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L300) | method / nested function | Gets unique dates from the 'pingTime' field. |
| [`TDBShotDataArray.read_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L304) | method / nested function | Read a DataFrame from the array between the start and end dates. |
| [`TDBShotDataArray.write_df`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L346) | method / nested function | Write a shot data DataFrame to the array. |
| [`TDBGNSSObsArray`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L381) | class | Handles TileDB storage for GNSS observation data. |
| [`TDBGNSSObsArray.__init__`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L386) | method / nested function | Initializes the GNSS-observation TileDB array wrapper. |
| [`TDBGNSSObsArray.get_unique_dates`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L389) | method / nested function | Gets unique dates from a specified datetime field in the array. |
| [`TDBGNSSObsArray.write_epochs`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L409) | method / nested function | Write GNSS observation epochs to this TileDB array. |
| [`TDBGNSSObsArray.write_rangea_strings`](../src/earthscope_sfg_tools/tiledb_integration/arrays.py#L492) | method / nested function | Writes the supplied strings to a temporary file and passes it to the NovAtel ASCII-to-TileDB wrapper. Its docstring describes RINEX lines, but the parameter and wrapper describe RANGEA/NovAtel ASCII. |

### [tiledb_integration/novatel_tools/go_binaries.py](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`_check_returncode`](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py#L15) | function | Raise on non-zero exit so callers can't silently ignore failures. |
| [`nova2tile`](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py#L24) | function | Convert NovAtel ASCII logs to a TileDB array. |
| [`novb2tile`](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py#L65) | function | Convert NovAtel NOV770 binary logs to a TileDB array. |
| [`nov0002tile`](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py#L106) | function | Convert NovAtel NOV000 binary logs to a TileDB array. |
| [`tdb2rnx`](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/go_binaries.py#L160) | function | Convert a TileDB GNSS observation array to RINEX files. |

### [utils/misc.py](../src/earthscope_sfg_tools/utils/misc.py)

| Definition | Kind | Purpose |
| --- | --- | --- |
| [`listify`](../src/earthscope_sfg_tools/utils/misc.py#L4) | function | Wrap a non-list value in a list, or return it unchanged. |

### Modules without definitions

These modules may still contain exports, constants, or import-time behavior:

- [__init__.py](../src/earthscope_sfg_tools/__init__.py)
- [catalog/__init__.py](../src/earthscope_sfg_tools/catalog/__init__.py)
- [catalog/__main__.py](../src/earthscope_sfg_tools/catalog/__main__.py)
- [datamodels/__init__.py](../src/earthscope_sfg_tools/datamodels/__init__.py)
- [datamodels/iceberg/__init__.py](../src/earthscope_sfg_tools/datamodels/iceberg/__init__.py)
- [datamodels/iceberg/schemas/__init__.py](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/__init__.py)
- [datamodels/iceberg/schemas/level0.py](../src/earthscope_sfg_tools/datamodels/iceberg/schemas/level0.py)
- [datamodels/metadata/__init__.py](../src/earthscope_sfg_tools/datamodels/metadata/__init__.py)
- [datamodels/metadata/community/__init__.py](../src/earthscope_sfg_tools/datamodels/metadata/community/__init__.py)
- [datamodels/metadata/earthscope/__init__.py](../src/earthscope_sfg_tools/datamodels/metadata/earthscope/__init__.py)
- [datamodels/observationdata/__init__.py](../src/earthscope_sfg_tools/datamodels/observationdata/__init__.py)
- [datamodels/observationdata/community/__init__.py](../src/earthscope_sfg_tools/datamodels/observationdata/community/__init__.py)
- [datamodels/observationdata/constants.py](../src/earthscope_sfg_tools/datamodels/observationdata/constants.py)
- [datamodels/observationdata/garpos/__init__.py](../src/earthscope_sfg_tools/datamodels/observationdata/garpos/__init__.py)
- [datamodels/observationdata/parsing/__init__.py](../src/earthscope_sfg_tools/datamodels/observationdata/parsing/__init__.py)
- [novatel_tools/__init__.py](../src/earthscope_sfg_tools/novatel_tools/__init__.py)
- [rinex_tools/__init__.py](../src/earthscope_sfg_tools/rinex_tools/__init__.py)
- [seafloor_site_tools/__init__.py](../src/earthscope_sfg_tools/seafloor_site_tools/__init__.py)
- [sfg/__init__.py](../src/earthscope_sfg_tools/sfg/__init__.py)
- [sonardyne_tools/__init__.py](../src/earthscope_sfg_tools/sonardyne_tools/__init__.py)
- [tiledb_integration/novatel_tools/__init__.py](../src/earthscope_sfg_tools/tiledb_integration/novatel_tools/__init__.py)
- [tiledb_integration/schemas.py](../src/earthscope_sfg_tools/tiledb_integration/schemas.py)
- [utils/__init__.py](../src/earthscope_sfg_tools/utils/__init__.py)

Total: 359 source-defined classes and functions/methods.
