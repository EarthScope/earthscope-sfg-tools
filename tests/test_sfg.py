"""Integration tests of the ``sfg`` SDK against the real binary.

Skipped when no binary is found. Catalogs are local SQLite warehouses in
``tmp_path``; nothing here touches Glue.
"""

import json
import logging
import re
import os
from datetime import date
from pathlib import Path

import pyarrow as pa
import pyarrow.parquet as pq
import pytest

from earthscope_sfg_tools.sfg import (
    BinaryNotFoundError,
    Catalog,
    QcOptions,
    Scope,
    Sfg,
    SfgError,
    SfgPartialError,
    SfgUsageError,
)

DATA = Path(__file__).parent / "data"
NOV000 = DATA / "test_gcc1_20250821_205746_00062_NOV000.bin"  # cold start: no rows
NOV770 = DATA / "test_20260331_174553_00030_NOV770.raw"  # two antennas
DFOP00 = DATA / "test_gcc1_20250822_DFOP00.raw"
SCOPE = Scope("NCB", "GCC1", "2025_A_1126")
PREFIX = "NCB.GCC1.2025_A_1126."


@pytest.fixture(scope="module")
def sfg():
    try:
        return Sfg()
    except BinaryNotFoundError:
        pytest.skip("sfg binary not available")


@pytest.fixture
def local(tmp_path, sfg):
    return Sfg(Catalog.local(tmp_path / "warehouse"), binary=sfg.binary)


@pytest.fixture(scope="module")
def rinex_file(sfg, tmp_path_factory):
    out = tmp_path_factory.mktemp("rinex")
    res = sfg.rinex_export(
        out,
        paths=NOV770,
        log_source="NOV770.RANGECMP5B",
        settings={"marker_name": "GCC1"},
    )
    assert len(res.paths) == 1
    assert res.outputs[0].kind == "file" and res.outputs[0].rows > 0
    assert res.inputs[0].path == str(NOV770)
    return res.paths[0]


# ----------------------------------------------------------------------
# parse
# ----------------------------------------------------------------------


def test_parse_dfop00_gives_every_table_from_one_run(sfg):
    tables = sfg.parse(DFOP00, SCOPE, file_types=["DFOP00"])
    assert set(tables) == {
        "inspva",
        "travel_times",
        "gnssa_community_standard",
        "attitude_ahrs",
        "gnss_antenna_positions",
    }
    for t in tables.values():
        assert t.num_rows > 0
        assert all(
            s.startswith(PREFIX + "DFOP00.") for s in t["stream_edid"].to_pylist()
        )


def test_parse_one_table(sfg):
    table = sfg.parse([DFOP00], str(SCOPE), file_types=["DFOP00"], table="travel_times")
    assert isinstance(table, pa.Table)
    assert table.num_rows > 0


def test_parse_without_rows_keeps_the_schema(sfg):
    assert sfg.parse(NOV000, SCOPE, file_types=["NOV000"]) == {}
    empty = sfg.parse(NOV000, SCOPE, file_types=["NOV000"], table="inspva")
    full = sfg.parse(DFOP00, SCOPE, file_types=["DFOP00"], table="inspva")
    assert empty.num_rows == 0 and empty.schema.names == full.schema.names


def test_export_without_rows_keeps_the_schema(local):
    local.ingest(DFOP00, SCOPE)
    empty = local.export("nomatch", table="inspva", columns=["stream_edid", "time"])
    assert empty.num_rows == 0 and empty.schema.names == ["stream_edid", "time"]


@pytest.mark.parametrize("name", ["RANGECMP5B", "RANGECMP5B_1"])
def test_parse_one_stream(sfg, name):
    table = sfg.parse(
        NOV770,
        SCOPE,
        file_types=["NOV770"],
        table="gnss_observations",
        log_source=f"NOV770.{name}",
    )
    assert set(table["stream_edid"].to_pylist()) == {f"{PREFIX}NOV770.{name}"}


