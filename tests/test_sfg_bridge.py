"""The SDK's bridge to ``sfg``: arguments, exit codes, Results, Arrow output
and logging, against a scripted stand-in for the binary.

The stand-in is a Python script. ``FAKE_SFG`` names what it does; it records
its arguments and environment in ``FAKE_SFG_LOG``.
"""

import json
import logging
import os
import sys
import textwrap

import pytest

from earthscope_sfg_tools.sfg import (
    Catalog,
    Sfg,
    SfgError,
    SfgPartialError,
    SfgUsageError,
)
from earthscope_sfg_tools.sfg import _native

pytestmark = pytest.mark.skipif(
    os.name == "nt", reason="the stand-in binary is a script"
)

SCOPE = "NCB/GCC1/2025_A_1126"

FAKE = textwrap.dedent(
    """\
    #!{python}
    import json, os, sys
    import pyarrow as pa, pyarrow.ipc as ipc

    args = sys.argv[1:]
    mode = os.environ["FAKE_SFG"]
    with open(os.environ["FAKE_SFG_LOG"], "a") as log:
        log.write(json.dumps({{"args": args, "env": sorted(
            k for k in ("SFG_CONFIG", "SFG_STRICT") if k in os.environ)}}) + "\\n")
    result = args[args.index("--result") + 1] if "--result" in args else None

    def write_result(status, code, **extra):
        doc = {{"schema": 3, "command": "sfg " + args[0], "status": status,
               "exit_code": code, **extra}}
        with open(result, "w") as f:
            json.dump(doc, f)

    def arrow_stream():
        t = pa.table({{"stream_edid": ["a"], "x": [1]}})
        sink = pa.BufferOutputStream()
        with ipc.new_stream(sink, t.schema) as w:
            w.write_table(t)
        return sink.getvalue().to_pybytes()

    if mode == "ok":
        write_result("ok", 0)
    elif mode == "stream":
        sys.stdout.buffer.write(arrow_stream())
        write_result("ok", 0)
    elif mode == "truncated":
        sys.stdout.buffer.write(arrow_stream()[:-40])
        write_result("ok", 0)
    elif mode == "usage":
        print("Error: --scope is required", file=sys.stderr)
        sys.exit(2)
    elif mode == "fatal":
        write_result("failed", 1, errors=[{{"stage": "read", "message": "disk on fire"}}])
        sys.exit(1)
    elif mode == "crash":
        print("panic: runtime error", file=sys.stderr)
        sys.exit(1)
    elif mode == "partial":
        write_result("partial", 3, inputs=[
            {{"path": "good.raw", "status": "ok"}},
            {{"path": "bad.raw", "status": "failed", "error": "unreadable"}}])
        sys.stdout.buffer.write(arrow_stream())
        sys.exit(3)
    elif mode == "no-rows":
        write_result("failed", 1, errors=[
            {{"stage": "read", "message": "selection matched no rows"}}])
        sys.exit(1)
    elif mode == "bad-result":
        with open(result, "w") as f:
            f.write("{{not json")
    elif mode == "logs":
        for line in ["2026/12/14 20:10:49 WARN low disk k=v",
                     'time="x" level=error msg="from a library"',
                     "2026/12/14 20:10:49 DEBUG detail",
                     "Error: boom", "plain line"]:
            print(line, file=sys.stderr)
        write_result("ok", 0)
    elif mode == "schema":
        print(json.dumps({{"title": "sfg " + args[1]}}))
    elif mode == "plan-local":
        # sfg plan resolving a read from a warehouse that has no catalog.db
        print(f"source:\\n  kind: iceberg\\n  catalog:\\n    type: local\\n"
              f"    warehouse: {{os.environ['FAKE_SFG_WAREHOUSE']}}\\n"
              f"    properties: null\\n    database: gnssa_l0\\n    schema: gnssa_l0\\n"
              f"select:\\n  scope: NCB\\n  tables: [inspva]\\n  log_sources: null\\n"
              f"  window: null\\n  columns: null\\n")
    elif mode == "plan-glue":
        print("source:\\n  kind: iceberg\\n  catalog:\\n    type: glue\\n"
              "select:\\n  scope: NCB\\n  tables: [inspva]\\n  window: null\\n")
        if args[0] == "export":
            sys.stdout.buffer.write(arrow_stream())
    else:
        sys.exit(f"unknown mode {{mode}}")
    """
)


