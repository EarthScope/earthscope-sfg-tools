"""``Sfg``: the Python client of the ``sfg`` binary.

Each method is one ``sfg`` run. The command line is logged at INFO on the
``earthscope_sfg_tools.sfg`` logger before it runs, so it can be read and
re-run in a shell, and ``sfg``'s standard error is forwarded to the same
logger at each line's level while it runs.

Each method is the command of the same name:

========================================  ====================
Method                                    Command
========================================  ====================
``ingest``, ``write``                     ``sfg ingest``
``parse``, ``parse_files``,
``rinex_qc_rows``                         ``sfg parse``
``export``, ``export_files``              ``sfg export``
``rinex_export``                          ``sfg rinex export``
``rinex_qc``                              ``sfg rinex qc``
``convert``                               ``sfg convert``
``run``                                   ``sfg run -f -``
========================================  ====================

Every run is one Job, the document ``sfg plan`` prints and ``sfg run`` takes;
``Result.job`` holds the Job of the run, and :meth:`Sfg.run` runs one.

A log source is ``FILE_TYPE.NAME`` everywhere, e.g. ``NOV770.RANGECMP5B_1``.
Table files are written directly in the directory given, one per table, named
``[<file_prefix>_]<NET>.<STA>.<CAMP>.<table>.<first>-<last>.<format>``.

Methods that return tables (``parse``, ``export``, ``rinex_qc_rows``) read one
table as an Arrow stream on ``sfg``'s standard output (``--stdout``), and
several from Arrow files in a temporary directory.
They raise :class:`SfgPartialError` if any input failed. Methods that write files return the :class:`Result`;
``strict=True`` makes a partial run raise too.
"""

from __future__ import annotations

import json
import shutil
import tempfile
from collections.abc import Iterable, Mapping, Sequence
from datetime import date, datetime, timezone
from pathlib import Path
from typing import Literal

import pyarrow as pa
import pyarrow.ipc as ipc

from . import _process
from ._binary import find_binary
from .errors import SfgError
from .models import Catalog, Output, QcOptions, Result, RinexMetadata, Scope

PathLike = str | Path
Paths = PathLike | Sequence[PathLike]
TimeLike = datetime | date | str


