# posfilter

`earthscope_sfg_tools.catalog.posfilter`

Export a GNATSS posfilter run from the Level 0 catalog.

:func:`export_posfilter` writes, for one site window, the files GNATSS's own
loaders read (so its time joins and column handling stay GNATSS's) and a
``config.yaml`` pointing at them:

- ``INSPVAA.dat`` / ``INSSTDEVA.dat``: NovAtel ASCII logs rebuilt from
  ``inspva`` / ``insstdev``, with the logged time and INS statuses so
  GNATSS's FINESTEERING / INS_SOLUTION_GOOD filter applies as on raw logs.
  The ``inspva`` rows of a positions stream (DFOP00) are left out: they
  repeat the NOV000 solution at ping times.
- ``GPS_POS_FREED``: antenna positions, GNATSS "legacy" format. For DFOP00,
  the INS positions its ``inspva`` rows log at each ping, with the INS
  position sigmas (see :func:`insstdev_sigmas`); for other file types,
  ``gnss_antenna_positions`` with its sigmas as logged or from ``insstdev``.
- ``pxp_tt``: one line per ping, J2000 transmit time and the two-way travel
  time [µs] to each transponder (GNATSS "legacy" format, ``is_j2k``).
- ``sound_speed.txt`` (optional): the sound speed profile, depth negative
  down, for the GNATSS solver.

With ``solver=SolverOptions(...)`` the config also has a ``solver`` section,
so ``gnatss run config.yaml`` goes on from the posfilter's GNSS-A Level 1
frame (``output/gps_solution.csv``) to the array position.

Travel times follow GNATSS's own DFOP00 loader: the exported time is the
logged range minus the transceiver trigger delay, and each transponder's
turn-around time (TAT) is its ``internal_delay``, which the solver removes.
GNATSS places a reply at ping time + travel time, so keeping the TAT in puts
it at the time the reply arrived. The TAT comes from the site metadata (see
:func:`internal_delays`) and must be constant over the window.

``config.yaml`` is written as JSON, which YAML loaders read unchanged.

## class `ExportSummary`

What an export wrote, kept and dropped (also written as summary.json).

**Fields**

| Name | Type | Description |
|---|---|---|
| `out_dir` | `str` |  |
| `site_id` | `str` |  |
| `survey` | `Union` |  |
| `start` | `str` |  |
| `end` | `str` |  |
| `inspva_rows` | `int` |  |
| `inspva_good` | `int` |  |
| `insstdev_rows` | `int` |  |
| `insstdev_good` | `int` |  |
| `gps_rows` | `int` |  |
| `gps_dropped_no_sigma` | `int` |  |
| `gps_table` | `str` |  |
| `gps_sigmas` | `str` |  |
| `pings` | `int` |  |
| `replies` | `int` |  |
| `internal_delays` | `dict` |  |
| `sound_speed_rows` | `int` |  |
| `warnings` | `list` |  |

## class `SolverOptions`

GNATSS solver settings an export writes to ``config.yaml``.

``gps_sigma_limit`` drops shots whose antenna 3D sigma [m] exceeds it
(GNATSS takes the square root of the summed squared covariance
diagonals). GNATSS's default, 0.05, suits PPP; the posfilter's Kalman
covariances from the SV3 GNSS stream are ~0.2 m^2 per axis, which that
default rejects entirely.

**Fields**

| Name | Type | Description |
|---|---|---|
| `gps_sigma_limit` | `float` |  |
| `distance_limit` | `float` |  |
| `harmonic_mean_start_depth` | `float` |  |

## `export_posfilter(reader: earthscope_sfg_tools.catalog.reader.Level0Reader, site: earthscope_sfg_tools.catalog.site.PosfilterSite, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, out_dir: str | pathlib.Path, *, positions: str = 'DFOP00', sound_speed: bool = True, solver: earthscope_sfg_tools.catalog.posfilter.SolverOptions | None = None, position_sigmas: str | None = None) -> earthscope_sfg_tools.catalog.posfilter.ExportSummary`

Export a GNATSS posfilter run for ``site``'s window into ``out_dir``.

Parameters
----------
reader : Level0Reader
    Over the Level 0 catalog.
site : PosfilterSite
    Site parameters and window (:meth:`PosfilterSite.from_metadata`).
scope : Scope
    Network, station, campaign of the Level 0 rows.
out_dir : str or Path
    Directory to write; created if needed.
positions : str
    File type of the antenna position stream: ``"DFOP00"`` (its
    ``inspva`` rows, the INS position at each ping) or ``"QCPIN"``
    (``gnss_antenna_positions``); a PPP table replaces this at Level 2.
sound_speed : bool
    Also export the latest sound speed profile at or before the window end.
solver : SolverOptions, optional
    Add a GNATSS ``solver`` section; needs the sound speed profile.
position_sigmas : str, optional
    Antenna sigmas: ``"logged"`` (the stream's own) or ``"insstdev"``
    (:func:`insstdev_sigmas`, for streams that log the INS position).
    By default ``"insstdev"`` for ``inspva`` positions, which have no
    sigmas of their own, and ``"logged"`` otherwise.

Returns
-------
ExportSummary

## `gnatss_config(site: earthscope_sfg_tools.catalog.site.PosfilterSite, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, out_dir: pathlib.Path, *, internal_delays: dict[str, float], solver: earthscope_sfg_tools.catalog.posfilter.SolverOptions | None = None) -> dict`

The GNATSS configuration for an export in ``out_dir``.

Always a ``posfilter`` section; a ``solver`` section too when ``solver``
is given, reading the exported ``sound_speed.txt``. The metadata heights
are ellipsoidal, so the geoid undulation (which GNATSS adds to them) is 0.

## `inspva_positions(df: pandas.core.frame.DataFrame) -> pandas.core.frame.DataFrame`

``inspva`` rows as antenna positions: ECEF from lat/lon/alt (WGS84,
ellipsoidal height), one row per time, null sigmas (``inspva`` has none;
take them from :func:`insstdev_sigmas`).

## `insstdev_sigmas(gps: pandas.core.frame.DataFrame, insstdev: pandas.core.frame.DataFrame, *, tolerance: float = 1.0) -> pandas.core.frame.DataFrame`

``gps`` with its ECEF sigmas replaced by the INS position sigmas.

For positions from the INS solution: the SV3 GNSS block logged the INS
position with the receiver's single-point sigmas (13-17 m at NBR1,
against 1-2 m from INSSTDEV), and with those GNATSS's Kalman filter
follows the integrated INS velocity instead, drifting metres from the
track; ``inspva`` positions have no sigmas at all. Each row takes the
nearest ``insstdev`` row within ``tolerance`` seconds (lat/lon/alt sigmas as
north/east/up), rotated to ECEF at the row's position (the diagonal of
R diag(sig^2) R^T). Rows without one get null sigmas, which
:func:`write_gps_pos_freed` drops.