@pytest.fixture
def fake(tmp_path, monkeypatch):
    """A client of the stand-in, and the calls it received."""
    binary = tmp_path / "sfg"
    binary.write_text(FAKE.format(python=sys.executable))
    binary.chmod(0o755)
    log = tmp_path / "calls.jsonl"
    monkeypatch.setenv("FAKE_SFG_LOG", str(log))
    config = tmp_path / "sfg.yaml"

    def calls():
        if not log.exists():
            return []
        return [json.loads(line) for line in log.read_text().splitlines()]

    client = Sfg(Catalog(config, "local"), binary=binary)
    client.calls = calls
    client.config = config
    return client


def mode(monkeypatch, name):
    monkeypatch.setenv("FAKE_SFG", name)


# ----------------------------------------------------------------------
# Arguments
# ----------------------------------------------------------------------


def test_arguments_of_a_work_command(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "ok")
    monkeypatch.setenv("SFG_CONFIG", "/elsewhere.yaml")
    monkeypatch.setenv("SFG_STRICT", "1")
    fake.ingest(
        [tmp_path / "a.raw", "b/"],
        SCOPE,
        file_types=["DFOP00", "NOV770"],
        log_source="DFOP00.INSPVAA",
        workers=2,
    )
    (call,) = fake.calls()
    args = call["args"]
    assert args[:-2] == [
        "ingest",
        "--config",
        str(fake.config),
        "--catalog",
        "local",
        "--database",
        "gnssa_l0",
        "--scope",
        SCOPE,
        "--file-type",
        "DFOP00,NOV770",
        "--log-source",
        "DFOP00.INSPVAA",
        "--workers",
        "2",
        str(tmp_path / "a.raw"),
        "b/",
    ]
    assert args[-2] == "--result"
    # The SDK's calls mean the same whatever the shell sets.
    assert call["env"] == []


def test_arguments_of_a_go_read(fake, monkeypatch):
    from datetime import date, datetime

    mode(monkeypatch, "stream")
    fake.read_table(
        "NCB/GCC1",
        "gnss_observations",
        database="dev_gnssa_l0",
        start=datetime(2025, 8, 22, 1, 2, 3),
        end=date(2025, 8, 23),
        columns=["time_gpst", "stream_edid"],
        reader="go",
    )
    (call,) = fake.calls()
    assert call["args"][:-2] == [
        "export",
        "--config",
        str(fake.config),
        "--catalog",
        "local",
        "--database",
        "dev_gnssa_l0",
        "--scope",
        "NCB/GCC1",
        "--table",
        "gnss_observations",
        "--start",
        "2025-08-22T01:02:03Z",
        "--end",
        "2025-08-23",
        "--columns",
        "time_gpst,stream_edid",
        "--stdout",
    ]


def test_arguments_of_a_rinex_export(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "ok")
    fake.export_rinex(
        tmp_path,
        scope=SCOPE,
        log_source="NOV770.RANGECMP5B_1",
        day="2026-03-31",
        modulo_ms=15000,
        compression="crx.gz",
        file_prefix="ant2",
    )
    (call,) = fake.calls()
    args = call["args"]
    assert args[:3] == ["rinex", "export", "--out-dir"]
    assert args[4:-2] == [
        "--file-prefix",
        "ant2",
        "--config",
        str(fake.config),
        "--catalog",
        "local",
        "--database",
        "gnssa_l0",
        "--scope",
        SCOPE,
        "--day",
        "2026-03-31",
        "--log-source",
        "NOV770.RANGECMP5B_1",
        "--modulo-ms",
        "15000",
        "--hatanaka",
        "--gzip",
    ]


def test_run_takes_a_job_or_a_file(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "ok")
    fake.run({"apiVersion": "sfg/v1"})
    job = tmp_path / "job.yaml"
    fake.run(job)
    first, second = fake.calls()
    assert first["args"][:3] == ["run", "-f", "-"]
    assert second["args"][:3] == ["run", "-f", str(job)]


