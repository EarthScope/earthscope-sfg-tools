# pkg

## File types → Level 0 tables → log sources

Each raw file type, the Level 0 tables its parser feeds (`registry.Tables`: the tables whose `Sources` name it), and the log sources that feed each table. A log source belongs to its file type, so the same name under two file types (e.g. `RANGEA` in NOV000 and QCPIN) is two nodes. Unparsed log sources are left out; see [fileparse/log_sources.md](fileparse/log_sources.md) for the full matrix.

```mermaid
flowchart LR
    %% File types
    DFOP00[DFOP00]
    QCPIN[QCPIN]
    NOV000[NOV000]
    NOV770[NOV770]
    AHRS00[AHRS00]
    CTD[CTD]
    SEABIRD[SEABIRD]
    GNSS00[GNSS00]
    TCVR00[TCVR00]

    %% Level 0 tables
    travel_times[(travel_times)]
    inspva[(inspva)]
    insstdev[(insstdev)]
    gnss_observations[(gnss_observations)]
    attitude_ahrs[(attitude_ahrs)]
    sound_speed[(sound_speed)]
    gnss_antenna_positions[(gnss_antenna_positions)]
    gnss_satellites_in_view[(gnss_satellites_in_view)]
    gnss_dop[(gnss_dop)]
    gnss_course_speed[(gnss_course_speed)]
    transceiver_interrogations[(transceiver_interrogations)]
    transceiver_ranges[(transceiver_ranges)]
    transceiver_settings[(transceiver_settings)]
    gnssa_community_standard[(gnssa_community_standard)]

    %% File type -> table
    DFOP00 --> travel_times
    DFOP00 --> inspva
    DFOP00 --> attitude_ahrs
    DFOP00 --> gnss_antenna_positions
    DFOP00 --> gnssa_community_standard
    QCPIN --> travel_times
    QCPIN --> gnss_observations
    QCPIN --> attitude_ahrs
    QCPIN --> gnss_antenna_positions
    QCPIN --> gnssa_community_standard
    NOV000 --> inspva
    NOV000 --> insstdev
    NOV000 --> gnss_observations
    NOV770 --> gnss_observations
    AHRS00 --> attitude_ahrs
    CTD --> sound_speed
    SEABIRD --> sound_speed
    GNSS00 --> gnss_antenna_positions
    GNSS00 --> gnss_satellites_in_view
    GNSS00 --> gnss_dop
    GNSS00 --> gnss_course_speed
    TCVR00 --> transceiver_interrogations
    TCVR00 --> transceiver_ranges
    TCVR00 --> transceiver_settings

    %% Table -> log source (labelled file type · log source)
    travel_times --> DFOP00_INTG_RPLY([DFOP00 · INTG-RPLY])
    travel_times --> QCPIN_INTG_RPLY([QCPIN · INTG-RPLY])
    inspva --> NOV000_INSPVAA([NOV000 · INSPVAA])
    inspva --> DFOP00_INSPVAA([DFOP00 · INSPVAA])
    insstdev --> NOV000_INSSTDEVA([NOV000 · INSSTDEVA])
    gnss_observations --> NOV000_RANGEA([NOV000 · RANGEA])
    gnss_observations --> NOV770_RANGECMPB([NOV770 · RANGECMPB])
    gnss_observations --> NOV770_RANGECMPB_1([NOV770 · RANGECMPB_1])
    gnss_observations --> NOV770_RANGECMP5B([NOV770 · RANGECMP5B])
    gnss_observations --> NOV770_RANGECMP5B_1([NOV770 · RANGECMP5B_1])
    gnss_observations --> QCPIN_RANGEA([QCPIN · RANGEA])
    attitude_ahrs --> AHRS00_AHRS([AHRS00 · AHRS])
    attitude_ahrs --> QCPIN_AHRS([QCPIN · AHRS])
    attitude_ahrs --> DFOP00_AHRS([DFOP00 · AHRS])
    sound_speed --> CTD_CTD([CTD · CTD])
    sound_speed --> SEABIRD_SEABIRD([SEABIRD · SEABIRD])
    gnss_antenna_positions --> QCPIN_GNSSINS([QCPIN · GNSSINS])
    gnss_antenna_positions --> GNSS00_GNSSPSEUDO([GNSS00 · GNSSPSEUDO])
    gnss_antenna_positions --> DFOP00_GNSSINS([DFOP00 · GNSSINS])
    gnss_satellites_in_view --> GNSS00_GSV([GNSS00 · GSV])
    gnss_dop --> GNSS00_GSA([GNSS00 · GSA])
    gnss_course_speed --> GNSS00_VTG([GNSS00 · VTG])
    transceiver_interrogations --> TCVR00_TCVRINTG([TCVR00 · TCVRINTG])
    transceiver_ranges --> TCVR00_TCVRRANGE([TCVR00 · TCVRRANGE])
    transceiver_settings --> TCVR00_TCVRCONFIG([TCVR00 · TCVRCONFIG])
    transceiver_settings --> TCVR00_TCVRInfo([TCVR00 · TCVRInfo])
    gnssa_community_standard --> DFOP00_INTG_RPLY([DFOP00 · INTG-RPLY])
    gnssa_community_standard --> QCPIN_INTG_RPLY([QCPIN · INTG-RPLY])
```