class Sfg:
    """A client of the ``sfg`` binary.

    Args:
        catalog: the Iceberg catalog that ``ingest``, ``write``, ``export``
            and ``rinex_export`` from the catalog use.
        binary: the ``sfg`` binary; default :func:`find_binary`.

    Raises:
        BinaryNotFoundError: if no binary is given or found.
    """

    def __init__(
        self, catalog: Catalog | None = None, *, binary: PathLike | None = None
    ):
        self.catalog = catalog
        self.binary = Path(binary) if binary is not None else find_binary()

    # ------------------------------------------------------------------
    # Raw files
    # ------------------------------------------------------------------

    def parse(
        self,
        paths: Paths,
        scope: Scope | str,
        *,
        file_types: Sequence[str] | None = None,
        table: str | None = None,
        tables: Sequence[str] | None = None,
        log_source: str | None = None,
        workers: int | None = None,
    ) -> pa.Table | dict[str, pa.Table]:
        """Parse raw files into tables, stamped with the full ``scope``.

        Each file's type is told by its name; ``file_types`` limits the types
        read, and exactly one reads every file as that type, whatever its
        name. ``table`` returns that one table, streamed from ``sfg`` as
        Arrow, with its full schema even without rows. Otherwise a dict by
        table name of ``tables`` (default every table the types feed), read
        from files; a table with no rows is left out of it.

        ``log_source`` is ``FILE_TYPE.NAME``, e.g. ``NOV770.RANGECMP5B_1``.
        """
        names = _one_or_many(table, tables)
        if table is not None:
            scope = _scope(scope, full=True)
            args = ["parse", "--scope", str(scope), "--table", table, "--stdout"]
            args += _list("--file-type", file_types)
            args += _opt("--log-source", log_source) + _opt("--workers", workers)
            args += [str(p) for p in _paths(paths)]
            return self._stream(args)
        with tempfile.TemporaryDirectory(prefix="sfg-parse-") as out:
            res = self.parse_files(
                paths,
                scope,
                out,
                file_types=file_types,
                tables=names,
                format="arrow",
                log_source=log_source,
                workers=workers,
                strict=True,
            )
            return _read_tables(res.outputs)

    def parse_files(
        self,
        paths: Paths,
        scope: Scope | str,
        out_dir: PathLike,
        *,
        file_types: Sequence[str] | None = None,
        tables: Sequence[str] | None = None,
        format: Literal["parquet", "csv", "arrow"] = "parquet",
        file_prefix: str | None = None,
        log_source: str | None = None,
        workers: int | None = None,
        strict: bool = False,
    ) -> Result:
        """Parse raw files into one file per table in ``out_dir``. A table
        with no rows writes no file and is listed with ``rows`` 0 and no path."""
        scope = _scope(scope, full=True)
        args = [
            "parse",
            "--scope",
            str(scope),
            "--out-dir",
            str(out_dir),
            "--format",
            format,
        ]
        args += _list("--file-type", file_types) + _list("--table", tables)
        args += _opt("--file-prefix", file_prefix)
        args += _opt("--log-source", log_source) + _opt("--workers", workers)
        args += [str(p) for p in _paths(paths)]
        return self._run(args, strict=strict)

    def rinex_qc_rows(self, paths: Paths, scope: Scope | str) -> pa.Table:
        """Quality-check RINEX 3 observation files into ``rinex_qc`` rows, as
        ``ingest(paths, scope, database="gnssa_l1", table="rinex_qc")`` writes
        them to the catalog."""
        return self.parse(paths, scope, file_types=["RINEXQC"], table="rinex_qc")

    # ------------------------------------------------------------------
    # Iceberg
    # ------------------------------------------------------------------

    def ingest(
        self,
        paths: Paths,
        scope: Scope | str,
        *,
        database: str = "gnssa_l0",
        table: str | None = None,
        file_types: Sequence[str] | None = None,
        log_source: str | None = None,
        workers: int | None = None,
        strict: bool = False,
    ) -> Result:
        """Write files into the catalog, replacing each file's streams over its span.

        ``database`` is a database of the catalog, by the name it has there.
        Level 0 (the default): raw files, typed by their names; ``file_types``
        and ``log_source`` limit what is read. Above it (``gnssa_l1`` or
        ``gnssa_l2``), give one ``table``: PRIDE kin files, RINEX files
        (``rinex_qc``), or Parquet/CSV files of the table's rows;
        ``log_source`` then records the Level 0 stream the product came from.
        """
        scope = _scope(scope, full=True)
        args = [
            "ingest",
            *self._catalog("ingest"),
            "--database",
            database,
            "--scope",
            str(scope),
        ]
        args += _opt("--table", table) + _list("--file-type", file_types)
        args += _opt("--log-source", log_source)
        args += _opt("--workers", workers)
        args += [str(p) for p in _paths(paths)]
        return self._run(args, strict=strict)

    def write(
        self,
        data: pa.Table,
        table: str,
        scope: Scope | str,
        *,
        database: str = "gnssa_l2",
        log_source: str | None = None,
        strict: bool = False,
    ) -> Result:
        """Write rows computed in Python into a Level 1 or 2 table.

        ``data`` has exactly the table's columns, each of its type, in any
        order (anything else is an :class:`SfgUsageError`, and nothing is
        written), and every ``stream_edid`` is of ``scope``. It goes to
        ``sfg`` as an Arrow stream (``ingest --stdin``), which
        replaces the rows over the data's span, so writing again replaces.
        No parser runs, so this also writes tables that files feed, such as
        ``rinex_qc`` in ``gnssa_l1``. ``log_source`` records the Level 0
        stream the rows came from.
        """
        scope = _scope(scope, full=True)
        args = [
            "ingest",
            *self._catalog("write"),
            "--database",
            database,
            "--scope",
            str(scope),
            "--table",
            table,
            "--stdin",
        ]
        args += _opt("--log-source", log_source)
        sink = pa.BufferOutputStream()
        with ipc.new_stream(sink, data.schema) as w:
            w.write_table(data)
        res, _ = _process.run(
            self.binary, args, strict=strict, stdin=sink.getvalue().to_pybytes()
        )
        return res

    def export(
        self,
        scope: Scope | str,
        *,
        table: str | None = None,
        tables: Sequence[str] | None = None,
        database: str = "gnssa_l0",
        log_source: str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        columns: Sequence[str] | None = None,
    ) -> pa.Table | dict[str, pa.Table]:
        """Read tables of the catalog's ``database``: rows of ``scope``
        (``NET[/STA[/CAMP]]``), optionally one stream (``log_source``
        ``FILE_TYPE.NAME``) or every stream of a file type or product (the
        ``FILE_TYPE`` alone), and the window ``[start, end)``.

        As :meth:`parse`, ``table`` returns one table (streamed, with its
        schema even without rows) and ``tables`` a dict that leaves out tables
        with no rows.
        """
        names = _one_or_many(table, tables)
        if not names:
            raise ValueError("export needs table or tables")
        if table is not None:
            args = [
                "export",
                *self._catalog("export"),
                "--database",
                database,
                "--scope",
                str(_scope(scope)),
                "--table",
                table,
                "--stdout",
            ]
            args += _opt("--log-source", log_source)
            args += _opt("--start", _time(start)) + _opt("--end", _time(end))
            if columns:
                args += ["--columns", ",".join(columns)]
            return self._stream(args)
        with tempfile.TemporaryDirectory(prefix="sfg-export-") as out:
            res = self.export_files(
                scope,
                out,
                tables=names,
                database=database,
                format="arrow",
                log_source=log_source,
                start=start,
                end=end,
                columns=columns,
                strict=True,
            )
            return _read_tables(res.outputs)

    def export_files(
        self,
        scope: Scope | str,
        out_dir: PathLike,
        *,
        tables: Sequence[str],
        database: str = "gnssa_l0",
        format: Literal["parquet", "csv", "arrow"] = "parquet",
        file_prefix: str | None = None,
        log_source: str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        columns: Sequence[str] | None = None,
        strict: bool = False,
    ) -> Result:
        """Export tables of the catalog's ``database`` to one file per table
        in ``out_dir``. A table with no rows writes no file."""
        scope = _scope(scope)
        args = [
            "export",
            *self._catalog("export"),
            "--database",
            database,
            "--scope",
            str(scope),
            "--table",
            ",".join(tables),
            "--out-dir",
            str(out_dir),
            "--format",
            format,
        ]
        args += _opt("--file-prefix", file_prefix) + _opt("--log-source", log_source)
        args += _opt("--start", _time(start)) + _opt("--end", _time(end))
        if columns:
            args += ["--columns", ",".join(columns)]
        return self._run(args, strict=strict)

    # ------------------------------------------------------------------
    # RINEX
    # ------------------------------------------------------------------

    def rinex_export(
        self,
        out_dir: PathLike,
        *,
        settings: RinexMetadata | dict | PathLike | None = None,
        paths: Paths | None = None,
        scope: Scope | str | None = None,
        database: str = "gnssa_l0",
        log_source: str | None = None,
        day: date | str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        modulo_ms: int = 0,
        compression: Literal["none", "crx", "crx.gz", "gz"] = "none",
        qc: QcOptions | None = None,
        file_prefix: str | None = None,
    ) -> Result:
        """Write one stream's daily RINEX observation files into ``out_dir``,
        named ``[<file_prefix>_]<RINEX 3 name>``.

        From raw files when ``paths`` is given (``settings`` required; all of
        one file type, NOV000, NOV770 or QCPIN, told by their names or by
        ``log_source``), otherwise from the ``gnss_observations`` of the
        catalog's ``database`` for the full ``scope`` (``day``, or ``start``
        and ``end``, limit it, in GPS time; ``settings`` defaults the marker
        to the station).
        Files or a scope holding more than one stream (NOV770 has two
        antennas) need ``log_source``, ``FILE_TYPE.NAME`` (e.g.
        ``NOV770.RANGECMP5B_1``), or the call raises :class:`SfgUsageError`
        naming the streams.

        ``compression`` Hatanaka-compresses the files (``crx``), gzips them
        (``gz``) or both (``crx.gz``). ``qc`` quality-checks each file
        written, before it is compressed, and writes its reports and table
        file in ``out_dir`` too; ``Result.qc`` holds the full reports. Its
        ``table`` and ``catalog`` outputs need ``scope``.

        Files land in ``out_dir`` only once ``sfg`` has written all of them;
        ``Result.outputs`` lists them.
        """
        out_dir = Path(out_dir)
        if not out_dir.is_dir():
            raise FileNotFoundError(f"out_dir does not exist: {out_dir}")
        with tempfile.TemporaryDirectory(prefix="sfg-rinex-") as tmp:
            tmp = Path(tmp)
            work = tmp / "out"
            work.mkdir()
            args = [
                "rinex",
                "export",
                "--out-dir",
                str(work),
                *_opt("--file-prefix", file_prefix),
            ]
            if settings is not None:
                meta = RinexMetadata.load(settings)
                args += ["--settings", str(meta.write(tmp / "settings.json"))]
            if paths is not None:
                if scope is not None:
                    args += ["--scope", str(_scope(scope))]
                if day is not None or start is not None or end is not None:
                    raise ValueError(
                        "day, start and end apply to the catalog source, not paths"
                    )
            else:
                if scope is None:
                    raise ValueError("rinex_export from the catalog needs scope")
                args += [
                    *self._catalog("rinex_export"),
                    "--database",
                    database,
                    "--scope",
                    str(_scope(scope, full=True)),
                    *_opt("--day", _time(day)),
                    *_opt("--start", _time(start)),
                    *_opt("--end", _time(end)),
                ]
            args += _opt("--log-source", log_source)
            if modulo_ms:
                args += ["--modulo-ms", str(modulo_ms)]
            if compression not in ("none", "crx", "crx.gz", "gz"):
                raise ValueError(
                    f"compression={compression!r}: want 'none', 'crx', 'crx.gz' or 'gz'"
                )
            if compression.startswith("crx"):
                args.append("--hatanaka")
            if compression.endswith("gz"):
                args.append("--gzip")
            if qc is not None:
                args += ["--qc=" + ",".join(qc.outputs), *qc.flags()]
                if "catalog" in qc.outputs:
                    if (
                        paths is not None
                    ):  # raw files: the catalog is only where the rows go
                        cat = self._catalog("rinex_export")
                        args += [*cat[:2], *_opt("--qc-catalog", self.catalog.name)]
                    args += _opt("--qc-database", qc.database)
            if paths is not None:
                args += [str(p) for p in _paths(paths)]
            res = self._run(args)
            for o in res.outputs:
                if o.kind == "file" and o.path:
                    o.path = shutil.move(o.path, out_dir / Path(o.path).name)
        return res

    def rinex_qc(
        self,
        paths: Paths,
        out_dir: PathLike | None = None,
        *,
        qc: QcOptions = QcOptions(),
        scope: Scope | str | None = None,
        log_source: str | None = None,
        file_prefix: str | None = None,
    ) -> Result:
        """Quality-check RINEX observation files, each once.

        ``qc.output`` says what is written: full reports (beside each file,
        or in ``out_dir``), the ``rinex_qc`` rows as one table file in
        ``out_dir``, and those rows into the catalog's ``qc.database``, where
        checking a file again replaces its rows. The rows need ``scope`` and
        ``log_source``, the stream the RINEX was written from
        (``FILE_TYPE.NAME``). ``Result.qc`` holds every full report,
        whatever is written; a file that fails makes the run partial.
        """
        args = ["rinex", "qc", "--output", ",".join(qc.outputs), *qc.flags()]
        if "catalog" in qc.outputs:
            args += [*self._catalog("rinex_qc"), *_opt("--database", qc.database)]
        if scope is not None:
            args += ["--scope", str(_scope(scope, full=True))]
        args += _opt("--log-source", log_source) + _opt("--out-dir", out_dir)
        args += _opt("--file-prefix", file_prefix)
        return self._run([*args, *[str(p) for p in _paths(paths)]])

    def convert(
        self,
        paths: Paths,
        *,
        to: Literal["crinex", "rinex"],
        gz: bool = False,
        out_dir: PathLike | None = None,
        file_prefix: str | None = None,
    ) -> Result:
        """Hatanaka-compress RINEX (``to="crinex"``, gzipped with ``gz``) or
        decompress CRINEX (``to="rinex"``). A ``.gz`` input is read as gzip.

        Each output keeps its input's name with the extension swapped
        (``.rnx`` to ``.crx`` or ``.crx.gz``, or back) and ``file_prefix`` in
        front, beside its input or in ``out_dir``; ``Result.outputs`` lists
        them."""
        if to not in ("crinex", "rinex"):
            raise ValueError(f"to={to!r}: want 'crinex' or 'rinex'")
        if gz and to == "rinex":
            raise ValueError("gz applies to to='crinex'")
        args = ["convert", f"--to-{to}"]
        if gz:
            args.append("--gzip")
        args += _opt("--out-dir", out_dir) + _opt("--file-prefix", file_prefix)
        args += [str(p) for p in _paths(paths)]
        return self._run(args)

    # ------------------------------------------------------------------

    def run(self, job: Mapping, *, strict: bool = False) -> Result:
        """Run a Job document (``sfg run -f -``).

        ``job`` is a Job as ``Result.job`` holds it and ``sfg plan`` prints
        it: it carries its catalogs whole, so this client's catalog is not
        used, and it states every key (``sfg schema job``). Nothing is
        inferred; a missing key raises :class:`SfgUsageError`. A Job that
        writes to standard output (an ``arrow`` sink) or reads standard input
        (an ``arrow`` source) is for the methods that return or take tables.
        """
        res, _ = _process.run(
            self.binary,
            ["run", "-f", "-"],
            strict=strict,
            stdin=json.dumps(dict(job)).encode(),
        )
        return res

    def _catalog(self, method: str) -> list[str]:
        if self.catalog is None:
            raise ValueError(f"{method} needs a catalog: Sfg(catalog=Catalog(...))")
        return self.catalog.flags()

    def _stream(self, args: list[str]) -> pa.Table:
        """Run a command that writes one Arrow stream to stdout; return it."""
        res, out = _process.run(self.binary, args, strict=True)
        try:
            return ipc.open_stream(out).read_all()
        except pa.ArrowInvalid as e:
            raise SfgError(f"{res.command}: unreadable Arrow stream: {e}", res) from e

    def _run(self, args: list[str], *, strict: bool = False) -> Result:
        res, _ = _process.run(self.binary, args, strict=strict)
        return res