def test_parse_files_writes_standard_layout(sfg, tmp_path):
    res = sfg.parse_files(
        DFOP00, SCOPE, tmp_path, tables=["inspva", "sound_speed"], file_prefix="run1"
    )
    assert res.ok
    # One file per table, in the directory itself, named for the scope, the
    # table and the span of its rows; the table with no rows has no file.
    (path,) = res.paths
    assert path.parent == tmp_path and list(tmp_path.iterdir()) == [path]
    assert re.fullmatch(
        rf"run1_{re.escape(str(SCOPE).replace('/', '.'))}\.inspva\.\d{{8}}T\d{{4}}Z-\d{{8}}T\d{{4}}Z\.parquet",
        path.name,
    )
    assert [(o.table, o.rows, o.path) for o in res.outputs if not o.path] == [
        ("gnssa_l0.sound_speed", 0, None)
    ]
    with pytest.raises(SfgUsageError, match="file-prefix"):
        sfg.parse_files(DFOP00, SCOPE, tmp_path, file_prefix="a_b")


def test_unknown_file_type_is_a_usage_error(sfg):
    with pytest.raises(SfgUsageError, match="NOPE"):
        sfg.parse(DFOP00, SCOPE, file_types=["NOPE"])


def test_parse_needs_full_scope(sfg):
    with pytest.raises(ValueError, match="full"):
        sfg.parse(DFOP00, "NCB/GCC1", file_types=["DFOP00"])


@pytest.mark.skipif(
    os.name == "nt" or os.geteuid() == 0, reason="needs an unreadable file"
)
def test_partial_run(sfg, tmp_path):
    bad = tmp_path / "bad_DFOP00.raw"
    bad.write_text("{}\n")
    bad.chmod(0)
    try:
        res = sfg.parse_files(
            [bad, DFOP00], SCOPE, tmp_path / "out", file_types=["DFOP00"]
        )
        assert not res.ok and res.exit_code == 3 and res.status == "partial"
        assert [i.path for i in res.failed] == [str(bad)]
        with pytest.raises(SfgPartialError):
            sfg.parse_files(
                [bad, DFOP00],
                SCOPE,
                tmp_path / "out",
                file_types=["DFOP00"],
                strict=True,
            )
        with pytest.raises(SfgPartialError):
            sfg.parse([bad, DFOP00], SCOPE, file_types=["DFOP00"])
    finally:
        bad.chmod(0o644)


# ----------------------------------------------------------------------
# Iceberg
# ----------------------------------------------------------------------


def test_ingest_is_idempotent_and_export_reads_it(local):
    first = local.ingest(DFOP00, SCOPE)
    assert first.ok and {o.kind for o in first.outputs} == {"iceberg"}
    local.ingest(DFOP00, SCOPE)
    parsed = local.parse(DFOP00, SCOPE, file_types=["DFOP00"])
    exported = local.export("NCB", tables=list(parsed))
    assert {k: v.num_rows for k, v in exported.items()} == {
        k: v.num_rows for k, v in parsed.items()
    }


def test_export_window_and_columns(local):
    local.ingest(DFOP00, SCOPE)
    full = local.export(SCOPE, table="inspva")
    times = sorted(full["time"].to_pylist())
    start, end = times[10], times[20]
    window = local.export(
        SCOPE, table="inspva", start=start, end=end, columns=["stream_edid", "time"]
    )
    assert window.column_names == ["stream_edid", "time"]
    assert window.num_rows == sum(start <= t < end for t in times)


def test_export_needs_catalog(sfg):
    with pytest.raises(ValueError, match="catalog"):
        sfg.export(SCOPE, table="inspva")


def test_write_replaces_rows(local):
    # Level 2 shares gnssa_community_standard's definition with Level 0.
    rows = local.parse(
        DFOP00, SCOPE, file_types=["DFOP00"], table="gnssa_community_standard"
    )
    for _ in range(2):
        assert local.write(rows, "gnssa_community_standard", SCOPE).ok
    out = local.export(SCOPE, table="gnssa_community_standard", database="gnssa_l2")
    assert out.num_rows == rows.num_rows


def test_write_a_table_files_feed(local, rinex_file):
    rows = local.rinex_qc_rows(rinex_file, SCOPE)
    assert local.write(rows, "rinex_qc", SCOPE, database="gnssa_l1").ok
    assert (
        local.export(SCOPE, table="rinex_qc", database="gnssa_l1").num_rows
        == rows.num_rows
    )


def test_write_checks_the_schema(local):
    rows = local.parse(DFOP00, SCOPE, file_types=["DFOP00"], table="inspva")
    with pytest.raises(SfgUsageError, match="schema"):
        local.write(rows, "gnssa_community_standard", SCOPE)


