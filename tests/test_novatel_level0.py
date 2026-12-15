"""Tests for TableDef.conform_arrow. Parsing through sfg is tested in test_sfg.py."""

from datetime import UTC, datetime
from pathlib import Path

import pytest

pytest.importorskip("pyiceberg")

import pyarrow as pa  # noqa: E402

from earthscope_sfg_tools.datamodels.iceberg.schemas import (  # noqa: E402
    GNSS_OBSERVATIONS,
    INSSTDEV,
    SOUND_SPEED,
    Scope,
)

DATA = Path(__file__).parent / "data"
SCOPE = Scope("NCB", "GCC1", "2025_A_1126")
T0 = datetime(2025, 1, 1, tzinfo=UTC)


# ---------------------------------------------------------------------------
# conform_arrow
# ---------------------------------------------------------------------------


def test_conform_arrow_stamps_scope_and_reorders():
    parsed = pa.table({"speed": [1500.0], "depth": [1.0], "time": [T0]})
    table = SOUND_SPEED.conform_arrow(parsed, SCOPE, "CTD")
    assert table.schema.equals(SOUND_SPEED.schema.as_arrow())
    assert table.to_pylist() == [
        {
            "Network": "NCB",
            "Station": "GCC1",
            "Campaign": "2025_A_1126",
            "Log_Source": "CTD",
            "time": T0,
            "depth": 1.0,
            "speed": 1500.0,
            "stream_edid": None,
        }
    ]


def test_conform_arrow_fills_missing_nullable_columns():
    parsed = pa.table(
        {
            "time": [T0],
            **{c: [0.1] for c in INSSTDEV.column_names[5:14]},
        }
    )
    table = INSSTDEV.conform_arrow(parsed, SCOPE, "NOV000")
    assert table["ext_sol_stat"].null_count == 1
    assert table["time_since_update"].null_count == 1


def test_conform_arrow_uses_table_scope_column_names():
    table = GNSS_OBSERVATIONS.conform_arrow(_empty_observations(), SCOPE, "NOV000")
    assert table.schema.equals(GNSS_OBSERVATIONS.schema.as_arrow())


@pytest.mark.parametrize(
    "parsed, match",
    [
        (pa.table({"time": [T0], "depth": [1.0], "speed": [1.0], "x": [1]}), "unknown"),
        (
            pa.table({"time": [T0], "depth": [1.0], "speed": [1.0], "Station": ["S"]}),
            "stamped",
        ),
        (pa.table({"time": [T0], "depth": [1.0]}), "missing required column 'speed'"),
        (
            pa.table(
                {"time": [T0], "depth": [1.0], "speed": pa.array([None], pa.float64())}
            ),
            "'speed' has nulls",
        ),
    ],
)
def test_conform_arrow_rejects_schema_drift(parsed, match):
    with pytest.raises(ValueError, match=match):
        SOUND_SPEED.conform_arrow(parsed, SCOPE, "CTD")


def test_conform_arrow_requires_log_source():
    parsed = pa.table({"time": [T0], "depth": [1.0], "speed": [1500.0]})
    with pytest.raises(ValueError, match="Log_Source"):
        SOUND_SPEED.conform_arrow(parsed, SCOPE)


def _empty_observations() -> pa.Table:
    stamped = {"station_id", "Network", "Campaign", "Log_Source", "publish_time"}
    fields = [f for f in GNSS_OBSERVATIONS.schema.as_arrow() if f.name not in stamped]
    return pa.schema(fields).empty_table()
