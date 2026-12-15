# ppp

`earthscope_sfg_tools.datamodels.observationdata.parsing.ppp`

Pandera schema for PPP/RTK kinematic position solutions (.kin output).

## class `KinPositionDataFrame`

Kinematic GNSS position solution stored in TileDB KinPosition arrays.

Columns match KinPositionArraySchema; time is the sparse dimension index.

**Fields**

| Name | Type | Description |
|---|---|---|
| `time` | `<pandera.common.AnnotationInfo object at 0x16b2fc190>` |  |
| `latitude` | `<pandera.common.AnnotationInfo object at 0x16b2fc0f0>` |  |
| `longitude` | `<pandera.common.AnnotationInfo object at 0x16b2fc230>` |  |
| `height` | `<pandera.common.AnnotationInfo object at 0x16b2fc2d0>` |  |
| `east` | `<pandera.common.AnnotationInfo object at 0x16b2fc370>` |  |
| `north` | `<pandera.common.AnnotationInfo object at 0x16b2fc410>` |  |
| `up` | `<pandera.common.AnnotationInfo object at 0x16b2fc4b0>` |  |
| `number_of_satellites` | `<pandera.common.AnnotationInfo object at 0x16b2fc550>` |  |
| `pdop` | `<pandera.common.AnnotationInfo object at 0x16b2fc5f0>` |  |
| `wrms` | `<pandera.common.AnnotationInfo object at 0x16b2fc690>` |  |