def test_rinex_qc_rows(sfg, rinex_file):
    rows = sfg.rinex_qc_rows(rinex_file, SCOPE)
    assert rows.num_rows > 0
    assert all(
        s.startswith(PREFIX + "RINEXQC") for s in rows["stream_edid"].to_pylist()
    )


# ----------------------------------------------------------------------
# RINEX
# ----------------------------------------------------------------------


def test_rinex_export_from_raw(rinex_file):
    assert rinex_file.name.startswith("GCC1")
    assert rinex_file.stat().st_size > 0


def test_rinex_export_two_streams_is_a_usage_error(sfg, tmp_path):
    with pytest.raises(SfgUsageError, match="RANGECMP5B_1"):
        sfg.rinex_export(tmp_path, paths=NOV770, settings={"marker_name": "GCC1"})
    assert list(tmp_path.iterdir()) == []


def test_rinex_export_from_catalog(local, tmp_path):
    local.ingest(NOV770, SCOPE)
    out = tmp_path / "out"
    out.mkdir()
    res = local.rinex_export(
        out, scope=SCOPE, log_source="NOV770.RANGECMP5B_1", file_prefix="ant2"
    )
    assert (
        len(res.paths) == 1
        and res.paths[0].parent == out
        and res.paths[0].name.startswith("ant2_")
    )
    with pytest.raises(ValueError, match="day"):
        local.rinex_export(out, paths=NOV770, day=date(2026, 3, 31))


def test_convert_round_trip(sfg, rinex_file, tmp_path):
    # Each output keeps its input's name with the extension swapped.
    crx = tmp_path / (rinex_file.stem + ".crx.gz")
    rnx = tmp_path / "back" / ("b_" + rinex_file.name)
    res = sfg.convert(rinex_file, to="crinex", gz=True, out_dir=tmp_path)
    assert [(o.kind, o.path, o.bytes) for o in res.outputs] == [
        ("file", str(crx), crx.stat().st_size)
    ]
    assert sfg.convert(
        crx, to="rinex", out_dir=tmp_path / "back", file_prefix="b"
    ).paths == [rnx]

    # CRINEX drops the trailing blanks of observation lines, as RNX2CRX
    # does; the content is unchanged.
    def lines(p):
        return [line.rstrip() for line in p.read_text().splitlines()]

    assert lines(rnx) == lines(rinex_file)


def test_rinex_qc_report(sfg, rinex_file, tmp_path):
    res = sfg.rinex_qc(rinex_file, tmp_path)
    assert res.paths == [tmp_path / (rinex_file.stem + ".qc.json")]
    assert res.inputs[0].status == "ok" and res.command.startswith(
        "sfg rinex qc --output report"
    )
    # The Result holds the full report, the same as the file.
    (report,) = res.qc
    assert report == json.loads(res.paths[0].read_text())
    assert (
        report["header"]["file_name"] == rinex_file.name
        and report["epochs"]["epochs"] > 0
    )
    text = sfg.rinex_qc(rinex_file, tmp_path, qc=QcOptions(report_format="text"))
    assert text.paths == [tmp_path / (rinex_file.stem + ".qc.txt")]


def test_rinex_qc_table_and_catalog(local, rinex_file, tmp_path):
    stream = dict(scope=SCOPE, log_source="NOV770.RANGECMP5B")
    with pytest.raises(SfgUsageError, match="scope"):
        local.rinex_qc(rinex_file, tmp_path, qc=QcOptions(output="table"))
    with pytest.raises(SfgUsageError, match="rinex_qc"):
        local.rinex_qc(
            rinex_file, qc=QcOptions(output="catalog", database="gnssa_l0"), **stream
        )
    res = local.rinex_qc(rinex_file, tmp_path, qc=QcOptions(output="both"), **stream)
    report, table = res.paths
    assert report.name.endswith(".qc.json") and ".rinex_qc." in table.name
    rows = pq.read_table(table)
    assert set(rows["stream_edid"].to_pylist()) == {
        PREFIX + "RINEXQC.NOV770.RANGECMP5B"
    }
    for _ in range(2):  # checking again replaces the rows
        assert local.rinex_qc(
            rinex_file, qc=QcOptions(output="catalog", database="gnssa_l1"), **stream
        ).ok
        assert (
            local.export(SCOPE, table="rinex_qc", database="gnssa_l1").num_rows
            == rows.num_rows
        )


