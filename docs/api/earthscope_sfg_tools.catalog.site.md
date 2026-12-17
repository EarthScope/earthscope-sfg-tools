# site

`earthscope_sfg_tools.catalog.site`

Site parameters for a GNATSS posfilter run, from the EarthScope site and
campaign metadata (``datamodels.metadata.earthscope``).

A run covers one window: a campaign survey's, or an explicit one. The
transponders are the benchmarks the survey names (or all), each active over
the window. Missing metadata is an error rather than a default: a wrong
array center or lever arm silently moves every transducer position.

## class `PosfilterSite`

Everything a posfilter run needs from the site metadata.

``atd_offset`` is (forward, rightward, downward) in metres, the GNATSS
body frame, from the metadata's ``AtdOffset`` (x, y, z) taken in that
order. ``trigger_delay`` is the transceiver delay [s] included in the
logged two-way range (0 when the metadata says it is not included).

**Fields**

| Name | Type | Description |
|---|---|---|
| `site_id` | `str` |  |
| `start` | `datetime` |  |
| `end` | `datetime` |  |
| `array_center` | `tuple` |  |
| `transponders` | `tuple` |  |
| `atd_offset` | `tuple` |  |
| `trigger_delay` | `float` |  |
| `survey` | `Union` |  |

**Methods**

### `PosfilterSite.by_mt_id(self) -> dict[str, earthscope_sfg_tools.catalog.site.PosfilterTransponder]`

Transponders keyed by travel_times.MT_ID, e.g. ``IR5209``.


## class `PosfilterTransponder`

A seafloor transponder as GNATSS names and places it.

**Fields**

| Name | Type | Description |
|---|---|---|
| `pxp_id` | `str` |  |
| `address` | `str` |  |
| `lat` | `float` |  |
| `lon` | `float` |  |
| `height` | `float` |  |
| `tat` | `Union` |  |
