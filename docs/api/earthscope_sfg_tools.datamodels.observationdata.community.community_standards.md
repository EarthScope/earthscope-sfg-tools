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
| `MT_ID` | `<pandera.common.AnnotationInfo object at 0x330823e00>` |  |
| `TravelTime` | `<pandera.common.AnnotationInfo object at 0x33090bb10>` |  |
| `T_transmit` | `<pandera.common.AnnotationInfo object at 0x3309f5950>` |  |
| `X_transmit` | `<pandera.common.AnnotationInfo object at 0x3176c0180>` |  |
| `Y_transmit` | `<pandera.common.AnnotationInfo object at 0x3309adba0>` |  |
| `Z_transmit` | `<pandera.common.AnnotationInfo object at 0x31768cdd0>` |  |
| `T_receive` | `<pandera.common.AnnotationInfo object at 0x1052a29c0>` |  |
| `X_receive` | `<pandera.common.AnnotationInfo object at 0x1052a28b0>` |  |
| `Y_receive` | `<pandera.common.AnnotationInfo object at 0x330a31b50>` |  |
| `Z_receive` | `<pandera.common.AnnotationInfo object at 0x330a31c50>` |  |
| `TDC_ID` | `<pandera.common.AnnotationInfo object at 0x3309de300>` |  |
| `aSNR` | `<pandera.common.AnnotationInfo object at 0x3309de3f0>` |  |
| `acc` | `<pandera.common.AnnotationInfo object at 0x330a2b150>` |  |
| `dbV` | `<pandera.common.AnnotationInfo object at 0x330a6c050>` |  |
| `quality_flag` | `<pandera.common.AnnotationInfo object at 0x330953790>` |  |
| `ant_X0` | `<pandera.common.AnnotationInfo object at 0x3309a2690>` |  |
| `ant_Y0` | `<pandera.common.AnnotationInfo object at 0x3309a2510>` |  |
| `ant_Z0` | `<pandera.common.AnnotationInfo object at 0x105374310>` |  |
| `ant_sigX0` | `<pandera.common.AnnotationInfo object at 0x105374260>` |  |
| `ant_sigY0` | `<pandera.common.AnnotationInfo object at 0x317688190>` |  |
| `ant_sigZ0` | `<pandera.common.AnnotationInfo object at 0x3309bf110>` |  |
| `ant_X1` | `<pandera.common.AnnotationInfo object at 0x3309bf2f0>` |  |
| `ant_Y1` | `<pandera.common.AnnotationInfo object at 0x3309bf390>` |  |
| `ant_Z1` | `<pandera.common.AnnotationInfo object at 0x3309bf430>` |  |
| `ant_sigX1` | `<pandera.common.AnnotationInfo object at 0x3309bf4d0>` |  |
| `ant_sigY1` | `<pandera.common.AnnotationInfo object at 0x3309bf570>` |  |
| `ant_sigZ1` | `<pandera.common.AnnotationInfo object at 0x3309bf610>` |  |
| `heading0` | `<pandera.common.AnnotationInfo object at 0x3309bf6b0>` |  |
| `pitch0` | `<pandera.common.AnnotationInfo object at 0x3309bf750>` |  |
| `roll0` | `<pandera.common.AnnotationInfo object at 0x3309bf7f0>` |  |
| `roll1` | `<pandera.common.AnnotationInfo object at 0x3309bf890>` |  |