def test_arguments_checked_before_running(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "ok")
    with pytest.raises(ValueError, match="full"):
        fake.parse_table("a.raw", "NCB/GCC1", "inspva")
    with pytest.raises(ValueError, match="no paths"):
        fake.parse_tables([], SCOPE)
    with pytest.raises(ValueError, match="reader"):
        fake.read_table(SCOPE, "inspva", reader="duckdb")
    with pytest.raises(ValueError, match="compression"):
        fake.export_rinex(tmp_path, scope=SCOPE, compression="zip")
    with pytest.raises(ValueError, match="catalog"):
        Sfg(binary=fake.binary).read_table(SCOPE, "inspva")
    assert fake.calls() == []


# ----------------------------------------------------------------------
# Exit codes and Results
# ----------------------------------------------------------------------


def test_usage_error_without_a_result(fake, monkeypatch):
    mode(monkeypatch, "usage")
    with pytest.raises(SfgUsageError, match="--scope is required") as e:
        fake.ingest("a.raw", SCOPE)
    res = e.value.result
    assert res.status == "usage" and res.exit_code == 2
    assert res.command.startswith("sfg ingest --config")
    assert "--result" not in res.command
    assert "Error: --scope is required" in e.value.stderr


def test_fatal_error_carries_its_result(fake, monkeypatch):
    mode(monkeypatch, "fatal")
    with pytest.raises(SfgError, match="exited 1: disk on fire") as e:
        fake.ingest("a.raw", SCOPE)
    assert not isinstance(e.value, (SfgUsageError, SfgPartialError))
    assert e.value.result.status == "failed"


def test_crash_without_a_result(fake, monkeypatch):
    mode(monkeypatch, "crash")
    with pytest.raises(SfgError, match="panic: runtime error") as e:
        fake.ingest("a.raw", SCOPE)
    assert e.value.result.status == "failed" and e.value.result.exit_code == 1


def test_partial_run_returns_or_raises(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "partial")
    res = fake.ingest("a.raw", SCOPE)
    assert res.status == "partial" and not res.ok
    assert [i.path for i in res.failed] == ["bad.raw"]
    with pytest.raises(SfgPartialError, match="bad.raw: unreadable"):
        fake.ingest("a.raw", SCOPE, raise_on_partial=True)
    with pytest.raises(SfgPartialError):
        fake.parse_files("a.raw", SCOPE, tmp_path, raise_on_partial=True)


def test_table_reads_never_return_part_of_a_table(fake, monkeypatch):
    # The stand-in writes a whole stream, but exits 3.
    mode(monkeypatch, "partial")
    with pytest.raises(SfgPartialError):
        fake.parse_table("a.raw", SCOPE, "inspva")
    with pytest.raises(SfgPartialError):
        fake.parse_tables("a.raw", SCOPE)
    with pytest.raises(SfgPartialError):
        fake.read_table(SCOPE, "inspva", reader="go")
    with pytest.raises(SfgPartialError):
        fake.read_tables(SCOPE, ["inspva"], reader="go")


def test_a_truncated_arrow_stream_raises(fake, monkeypatch):
    mode(monkeypatch, "stream")
    assert fake.parse_table("a.raw", SCOPE, "inspva").num_rows == 1
    mode(monkeypatch, "truncated")
    with pytest.raises(SfgError, match="unreadable Arrow stream"):
        fake.parse_table("a.raw", SCOPE, "inspva")


def test_an_unreadable_result_raises(fake, monkeypatch):
    mode(monkeypatch, "bad-result")
    with pytest.raises(SfgError, match="unreadable result"):
        fake.ingest("a.raw", SCOPE)


def test_read_tables_matching_no_rows_is_empty(fake, monkeypatch):
    mode(monkeypatch, "no-rows")
    assert fake.read_tables(SCOPE, ["inspva", "gnss_dop"], reader="go") == {}
    # Any other failure is raised.
    mode(monkeypatch, "fatal")
    with pytest.raises(SfgError, match="disk on fire"):
        fake.read_tables(SCOPE, ["inspva"], reader="go")


# ----------------------------------------------------------------------
# Commands without a Result
# ----------------------------------------------------------------------


