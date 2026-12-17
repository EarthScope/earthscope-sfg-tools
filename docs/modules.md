# Modules

This page describes the main package modules and key public functions/classes.

## datamodels

Data model layer for metadata, validated tabular data, and typed observation records.

### metadata

Core metadata models and import utilities.

| Symbol | Type | Description |
|---|---|---|
| `Site` | class | EarthScope site metadata model. |
| `Vessel` | class | Vessel metadata model used for campaign and survey context. |
| `Campaign` | class | Campaign-level metadata model. |
| `Survey` | class | Survey metadata model. |
| `Benchmark` | class | Benchmark metadata model. |
| `MetaDataCatalog` | class | Metadata catalog container and access model. |
| `SFGDTSFSite` | class | Community-format site metadata model. |
| `classify_survey_type` | function | Classifies survey type from available metadata fields. |
| `import_site` | function | Imports/parses a site metadata representation into model form. |
| `import_vessel` | function | Imports/parses a vessel metadata representation into model form. |

### observationdata

Validated observation and parsing schemas used across GNSS/acoustics workflows.

| Symbol | Type | Description |
|---|---|---|
| `AcousticDataFrame` | class | Validated acoustic observation dataframe schema. |
| `GARPOSShotDataFrame` | class | GARPOS-compatible shot-data schema. |
| `SFGDSTFSeafloorAcousticData` | class | Community seafloor acoustic data model. |
| `INSPVAASchema` | class | NovAtel INS position/velocity/attitude schema. |
| `INSSTDEVSchema` | class | NovAtel INS standard-deviation schema. |
| `SoundVelocityDataFrame` | class | Sound velocity profile dataframe schema. |
| `NovatelInterrogationEvent` | class | Parsed NovAtel interrogation event record. |
| `NovatelRangeEvent` | class | Parsed NovAtel range event record. |
| `SV3InterrogationData` | class | Sonardyne SV3 interrogation model. |
| `SV3ReplyData` | class | Sonardyne SV3 reply model. |

## sfg

Task-oriented Python client of the bundled Go `sfg` binary. Each method is one task; the `sfg` command line it runs is logged at INFO on the `earthscope_sfg_tools.sfg` logger, and `sfg`'s log lines are forwarded to it. `*_table` methods return one Arrow table with its full schema even without rows; `*_tables` methods return a dict from one run that leaves out tables with no rows. Methods that write files or a catalog return a `Result`; `raise_on_partial=True` makes a partial run raise.

| Symbol | Type | Description |
|---|---|---|
| `Sfg` | class | The client; finds the binary at construction. |
| `Sfg.parse_table` / `Sfg.parse_tables` / `Sfg.parse_files` | method | Raw files into Level 0 tables (`sfg parse`): one Arrow table, several from one run, or table files. |
| `Sfg.read_table` / `Sfg.read_tables` | method | Catalog tables as Arrow: read with pyiceberg (the `iceberg` extra) where that matches `sfg export`, otherwise with `sfg export`; `reader=` chooses. |
| `Sfg.export_files` | method | Catalog tables as table files (`sfg export`). |
| `Sfg.ingest` | method | Raw files, PRIDE kin files, RINEX (`rinex_qc`) or table files into a catalog (`sfg ingest`). |
| `Sfg.write_table` | method | An Arrow table computed in Python into a catalog table (`sfg ingest --stdin`). |
| `Sfg.build_catalog` | method | Creates the SFG databases and tables in the catalog (`sfg iceberg build`). |
| `Sfg.export_rinex` | method | Daily RINEX of one stream from raw NOV000/NOV770/QCPIN files or the catalog, optionally compressed and quality-checked (`sfg rinex export`). |
| `Sfg.check_rinex` | method | RINEX QC (`sfg rinex qc`): full reports, a `rinex_qc` table file or catalog rows, chosen with `QcOptions`. |
| `Sfg.rinex_qc_rows` | method | RINEX QC rows as an Arrow table, stamped with a `RINEXQC` stream (`sfg parse`). |
| `Sfg.convert_rinex` | method | CRINEX compression and decompression (`sfg convert`). |
| `Sfg.run` | method | Runs a Job document, as `Result.job` holds one or `sfg plan` writes one (`sfg run`). |
| `Sfg.schema` | method | The JSON Schema of a Job or a Result (`sfg schema`). |
| `Catalog` | class | A catalog of an SFG catalog configuration file; `Catalog.local(dir)` writes one for a local warehouse. |
| `Scope` | class | `NET/STA/CAMP`. |
| `Result` | class | What a run did: inputs, streams, outputs, errors, exit code, command line and Job. |
| `RinexMetadata` | class | RINEX header settings (`sfg rinex export --settings`). |
| `QcOptions` | class | What a RINEX quality check writes. |
| `SfgError`, `SfgUsageError`, `SfgPartialError`, `BinaryNotFoundError` | exception | A failure (exit 1), a refused call (exit 2), some inputs failed (exit 3) where that raises, no binary. |

## novatel_tools

NovAtel RANGEA parsing and RINEX header metadata. RINEX conversion is `Sfg.export_rinex` (see `sfg`).

| Symbol | Type | Description |
|---|---|---|
| `qcpin_to_novatelpin` | function | Writes the RANGEA logs of a QCPIN file as a NovAtel ASCII file. |
| `deserialize_rangea` | function | Parses a RANGEA payload into typed records. |
| `extract_rangea_from_qcpin` | function | Extracts RANGEA blocks from QCPIN content. |
| `epoch_to_dict` | function | Converts parsed epoch records into dictionary form. |
| `GNSSEpoch` | class | Parsed GNSS epoch container. |
| `GNSSSystem` | class/enum | GNSS constellation/system identifier type. |
| `Observation` | class | GNSS observation record model. |
| `Satellite` | class | Satellite observation grouping model. |

## seafloor_site_tools

Sound speed processing helpers for CTD and Seabird-derived workflows.

| Symbol | Type | Description |
|---|---|---|
| `seabird_to_soundvelocity` | function | Converts Seabird CTD-style data into sound velocity records. |
| `ctd_to_svp_v1` | function | Builds an SVP (v1 method) from CTD input. |
| `ctd_to_svp_v2` | function | Builds an SVP (v2 method) from CTD input. |
| `interpolate_svp` | function | Interpolates a sound velocity profile onto target depths. |

## sonardyne_tools

SV3 acoustic parsing and data-merging utilities for shot-level processing.

| Symbol | Type | Description |
|---|---|---|
| `dfop00_to_sfgdstf_seafloor_acoustic_data` | function | Converts DFOP00 records into community seafloor acoustic format. |
| `dfop00_to_shotdata` | function | Converts DFOP00 payloads into shot-data rows. |
| `merge_interrogation_reply` | function | Merges interrogation and reply streams into paired observations. |
| `novatel_interrogation_to_garpos_interrogation` | function | Maps NovAtel interrogation records to GARPOS format. |
| `novatel_reply_to_garpos_reply` | function | Maps NovAtel reply records to GARPOS format. |
| `qcjson_to_shotdata` | function | Converts QC JSON output to shot-data table format. |
| `batch_qc_by_day` | function | Runs QC processing grouped by day windows. |