# ----------------------------------------------------------------------
# Helpers
# ----------------------------------------------------------------------


def _scope(scope: Scope | str, *, full: bool = False) -> Scope:
    s = Scope.parse(scope) if isinstance(scope, str) else scope
    if full and not s.full:
        raise ValueError(f"scope {s}: want the full NET/STA/CAMP")
    return s


def _paths(paths: Paths) -> list[Path]:
    if isinstance(paths, (str, Path)):
        paths = [paths]
    out = [Path(p) for p in paths]
    if not out:
        raise ValueError("no paths given")
    return out


def _opt(flag: str, value) -> list[str]:
    return [] if value is None else [flag, str(value)]


def _list(flag: str, values: Sequence[str] | None) -> list[str]:
    return [flag, ",".join(values)] if values else []


def _time(t: TimeLike | None) -> str | None:
    if t is None or isinstance(t, str):
        return t
    if isinstance(t, datetime):
        if t.tzinfo is None:
            t = t.replace(tzinfo=timezone.utc)
        return t.isoformat().replace("+00:00", "Z")
    return t.isoformat()


def _one_or_many(table: str | None, tables: Sequence[str] | None) -> list[str] | None:
    if table is not None and tables is not None:
        raise ValueError("give table or tables, not both")
    return [table] if table is not None else (list(tables) if tables else None)


def _read_tables(outputs: Iterable[Output]) -> dict[str, pa.Table]:
    parts: dict[str, list[pa.Table]] = {}
    for o in outputs:
        if o.path and o.table:
            with ipc.open_file(o.path) as f:
                parts.setdefault(o.table.rsplit(".", 1)[-1], []).append(f.read_all())
    return {name: pa.concat_tables(ts) for name, ts in parts.items()}