## `internal_delays(df: pandas.core.frame.DataFrame, site: earthscope_sfg_tools.catalog.site.PosfilterSite) -> tuple[dict[str, float], list[str]]`

Each transponder's turn-around time [s] for GNATSS ``internal_delay``,
and warnings.

The site metadata's TAT wins: the TAT the SV3 logs per reply is its own
setting, which is not updated when a transponder is reprogrammed (NBR1
2025: logged 0.20/0.32/0.44 s after the change to 0.08/0.36/0.64 s; only
the metadata values fit the acoustic geometry). The logged TAT is used
only when the metadata has none, and must then be constant over the
window; a logged TAT disagreeing with the metadata is a warning.

## `novatel_crc32(text: str) -> int`

NovAtel's CRC-32 of a log's text between '#' and '*' (zlib's CRC-32
without the initial and final inversion).

## `write_gps_pos_freed(df: pandas.core.frame.DataFrame, path: pathlib.Path) -> tuple[int, int]`

Write antenna positions as GPS_POS_FREED; rows without sigmas are
dropped (GNATSS needs them). Returns (written, dropped).

## `write_inspvaa(df: pandas.core.frame.DataFrame, path: pathlib.Path) -> int`

Write inspva rows as INSPVAA logs; returns how many GNATSS keeps.
Rows without a logged status are written as UNKNOWN and so dropped.

## `write_insstdeva(df: pandas.core.frame.DataFrame, path: pathlib.Path) -> int`

Write insstdev rows as INSSTDEVA logs; returns how many GNATSS keeps.

## `write_pxp_tt(df: pandas.core.frame.DataFrame, site: earthscope_sfg_tools.catalog.site.PosfilterSite, path: pathlib.Path) -> tuple[int, int]`

Write travel times as pxp_tt (J2000 transmit time, µs per transponder
in ``site.transponders`` order, 0 = no reply): the logged range minus the
trigger delay, TAT left in for GNATSS's ``internal_delay``.

Returns (pings, replies). Raises if a reply comes from a transponder the
site does not list.

## `write_sound_speed(df: pandas.core.frame.DataFrame, path: pathlib.Path) -> int`

Write one profile as GNATSS reads it: ``depth speed``, depth negative down.