def test_schema_reads_standard_output(fake, monkeypatch):
    mode(monkeypatch, "schema")
    assert fake.schema("job") == {"title": "sfg job"}
    (call,) = fake.calls()
    assert call["args"] == ["schema", "job"]  # no --result
    with pytest.raises(ValueError):
        fake.schema("jobs")


def test_commands_without_a_result_raise_by_exit_code(fake, monkeypatch):
    mode(monkeypatch, "usage")
    with pytest.raises(SfgUsageError, match="--scope is required") as e:
        fake.build_catalog(["gnssa_l0"])
    assert e.value.result is None
    assert fake.calls()[-1]["args"] == [
        "iceberg",
        "build",
        "--config",
        str(fake.config),
        "--catalog",
        "local",
        "--database",
        "gnssa_l0",
    ]
    mode(monkeypatch, "crash")
    with pytest.raises(SfgError, match="exited 1: panic") as e:
        fake.build_catalog()
    assert not isinstance(e.value, SfgUsageError) and e.value.result is None


# ----------------------------------------------------------------------
# Choosing the reader
# ----------------------------------------------------------------------


def test_without_pyiceberg_auto_reads_with_sfg(fake, monkeypatch):
    monkeypatch.setattr(_native, "available", lambda: False)
    mode(monkeypatch, "stream")
    assert fake.read_table(SCOPE, "inspva").num_rows == 1
    assert [c["args"][0] for c in fake.calls()] == ["export"]
    with pytest.raises(ValueError, match=r"earthscope-sfg-tools\[iceberg\]"):
        fake.read_table(SCOPE, "inspva", reader="native")


@pytest.mark.skipif(not _native.available(), reason="needs the iceberg extra")
def test_auto_reads_an_unsupported_catalog_with_sfg(fake, monkeypatch):
    mode(monkeypatch, "plan-glue")
    assert fake.read_table(SCOPE, "inspva").num_rows == 1
    assert [c["args"][0] for c in fake.calls()] == ["plan", "export"]
    with pytest.raises(ValueError, match="glue"):
        fake.read_table(SCOPE, "inspva", reader="native")


@pytest.mark.skipif(not _native.available(), reason="needs the iceberg extra")
def test_a_failed_native_read_is_not_retried(fake, monkeypatch, tmp_path):
    mode(monkeypatch, "plan-local")
    monkeypatch.setenv("FAKE_SFG_WAREHOUSE", str(tmp_path / "empty"))
    with pytest.raises(SfgError, match="no catalog.db"):
        fake.read_table("NCB", "inspva")
    # Planned, then read natively: sfg export never ran.
    assert [c["args"][0] for c in fake.calls()] == ["plan"]
    assert not (tmp_path / "empty" / "catalog.db").exists()


@pytest.mark.skipif(not _native.available(), reason="needs the iceberg extra")
def test_native_stream_filter():
    def text(scope, sources):
        return str(_native.stream_filter(scope, sources))

    assert "NCB.GCC1." in text("NCB/GCC1", None)
    one = text(SCOPE, ["NOV770.RANGECMP5B"])
    assert "EqualTo" in one and "StartsWith" not in one
    every = text(SCOPE, ["NOV770"])
    assert "NCB.GCC1.2025_A_1126.NOV770." in every and "EqualTo" in every


# ----------------------------------------------------------------------
# Logging
# ----------------------------------------------------------------------


def test_standard_error_reaches_logging_at_its_level(fake, monkeypatch, caplog):
    mode(monkeypatch, "logs")
    with caplog.at_level(logging.DEBUG, logger="earthscope_sfg_tools.sfg"):
        fake.ingest("a.raw", SCOPE)
    records = [(r.levelno, r.getMessage()) for r in caplog.records]
    assert records[0][0] == logging.INFO and records[0][1].startswith("sfg ingest")
    levels = {m.removeprefix("sfg: ")[:24]: lvl for lvl, m in records[1:]}
    assert levels == {
        "2026/12/14 20:10:49 WARN": logging.WARNING,
        'time="x" level=error msg': logging.ERROR,
        "2026/12/14 20:10:49 DEBU": logging.DEBUG,
        "Error: boom": logging.ERROR,
        "plain line": logging.INFO,
    }
