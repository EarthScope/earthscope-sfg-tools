# observables

`earthscope_sfg_tools.datamodels.observationdata.garpos.observables`

Pandera dataframe schemas used by migrated parsing workflows.

## class `AcousticDataFrame`

Base Pandera schema for raw acoustic ranging data.

Defines the minimal set of columns required by all acoustic shot
DataFrames: transponder ID, ping and return timestamps (GPS seconds),
one-way travel time, signal diagnostics, TAT, and SNR.

**Fields**

| Name | Type | Description |
|---|---|---|
| `transponderID` | `<pandera.common.AnnotationInfo object at 0x16b2e4a50>` |  |
| `pingTime` | `<pandera.common.AnnotationInfo object at 0x16b2e4af0>` |  |
| `returnTime` | `<pandera.common.AnnotationInfo object at 0x16b2e4b90>` |  |
| `tt` | `<pandera.common.AnnotationInfo object at 0x16b2e4c30>` |  |
| `dbv` | `<pandera.common.AnnotationInfo object at 0x16b2e4cd0>` |  |
| `xc` | `<pandera.common.AnnotationInfo object at 0x16b2e4d70>` |  |
| `snr` | `<pandera.common.AnnotationInfo object at 0x16b2e4e10>` |  |
| `tat` | `<pandera.common.AnnotationInfo object at 0x16b2e4eb0>` |  |

## class `GARPOSShotDataFrame`

Pandera schema for a GARPOS-ready shot DataFrame.

Extends :class:`AcousticDataFrame` with full ECEF position and
attitude columns for both the transmit (``*0``) and receive (``*1``)
epochs, plus optional position standard deviations.

**Fields**

| Name | Type | Description |
|---|---|---|
| `transponderID` | `<pandera.common.AnnotationInfo object at 0x16b2e5590>` |  |
| `pingTime` | `<pandera.common.AnnotationInfo object at 0x16b2e5630>` |  |
| `returnTime` | `<pandera.common.AnnotationInfo object at 0x16b2e56d0>` |  |
| `tt` | `<pandera.common.AnnotationInfo object at 0x16b2e5770>` |  |
| `dbv` | `<pandera.common.AnnotationInfo object at 0x16b2e5810>` |  |
| `xc` | `<pandera.common.AnnotationInfo object at 0x16b2e58b0>` |  |
| `snr` | `<pandera.common.AnnotationInfo object at 0x16b2e5950>` |  |
| `tat` | `<pandera.common.AnnotationInfo object at 0x16b2e59f0>` |  |
| `head0` | `<pandera.common.AnnotationInfo object at 0x16b2e5a90>` |  |
| `pitch0` | `<pandera.common.AnnotationInfo object at 0x16b2e5b30>` |  |
| `roll0` | `<pandera.common.AnnotationInfo object at 0x16b2e5bd0>` |  |
| `east0` | `<pandera.common.AnnotationInfo object at 0x16b2e5c70>` |  |
| `north0` | `<pandera.common.AnnotationInfo object at 0x16b2e5d10>` |  |
| `up0` | `<pandera.common.AnnotationInfo object at 0x16b2e5db0>` |  |
| `head1` | `<pandera.common.AnnotationInfo object at 0x16b2e5e50>` |  |
| `pitch1` | `<pandera.common.AnnotationInfo object at 0x16b2e5ef0>` |  |
| `roll1` | `<pandera.common.AnnotationInfo object at 0x16b2e5f90>` |  |
| `east1` | `<pandera.common.AnnotationInfo object at 0x16b2e6030>` |  |
| `north1` | `<pandera.common.AnnotationInfo object at 0x16b2e60d0>` |  |
| `up1` | `<pandera.common.AnnotationInfo object at 0x16b2e6170>` |  |
| `east_std0` | `<pandera.common.AnnotationInfo object at 0x16b2e6210>` |  |
| `north_std0` | `<pandera.common.AnnotationInfo object at 0x16b2e62b0>` |  |
| `up_std0` | `<pandera.common.AnnotationInfo object at 0x16b2e6350>` |  |
| `east_std1` | `<pandera.common.AnnotationInfo object at 0x16b2e63f0>` |  |
| `north_std1` | `<pandera.common.AnnotationInfo object at 0x16b2e6490>` |  |
| `up_std1` | `<pandera.common.AnnotationInfo object at 0x16b2e6530>` |  |

## class `IMUPositionDataFrame`

IMU/INS position and orientation solution stored in TileDB IMUPosition arrays.

Columns match IMUPositionArraySchema; time is the sparse dimension index.
Std-dev fields are nullable because they may not be populated by all receivers.

**Fields**

| Name | Type | Description |
|---|---|---|
| `time` | `<pandera.common.AnnotationInfo object at 0x16b28d6d0>` |  |
| `azimuth` | `<pandera.common.AnnotationInfo object at 0x16b2e68f0>` |  |
| `pitch` | `<pandera.common.AnnotationInfo object at 0x16b2e6990>` |  |
| `roll` | `<pandera.common.AnnotationInfo object at 0x16b2e6a30>` |  |
| `latitude` | `<pandera.common.AnnotationInfo object at 0x16b2e6ad0>` |  |
| `longitude` | `<pandera.common.AnnotationInfo object at 0x16b2e6b70>` |  |
| `height` | `<pandera.common.AnnotationInfo object at 0x16b2e6c10>` |  |
| `northVelocity` | `<pandera.common.AnnotationInfo object at 0x16b2e6cb0>` |  |
| `eastVelocity` | `<pandera.common.AnnotationInfo object at 0x16b2e6d50>` |  |
| `upVelocity` | `<pandera.common.AnnotationInfo object at 0x16b2e6df0>` |  |
| `latitude_std` | `<pandera.common.AnnotationInfo object at 0x16b2e6e90>` |  |
| `longitude_std` | `<pandera.common.AnnotationInfo object at 0x16b2e6f30>` |  |
| `height_std` | `<pandera.common.AnnotationInfo object at 0x16b2e6fd0>` |  |
| `northVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b2e7070>` |  |
| `eastVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b2e7110>` |  |
| `upVelocity_std` | `<pandera.common.AnnotationInfo object at 0x16b2e71b0>` |  |
| `roll_std` | `<pandera.common.AnnotationInfo object at 0x16b2e7250>` |  |
| `pitch_std` | `<pandera.common.AnnotationInfo object at 0x16b2e72f0>` |  |
| `azimuth_std` | `<pandera.common.AnnotationInfo object at 0x16b2e7390>` |  |
