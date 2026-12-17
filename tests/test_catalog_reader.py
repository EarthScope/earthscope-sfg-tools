from datetime import datetime, timedelta, timezone

import pyarrow as pa
import pytest
from pyiceberg.catalog.sql import SqlCatalog

from earthscope_sfg_tools.catalog import Level0Reader, open_catalog, stream_edid
from earthscope_sfg_tools.sfg.models import Scope

SCOPE = Scope("cascadia-gorda", "NBR1", "2025_A_1126")
OTHER = Scope("cascadia-gorda", "NCC1", "2025_A_1126")
T0 = datetime(2025, 9, 15, tzinfo=timezone.utc)

# The columns of the Go inspva and travel_times tables these tests read
# (the full definitions are the sfg binary's, see `sfg schema`).
INSPVA = pa.schema(
    [
        pa.field("stream_edid", pa.string(), nullable=False),
        pa.field("time", pa.timestamp("us", tz="UTC"), nullable=False),
        pa.field("heading", pa.float64()),
        pa.field("ins_status", pa.string()),
    ]
)
TRAVEL_TIMES = pa.schema(
    [
        pa.field("stream_edid", pa.string(), nullable=False),
        pa.field("T_transmit", pa.timestamp("us", tz="UTC"), nullable=False),
    ]
)


def _inspva(scope, n, log_source="INSPVAA", file_type="NOV000"):
    edid = stream_edid(scope, file_type, log_source)
    rows = reversed(range(n))  # written out of order; read sorts
    return pa.Table.from_pylist(
        [
            {
                "stream_edid": edid,
                "time": T0 + timedelta(seconds=i),
                "heading": float(i),
                "ins_status": "INS_SOLUTION_GOOD",
            }
            for i in rows
        ],
        schema=INSPVA,
    )


@pytest.fixture
def warehouse(tmp_path):
    cat = SqlCatalog(
        "default",
        uri=f"sqlite:///{tmp_path}/catalog.db",
        warehouse=f"file://{tmp_path}",
    )
    cat.create_namespace_if_not_exists("gnssa_l0")
    tbl = cat.create_table("gnssa_l0.inspva", INSPVA)
    cat.create_table("gnssa_l0.travel_times", TRAVEL_TIMES)
    tbl.append(_inspva(SCOPE, 10))
    tbl.append(_inspva(OTHER, 4))
    tbl.append(_inspva(SCOPE, 3, file_type="OTHER"))
    return tmp_path


def test_read_scope_window_and_order(warehouse):
    r = Level0Reader(open_catalog(warehouse))
    df = r.read(
        "inspva",
        SCOPE,
        T0 + timedelta(seconds=2),
        T0 + timedelta(seconds=5),
        file_type="NOV000",
    )
    assert list(df["heading"]) == [2.0, 3.0, 4.0]  # end exclusive, sorted by time
    assert df["stream_edid"].str.startswith("cascadia-gorda.NBR1.").all()
    assert str(df["time"].dt.tz) == "UTC"


def test_read_streams_and_columns(warehouse):
    r = Level0Reader(open_catalog(warehouse))
    assert len(r.read("inspva", SCOPE)) == 13  # both file types
    assert len(r.read("inspva", SCOPE, file_type="OTHER")) == 3
    df = r.read(
        "inspva",
        SCOPE,
        file_type="NOV000",
        log_source="INSPVAA",
        columns=["time", "ins_status"],
    )
    assert list(df.columns) == ["time", "ins_status"] and len(df) == 10
    assert r.read("travel_times", SCOPE).empty


def test_errors(tmp_path, warehouse):
    with pytest.raises(FileNotFoundError):
        open_catalog(tmp_path / "missing")
    r = Level0Reader(open_catalog(warehouse))
    with pytest.raises(KeyError):
        r.read("garpos", SCOPE)
    with pytest.raises(ValueError):
        r.read("inspva", SCOPE, log_source="INSPVAA")
    with pytest.raises(ValueError):
        r.read("inspva", Scope("cascadia-gorda"))