def test_rinex_export_compressed_with_qc(local, tmp_path):
    out = tmp_path / "rinex"
    out.mkdir()
    res = local.rinex_export(
        out,
        paths=NOV770,
        scope=SCOPE,
        log_source="NOV770.RANGECMP5B_1",
        settings={"marker_name": "GCC1"},
        compression="crx.gz",
        qc=QcOptions(output=("both", "catalog"), database="gnssa_l1"),
    )
    rinex, report, table = res.paths
    assert (
        rinex.name.endswith(".crx.gz")
        and report.name.endswith(".qc.json")
        and ".rinex_qc." in table.name
    )
    assert sorted(p.name for p in out.iterdir()) == sorted(p.name for p in res.paths)
    assert len(res.qc) == 1 and res.outputs[-1].kind == "iceberg"
    exported = local.export(SCOPE, table="rinex_qc", database="gnssa_l1")
    assert set(exported["stream_edid"].to_pylist()) == {
        PREFIX + "RINEXQC.NOV770.RANGECMP5B_1"
    }
    assert exported.num_rows == pq.read_table(table).num_rows


def test_result_records_the_run(sfg, tmp_path):
    out = tmp_path / "out dir"
    res = sfg.parse_files(DFOP00, SCOPE, out, file_types=["DFOP00"], tables=["inspva"])
    assert (
        res.schema_ == 3
        and res.status == "ok"
        and res.exit_code == 0
        and res.elapsed_ms >= 0
    )
    # Long form, quoted for a shell, without --result.
    assert res.command == (
        f"sfg parse --scope {SCOPE} --table inspva --file-type DFOP00 "
        f"--format parquet --out-dir '{out}' {DFOP00}"
    )
    assert res.inferred == [] and res.job["sink"]["dir"] == str(out)


def test_run_a_job(sfg, local, tmp_path):
    first = sfg.parse_files(
        DFOP00, SCOPE, tmp_path / "a", file_types=["DFOP00"], tables=["inspva"]
    )
    # The Job of a run, sent elsewhere, is the same run.
    job = first.job | {"sink": first.job["sink"] | {"dir": str(tmp_path / "b")}}
    again = sfg.run(job)
    assert again.ok and again.job == job
    assert [p.name for p in again.paths] == [p.name for p in first.paths]
    assert pq.read_table(again.paths[0]).equals(pq.read_table(first.paths[0]))
    with pytest.raises(SfgUsageError, match="missing"):
        sfg.run({k: v for k, v in job.items() if k != "select"})
    # A catalog the call does not name is the configuration's default: inferred.
    res = Sfg(Catalog(local.catalog.config), binary=sfg.binary).ingest(
        DFOP00, SCOPE, file_types=["DFOP00"]
    )
    assert [(i.flag, i.value) for i in res.inferred] == [("--catalog", "local")]
    assert res.job["sink"]["catalog"]["database"] == "gnssa_l0"


def test_a_failed_run_carries_its_result(sfg, tmp_path):
    with pytest.raises(SfgError) as e:
        sfg.convert(tmp_path / "nope.rnx", to="crinex")
    res = e.value.result
    assert (
        res.status == "failed"
        and res.exit_code == 1
        and res.command.startswith("sfg convert --to-crinex")
    )
    with pytest.raises(SfgUsageError) as e:
        sfg.parse(DFOP00, SCOPE, file_types=["NOPE"])
    assert e.value.result.status == "usage" and e.value.result.exit_code == 2


# ----------------------------------------------------------------------
# Logging
# ----------------------------------------------------------------------


def test_command_and_go_logs_reach_logging(sfg, caplog):
    with caplog.at_level(logging.INFO, logger="earthscope_sfg_tools.sfg"):
        sfg.parse(DFOP00, SCOPE, file_types=["DFOP00"], table="inspva")
    messages = [r.getMessage() for r in caplog.records]
    assert messages[0].startswith("sfg parse --scope")
    assert any(
        m.startswith("sfg: ") and "wrote" in m and "arrow" in m for m in messages
    )
