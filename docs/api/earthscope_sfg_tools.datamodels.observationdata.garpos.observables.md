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
| `transponderID` | `<pandera.common.AnnotationInfo object at 0x31740fc50>` |  |
| `pingTime` | `<pandera.common.AnnotationInfo object at 0x31740fcf0>` |  |
| `returnTime` | `<pandera.common.AnnotationInfo object at 0x31740fd90>` |  |
| `tt` | `<pandera.common.AnnotationInfo object at 0x31740fe30>` |  |
| `dbv` | `<pandera.common.AnnotationInfo object at 0x31740fed0>` |  |
| `xc` | `<pandera.common.AnnotationInfo object at 0x31740ff70>` |  |
| `snr` | `<pandera.common.AnnotationInfo object at 0x330a8c050>` |  |
| `tat` | `<pandera.common.AnnotationInfo object at 0x330a8c0f0>` |  |

## class `GARPOSShotDataFrame`

Pandera schema for a GARPOS-ready shot DataFrame.

Extends :class:`AcousticDataFrame` with full ECEF position and
attitude columns for both the transmit (``*0``) and receive (``*1``)
epochs, plus optional position standard deviations.

**Fields**

| Name | Type | Description |
|---|---|---|
| `transponderID` | `<pandera.common.AnnotationInfo object at 0x330a8c7d0>` |  |
| `pingTime` | `<pandera.common.AnnotationInfo object at 0x330a8c870>` |  |
| `returnTime` | `<pandera.common.AnnotationInfo object at 0x330a8c910>` |  |
| `tt` | `<pandera.common.AnnotationInfo object at 0x330a8c9b0>` |  |
| `dbv` | `<pandera.common.AnnotationInfo object at 0x330a8ca50>` |  |
| `xc` | `<pandera.common.AnnotationInfo object at 0x330a8caf0>` |  |
| `snr` | `<pandera.common.AnnotationInfo object at 0x330a8cb90>` |  |
| `tat` | `<pandera.common.AnnotationInfo object at 0x330a8cc30>` |  |
| `head0` | `<pandera.common.AnnotationInfo object at 0x330a8ccd0>` |  |
| `pitch0` | `<pandera.common.AnnotationInfo object at 0x330a8cd70>` |  |
| `roll0` | `<pandera.common.AnnotationInfo object at 0x330a8ce10>` |  |
| `east0` | `<pandera.common.AnnotationInfo object at 0x330a8ceb0>` |  |
| `north0` | `<pandera.common.AnnotationInfo object at 0x330a8cf50>` |  |
| `up0` | `<pandera.common.AnnotationInfo object at 0x330a8cff0>` |  |
| `head1` | `<pandera.common.AnnotationInfo object at 0x330a8d090>` |  |
| `pitch1` | `<pandera.common.AnnotationInfo object at 0x330a8d130>` |  |
| `roll1` | `<pandera.common.AnnotationInfo object at 0x330a8d1d0>` |  |
| `east1` | `<pandera.common.AnnotationInfo object at 0x330a8d270>` |  |
| `north1` | `<pandera.common.AnnotationInfo object at 0x330a8d310>` |  |
| `up1` | `<pandera.common.AnnotationInfo object at 0x330a8d3b0>` |  |
| `east_std0` | `<pandera.common.AnnotationInfo object at 0x330a8d450>` |  |
| `north_std0` | `<pandera.common.AnnotationInfo object at 0x330a8d4f0>` |  |
| `up_std0` | `<pandera.common.AnnotationInfo object at 0x330a8d590>` |  |
| `east_std1` | `<pandera.common.AnnotationInfo object at 0x330a8d630>` |  |
| `north_std1` | `<pandera.common.AnnotationInfo object at 0x330a8d6d0>` |  |
| `up_std1` | `<pandera.common.AnnotationInfo object at 0x330a8d770>` |  |
