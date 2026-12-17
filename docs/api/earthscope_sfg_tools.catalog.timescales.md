# timescales

`earthscope_sfg_tools.catalog.timescales`

Time-scale conversions between the catalog (UTC) and the processing codes.

Level 0 stores every time as UTC (``timestamptz``). GNATSS works on the GPS
clock: NovAtel logs carry GPS week + time of week, and GNATSS's single
"J2000" scale is seconds of the GPS calendar since 2000-01-01T12:00:00
(``gps_ws_time_to_astrotime`` labels the GPS calendar as TT and subtracts
the J2000 epoch). Both are derived here from UTC with the leap-second table,
so epochs before 2017 get their own GPS-UTC offset rather than a fixed 18 s.

## `as_utc(t: datetime.datetime | str) -> datetime.datetime`

t as an aware UTC datetime; naive values and ISO strings are taken as UTC.

## `gps_minus_utc(t) -> numpy.ndarray`

GPS-UTC in whole seconds at UTC instant(s) t (0 before 1981-07-01).

## `gps_week_tow(t) -> tuple[numpy.ndarray, numpy.ndarray]`

GPS week and time of week [s] at UTC instant(s) t.

## `utc_to_gps_clock(t) -> pandas.core.indexes.datetimes.DatetimeIndex`

The GPS clock reading (naive) at UTC instant(s) t.

## `utc_to_j2000(t) -> numpy.ndarray`

GNATSS J2000 seconds (GPS calendar since 2000-01-01T12:00) at UTC t.
