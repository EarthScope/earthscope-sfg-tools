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
| `time` | `<pandera.common.AnnotationInfo object at 0x31740ca50>` |  |
| `azimuth` | `<pandera.common.AnnotationInfo object at 0x31740c9b0>` |  |
| `pitch` | `<pandera.common.AnnotationInfo object at 0x31740caf0>` |  |
| `roll` | `<pandera.common.AnnotationInfo object at 0x31740cb90>` |  |
| `latitude` | `<pandera.common.AnnotationInfo object at 0x31740cc30>` |  |
| `longitude` | `<pandera.common.AnnotationInfo object at 0x31740ccd0>` |  |
| `height` | `<pandera.common.AnnotationInfo object at 0x31740cd70>` |  |
| `latitude_std` | `<pandera.common.AnnotationInfo object at 0x31740ce10>` |  |
| `longitude_std` | `<pandera.common.AnnotationInfo object at 0x31740ceb0>` |  |
| `height_std` | `<pandera.common.AnnotationInfo object at 0x31740cf50>` |  |
| `northVelocity` | `<pandera.common.AnnotationInfo object at 0x31740cff0>` |  |
| `eastVelocity` | `<pandera.common.AnnotationInfo object at 0x31740d090>` |  |
| `upVelocity` | `<pandera.common.AnnotationInfo object at 0x31740d130>` |  |
| `northVelocity_std` | `<pandera.common.AnnotationInfo object at 0x31740d1d0>` |  |
| `eastVelocity_std` | `<pandera.common.AnnotationInfo object at 0x31740d270>` |  |
| `upVelocity_std` | `<pandera.common.AnnotationInfo object at 0x31740d310>` |  |
| `roll_std` | `<pandera.common.AnnotationInfo object at 0x31740d3b0>` |  |
| `pitch_std` | `<pandera.common.AnnotationInfo object at 0x31740d450>` |  |
| `azimuth_std` | `<pandera.common.AnnotationInfo object at 0x31740d4f0>` |  |

## class `INSPVAASchema`

Schema for the INSPVAA (NovAtel Level-0) DataFrame.

Loaded via :func:`gnatss.loaders.load_novatel`.
Specification: https://docs.novatel.com/OEM7/Content/SPAN_Logs/INSPVA.htm

**Fields**

| Name | Type | Description |
|---|---|---|
| `week` | `<pandera.common.AnnotationInfo object at 0x31740ddb0>` |  |
| `seconds` | `<pandera.common.AnnotationInfo object at 0x31740de50>` |  |
| `lat` | `<pandera.common.AnnotationInfo object at 0x31740def0>` |  |
| `lon` | `<pandera.common.AnnotationInfo object at 0x31740df90>` |  |
| `alt` | `<pandera.common.AnnotationInfo object at 0x31740e030>` |  |
| `north` | `<pandera.common.AnnotationInfo object at 0x31740e0d0>` |  |
| `east` | `<pandera.common.AnnotationInfo object at 0x31740e170>` |  |
| `up` | `<pandera.common.AnnotationInfo object at 0x31740e210>` |  |
| `roll` | `<pandera.common.AnnotationInfo object at 0x31740e2b0>` |  |
| `pitch` | `<pandera.common.AnnotationInfo object at 0x31740e350>` |  |
| `heading` | `<pandera.common.AnnotationInfo object at 0x31740e3f0>` |  |
| `time` | `<pandera.common.AnnotationInfo object at 0x31740e490>` |  |

## class `INSSTDEVSchema`

Schema for the INSSTDEVA (NovAtel Level-0) DataFrame.

Loaded via :func:`gnatss.loaders.load_novatel_std`.
Specification: https://docs.novatel.com/OEM7/Content/SPAN_Logs/INSSTDEV.htm

**Fields**

| Name | Type | Description |
|---|---|---|
| `week` | `<pandera.common.AnnotationInfo object at 0x31740ecb0>` |  |
| `seconds` | `<pandera.common.AnnotationInfo object at 0x31740ed50>` |  |
| `lat_sig` | `<pandera.common.AnnotationInfo object at 0x31740edf0>` |  |
| `lon_sig` | `<pandera.common.AnnotationInfo object at 0x31740ee90>` |  |
| `alt_sig` | `<pandera.common.AnnotationInfo object at 0x31740ef30>` |  |
| `north_sig` | `<pandera.common.AnnotationInfo object at 0x31740efd0>` |  |
| `east_sig` | `<pandera.common.AnnotationInfo object at 0x31740f070>` |  |
| `up_sig` | `<pandera.common.AnnotationInfo object at 0x31740f110>` |  |
| `cov_rr` | `<pandera.common.AnnotationInfo object at 0x31740f1b0>` |  |
| `cov_pp` | `<pandera.common.AnnotationInfo object at 0x31740f250>` |  |
| `cov_hh` | `<pandera.common.AnnotationInfo object at 0x31740f2f0>` |  |
| `ext_sol_stat` | `<pandera.common.AnnotationInfo object at 0x31740f390>` |  |
| `time_since_update` | `<pandera.common.AnnotationInfo object at 0x31740f430>` |  |
| `time` | `<pandera.common.AnnotationInfo object at 0x31740f4d0>` |  |
