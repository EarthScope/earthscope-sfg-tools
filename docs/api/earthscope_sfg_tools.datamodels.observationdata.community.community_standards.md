# community_standards

`earthscope_sfg_tools.datamodels.observationdata.community.community_standards`

Community-standard data models for GNSS-A acoustic exchange.

## class `SFGDSTFSeafloorAcousticData`

Pandera schema for the SFG DSTF seafloor acoustic exchange format.

Defines the required columns (MT ID, travel time, transmit/receive
timestamps and ECEF positions) and optional diagnostic/quality
columns (SNR, dBV, cross-correlation, attitude, position
uncertainties) for data exchange between GNSS-A processing systems.

**Fields**

| Name | Type | Description |
|---|---|---|
| `MT_ID` | `<pandera.common.AnnotationInfo object at 0x16b2ac980>` |  |
| `TravelTime` | `<pandera.common.AnnotationInfo object at 0x16b27e0d0>` |  |
| `T_transmit` | `<pandera.common.AnnotationInfo object at 0x16b27d590>` |  |
| `X_transmit` | `<pandera.common.AnnotationInfo object at 0x16af976f0>` |  |
| `Y_transmit` | `<pandera.common.AnnotationInfo object at 0x1575f3bb0>` |  |
| `Z_transmit` | `<pandera.common.AnnotationInfo object at 0x1575dbbf0>` |  |
| `T_receive` | `<pandera.common.AnnotationInfo object at 0x157764f30>` |  |
| `X_receive` | `<pandera.common.AnnotationInfo object at 0x10157a8b0>` |  |
| `Y_receive` | `<pandera.common.AnnotationInfo object at 0x16b0d3350>` |  |
| `Z_receive` | `<pandera.common.AnnotationInfo object at 0x16b0d3550>` |  |
| `TDC_ID` | `<pandera.common.AnnotationInfo object at 0x16b225400>` |  |
| `aSNR` | `<pandera.common.AnnotationInfo object at 0x16b2256d0>` |  |
| `acc` | `<pandera.common.AnnotationInfo object at 0x16b295550>` |  |
| `dbV` | `<pandera.common.AnnotationInfo object at 0x16b296c10>` |  |
| `quality_flag` | `<pandera.common.AnnotationInfo object at 0x16b222ea0>` |  |
| `ant_X0` | `<pandera.common.AnnotationInfo object at 0x16b2a8a10>` |  |
| `ant_Y0` | `<pandera.common.AnnotationInfo object at 0x16b2a87d0>` |  |
| `ant_Z0` | `<pandera.common.AnnotationInfo object at 0x10162c260>` |  |
| `ant_sigX0` | `<pandera.common.AnnotationInfo object at 0x10162c1b0>` |  |
| `ant_sigY0` | `<pandera.common.AnnotationInfo object at 0x16b277f70>` |  |
| `ant_sigZ0` | `<pandera.common.AnnotationInfo object at 0x16b277c50>` |  |
| `ant_X1` | `<pandera.common.AnnotationInfo object at 0x16b28c230>` |  |
| `ant_Y1` | `<pandera.common.AnnotationInfo object at 0x16b28c190>` |  |
| `ant_Z1` | `<pandera.common.AnnotationInfo object at 0x16b28c2d0>` |  |
| `ant_sigX1` | `<pandera.common.AnnotationInfo object at 0x16b28c370>` |  |
| `ant_sigY1` | `<pandera.common.AnnotationInfo object at 0x16b28c410>` |  |
| `ant_sigZ1` | `<pandera.common.AnnotationInfo object at 0x16b28c4b0>` |  |
| `heading0` | `<pandera.common.AnnotationInfo object at 0x16b28c550>` |  |
| `pitch0` | `<pandera.common.AnnotationInfo object at 0x16b28c5f0>` |  |
| `roll0` | `<pandera.common.AnnotationInfo object at 0x16b28c690>` |  |
| `roll1` | `<pandera.common.AnnotationInfo object at 0x16b28c730>` |  |
