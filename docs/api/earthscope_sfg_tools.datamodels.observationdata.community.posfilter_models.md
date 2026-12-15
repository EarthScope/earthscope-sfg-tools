# posfilter_models

`earthscope_sfg_tools.datamodels.observationdata.community.posfilter_models`

Pandera DataFrame schemas for the GNSS-A Kalman filter position filter inputs.

Column names follow the gnatss constants convention:
  - time        : J2000 epoch seconds (TIME_J2000 / GPS_TIME = "time")
  - east/north/up : local ENU tangent frame (GPS_LOCAL_TANGENT)
  - ant_x/y/z   : ECEF antenna position (ANT_GPS_GEOCENTRIC)
  - ant_sigx/y/z: ECEF antenna position std dev (ANT_GPS_GEOCENTRIC_STD)

## class `IMUPositionDataFrame`

Combined IMU + GNSS position/velocity/attitude solution (community schema).

**Fields**

| Name | Type | Description |
|---|---|---|
| `time` | `<pandera.common.AnnotationInfo object at 0x16b28d810>` |  |
| `azimuth` | `<pandera.common.AnnotationInfo object at 0x16b28d770>` |  |
| `pitch` | `<pandera.common.AnnotationInfo object at 0x16b28d8b0>` |  |
| `roll` | `<pandera.common.AnnotationInfo object at 0x16b28d950>` |  |
| `latitude` | `<pandera.common.AnnotationInfo object at 0x16b28d9f0>` |  |
| `longitude` | `<pandera.common.AnnotationInfo object at 0x16b28da90>` |  |
| `height` | `<pandera.common.AnnotationInfo object at 0x16b28db30>` |  |
| `latitude_std` | `<pandera.common.AnnotationInfo object at 0x16b28dbd0>` |  |
| `longitude_std` | `<pandera.common.AnnotationInfo object at 0x16b28dc70>` |  |
| `height_std` | `<pandera.common.AnnotationInfo object at 0x16b28dd10>` |  |
| `northVelocity` | `<pandera.common.AnnotationInfo object at 0x16b28ddb0>` |  |
| `eastVelocity` | `<pandera.common.AnnotationInfo object at 0x16b28de50>` |  |
| `upVelocity` | `<pandera.common.AnnotationInfo object at 0x16b28def0>` |  |
| `northVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b28df90>` |  |
| `eastVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b28e030>` |  |
| `upVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b28e0d0>` |  |
| `roll_std` | `<pandera.common.AnnotationInfo object at 0x16b28e170>` |  |
| `pitch_std` | `<pandera.common.AnnotationInfo object at 0x16b28e210>` |  |
| `azimuth_std` | `<pandera.common.AnnotationInfo object at 0x16b28e2b0>` |  |

## class `INSPVAASchema`

Schema for the INSPVAA (NovAtel Level-0) DataFrame.

Loaded via :func:`gnatss.loaders.load_novatel`.
Specification: https://docs.novatel.com/OEM7/Content/SPAN_Logs/INSPVA.htm

**Fields**

| Name | Type | Description |
|---|---|---|
| `week` | `<pandera.common.AnnotationInfo object at 0x16b28eb70>` |  |
| `seconds` | `<pandera.common.AnnotationInfo object at 0x16b28ec10>` |  |
| `lat` | `<pandera.common.AnnotationInfo object at 0x16b28ecb0>` |  |
| `lon` | `<pandera.common.AnnotationInfo object at 0x16b28ed50>` |  |
| `alt` | `<pandera.common.AnnotationInfo object at 0x16b28edf0>` |  |
| `north` | `<pandera.common.AnnotationInfo object at 0x16b28ee90>` |  |
| `east` | `<pandera.common.AnnotationInfo object at 0x16b28ef30>` |  |
| `up` | `<pandera.common.AnnotationInfo object at 0x16b28efd0>` |  |
| `roll` | `<pandera.common.AnnotationInfo object at 0x16b28f070>` |  |
| `pitch` | `<pandera.common.AnnotationInfo object at 0x16b28f110>` |  |
| `heading` | `<pandera.common.AnnotationInfo object at 0x16b28f1b0>` |  |
| `time` | `<pandera.common.AnnotationInfo object at 0x16b28f250>` |  |

## class `INSSTDEVSchema`

Schema for the INSSTDEVA (NovAtel Level-0) DataFrame.

Loaded via :func:`gnatss.loaders.load_novatel_std`.
Specification: https://docs.novatel.com/OEM7/Content/SPAN_Logs/INSSTDEV.htm

**Fields**

| Name | Type | Description |
|---|---|---|
| `week` | `<pandera.common.AnnotationInfo object at 0x16b28fa70>` |  |
| `seconds` | `<pandera.common.AnnotationInfo object at 0x16b28fb10>` |  |
| `lat_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fbb0>` |  |
| `lon_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fc50>` |  |
| `alt_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fcf0>` |  |
| `north_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fd90>` |  |
| `east_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fe30>` |  |
| `up_sig` | `<pandera.common.AnnotationInfo object at 0x16b28fed0>` |  |
| `cov_rr` | `<pandera.common.AnnotationInfo object at 0x16b28ff70>` |  |
| `cov_pp` | `<pandera.common.AnnotationInfo object at 0x16b2e4050>` |  |
| `cov_hh` | `<pandera.common.AnnotationInfo object at 0x16b2e40f0>` |  |
| `ext_sol_stat` | `<pandera.common.AnnotationInfo object at 0x16b2e4190>` |  |
| `time_since_update` | `<pandera.common.AnnotationInfo object at 0x16b2e4230>` |  |
| `time` | `<pandera.common.AnnotationInfo object at 0x16b2e42d0>` |  |
