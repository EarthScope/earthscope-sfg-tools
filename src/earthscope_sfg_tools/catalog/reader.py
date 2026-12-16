"""
Read access to the Level 0 Iceberg catalog written by the Go ingest
(``src/go``): a local SQLite catalog (``<warehouse>/catalog.db``, catalog
name ``default``) or AWS Glue over an S3 warehouse.

Reads always go through the table's current snapshot. Never read a
warehouse's data folders directly: replacing rows rewrites data files and
leaves the superseded ones on disk until snapshots are expired.
"""

from collections.abc import Iterable
from datetime import datetime, timedelta
from pathlib import Path

import pandas as pd
from pyiceberg.catalog import Catalog, load_catalog
from pyiceberg.exceptions import NoSuchTableError
from pyiceberg.expressions import (
    And,
    BooleanExpression,
    EqualTo,
    GreaterThanOrEqual,
    In,
    LessThan,
    StartsWith,
)

from ..sfg.models import Scope
from .timescales import as_utc, gps_minus_utc

# Catalog namespace (database) of the Level 0 tables.
LEVEL0_NAMESPACE = "gnssa_l0"

# Column each Level 0 table's time window filters on; "time" otherwise. The
# table definitions are the Go binary's (``sfg schema``), not Python's.
_TIME_COLUMN = {
    "travel_times": "T_transmit",
    "gnssa_community_standard": "T_transmit",
    "gnss_observations": "time_gpst",
}


def open_catalog(
    warehouse: str | Path, *, type: str = "sql", region: str | None = None
) -> Catalog:
    """Open the catalog the Go ingest writes.

    Parameters
    ----------
    warehouse : str or Path
        Local warehouse directory (``type="sql"``) or ``s3://`` URI (``"glue"``).
    type : {"sql", "glue"}
    region : str, optional
        AWS region for Glue; the AWS default chain otherwise.
    """
    if type == "sql":
        wh = Path(warehouse).expanduser().resolve()
        if not (wh / "catalog.db").exists():
            raise FileNotFoundError(f"no catalog.db in {wh}")
        return load_catalog(
            "default",
            type="sql",
            uri=f"sqlite:///{wh}/catalog.db",
            warehouse=f"file://{wh}",
        )
    if type == "glue":
        props = {"type": "glue", "warehouse": str(warehouse)}
        if region:
            props["glue.region"] = region
        return load_catalog("default", **props)
    raise ValueError(f"unknown catalog type {type!r} (want 'sql' or 'glue')")


# Separates stream EDID fields; matches the Go datamodels.EDIDSep.
EDID_SEP = "."


def stream_edid(scope: Scope, file_type: str, log_source: str) -> str:
    """The stream EDID of a Level 0 stream: network.station.campaign.file_type.log_source."""
    return EDID_SEP.join(
        (scope.network, scope.station, scope.campaign, file_type, log_source)
    )


class Level0Reader:
    """Scope- and time-windowed reads of the Level 0 tables.

    Parameters
    ----------
    catalog : pyiceberg Catalog
        From :func:`open_catalog`.
    """

    def __init__(self, catalog: Catalog):
        self.catalog = catalog

    def read(
        self,
        table: str,
        scope: Scope,
        start: datetime | str | None = None,
        end: datetime | str | None = None,
        *,
        columns: Iterable[str] | None = None,
        file_type: str | None = None,
        log_source: str | None = None,
        streams: Iterable[str] | None = None,
        where: BooleanExpression | None = None,
    ) -> pd.DataFrame:
        """Rows of a Level 0 table for one scope and UTC window, sorted by time.

        Parameters
        ----------
        table : str
            Level 0 table name, e.g. ``"inspva"``.
        scope : Scope
            Network, station, campaign.
        start, end : datetime or ISO str, optional
            UTC window on the table's time column, start inclusive, end
            exclusive (naive values are UTC).
        columns : iterable of str, optional
            Columns to read; all by default.
        file_type, log_source : str, optional
            Restrict to streams of one source file type (e.g. ``"DFOP00"``)
            and, with both given, one log source.
        streams : iterable of str, optional
            Restrict to these stream EDIDs.
        where : pyiceberg expression, optional
            An extra row filter.
        """
        if scope.station is None or scope.campaign is None:
            raise ValueError(f"Level0Reader.read needs a full scope, got {scope}")
        try:
            tbl = self.catalog.load_table(f"{LEVEL0_NAMESPACE}.{table}")
        except NoSuchTableError:
            raise KeyError(f"no Level 0 table {table!r}") from None
        tcol = _TIME_COLUMN.get(table, "time")
        # Every Level 0 stream EDID starts network.station.campaign.
        expr: BooleanExpression = StartsWith(
            "stream_edid",
            EDID_SEP.join((scope.network, scope.station, scope.campaign, "")),
        )
        if log_source is not None and file_type is None:
            raise ValueError("log_source needs file_type")
        if file_type is not None:
            if log_source is not None:
                expr = And(
                    expr,
                    EqualTo("stream_edid", stream_edid(scope, file_type, log_source)),
                )
            else:
                prefix = EDID_SEP.join(
                    (scope.network, scope.station, scope.campaign, file_type, "")
                )
                expr = And(expr, StartsWith("stream_edid", prefix))
        if streams is not None:
            expr = And(expr, In("stream_edid", set(streams)))
        for bound, op in ((start, GreaterThanOrEqual), (end, LessThan)):
            if bound is not None:
                t = as_utc(bound)
                if tcol == "time_gpst":  # a GPS wall clock in a UTC-typed column
                    t = t + timedelta(seconds=int(gps_minus_utc(t)[0]))
                expr = And(expr, op(tcol, t.isoformat()))
        if where is not None:
            expr = And(expr, where)
        df = tbl.scan(
            row_filter=expr, selected_fields=tuple(columns) if columns else ("*",)
        ).to_pandas()
        if tcol in df.columns:
            df = df.sort_values(tcol, kind="stable").reset_index(drop=True)
        return df
