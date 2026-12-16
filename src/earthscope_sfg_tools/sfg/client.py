"""``Sfg``: the task-oriented Python client of the ``sfg`` binary.

Each method does one task, and is one ``sfg`` run unless noted:

=====================================  ==========================================
Task                                   Methods (``sfg`` command)
=====================================  ==========================================
Parse raw files                        :meth:`~Sfg.parse_table`,
                                       :meth:`~Sfg.parse_tables`,
                                       :meth:`~Sfg.parse_files` (``sfg parse``)
Read a catalog                         :meth:`~Sfg.read_table`,
                                       :meth:`~Sfg.read_tables` (pyiceberg, or
                                       ``sfg export``),
                                       :meth:`~Sfg.export_files` (``sfg export``)
Write a catalog                        :meth:`~Sfg.ingest`,
                                       :meth:`~Sfg.write_table` (``sfg ingest``),
                                       :meth:`~Sfg.build_catalog`
                                       (``sfg iceberg build``)
RINEX                                  :meth:`~Sfg.export_rinex`
                                       (``sfg rinex export``),
                                       :meth:`~Sfg.check_rinex` (``sfg rinex qc``),
                                       :meth:`~Sfg.rinex_qc_rows` (``sfg parse``),
                                       :meth:`~Sfg.convert_rinex` (``sfg convert``)
Jobs                                   :meth:`~Sfg.run` (``sfg run``),
                                       :meth:`~Sfg.schema` (``sfg schema``)
=====================================  ==========================================

Every ``sfg`` command line is logged at INFO on the
``earthscope_sfg_tools.sfg`` logger before it runs, so it can be read and
re-run in a shell, and ``sfg``'s standard error is forwarded to the same
logger at each line's level while it runs.

**Tables.** ``*_table`` methods return one :class:`pyarrow.Table`, with the
table's full schema even when it has no rows. ``*_tables`` methods return a
dict by table name from a single run, which leaves out tables with no rows.
A read that returns tables raises :class:`SfgPartialError` if any input
failed: it never returns part of a table.

**Files and catalog writes** return the run's :class:`Result`. If some inputs
failed, the Result's ``status`` is ``partial`` and ``Result.failed`` lists
them; ``raise_on_partial=True`` raises :class:`SfgPartialError` instead.
(This is not ``sfg --strict``, which refuses values ``sfg`` would infer.)

A log source is ``FILE_TYPE.NAME`` everywhere, e.g. ``NOV770.RANGECMP5B_1``.
Table files are written directly in the directory given, one per table, named
``[<file_prefix>_]<NET>.<STA>.<CAMP>.<table>.<first>-<last>.<format>``.

Every run is one Job, the document ``sfg plan`` prints and ``sfg run`` takes;
``Result.job`` holds the Job of a run, and :meth:`Sfg.run` runs one.
"""

from __future__ import annotations

import json
import logging
import os
import shutil
import tempfile
from collections.abc import Iterable, Mapping, Sequence
from datetime import date, datetime, timezone
from pathlib import Path
from typing import Any, Literal

import pyarrow as pa
import pyarrow.ipc as ipc

from . import _native, _process
from ._binary import find_binary
from .errors import SfgError
from .models import Catalog, Output, QcOptions, Result, RinexMetadata, Scope

PathLike = str | os.PathLike[str]
#: One path, or several. A path may be a file, a glob or a directory.
Paths = PathLike | Sequence[PathLike]
#: A time: a datetime (naive is UTC), a date (its midnight, UTC), or RFC 3339 text.
TimeLike = datetime | date | str
TableFormat = Literal["parquet", "csv", "arrow"]
#: How :meth:`Sfg.read_table` reads: ``auto`` (pyiceberg where it is
#: supported, else ``sfg export``), ``native`` (pyiceberg, or raise) or
#: ``go`` (``sfg export``).
Reader = Literal["auto", "native", "go"]

logger = logging.getLogger("earthscope_sfg_tools.sfg")


class Sfg:
    """A client of the ``sfg`` binary.

    Args:
        catalog: the Iceberg catalog that the catalog methods read and write.
        binary: the ``sfg`` binary; default :func:`find_binary`.

    Raises:
        BinaryNotFoundError: if no binary is given or found.

    Example::

        client = Sfg(catalog=Catalog.local("./warehouse"))
        observations = client.parse_table(
            "data/", scope="NET/STA/CAMP", table="gnss_observations"
        )
        result = client.ingest("data/", scope="NET/STA/CAMP")
        inspva = client.read_table("NET/STA/CAMP", "inspva")
    """

    def __init__(
        self, catalog: Catalog | None = None, *, binary: PathLike | None = None
    ) -> None:
        self.catalog = catalog
        self.binary = Path(binary) if binary is not None else find_binary()

    # ------------------------------------------------------------------
    # Parse raw files
    # ------------------------------------------------------------------

    def parse_table(
        self,
        paths: Paths,
        scope: Scope | str,
        table: str,
        *,
        file_types: Sequence[str] | None = None,
        log_source: str | None = None,
        workers: int | None = None,
    ) -> pa.Table:
        """Parse raw files into one table, stamped with the full ``scope``.

        Args:
            paths: raw files, globs or directories. Each file's type is told
                by its name.
            scope: ``NET/STA/CAMP``.
            table: the table to return, e.g. ``gnss_observations``.
            file_types: the file types read (default: all); exactly one reads
                every file as that type, whatever its name.
            log_source: only this stream, ``FILE_TYPE.NAME``.
            workers: files parsed at once (default: ``sfg``'s).

        Returns:
            The table, with its full schema even without rows.

        Raises:
            SfgUsageError: an argument ``sfg`` refuses.
            SfgPartialError: some input failed.
            SfgError: ``sfg`` failed, or its Arrow stream was incomplete.
        """
        args = self._parse_args(scope, file_types, log_source, workers)
        args += ["--table", table, "--stdout", *_paths(paths)]
        return self._stream(args)

    def parse_tables(
        self,
        paths: Paths,
        scope: Scope | str,
        tables: Sequence[str] | None = None,
        *,
        file_types: Sequence[str] | None = None,
        log_source: str | None = None,
        workers: int | None = None,
    ) -> dict[str, pa.Table]:
        """Parse raw files into several tables in one run.

        As :meth:`parse_table`; ``tables`` defaults to every table the file
        types feed.

        Returns:
            The tables with rows, by name; a table with none is left out.
        """
        with tempfile.TemporaryDirectory(prefix="sfg-parse-") as out:
            res = self.parse_files(
                paths,
                scope,
                out,
                tables=tables,
                file_types=file_types,
                format="arrow",
                log_source=log_source,
                workers=workers,
                raise_on_partial=True,
            )
            return _read_arrow_files(res.outputs)

    def parse_files(
        self,
        paths: Paths,
        scope: Scope | str,
        out_dir: PathLike,
        *,
        tables: Sequence[str] | None = None,
        file_types: Sequence[str] | None = None,
        format: TableFormat = "parquet",
        file_prefix: str | None = None,
        log_source: str | None = None,
        workers: int | None = None,
        raise_on_partial: bool = False,
    ) -> Result:
        """Parse raw files into one file per table in ``out_dir``.

        As :meth:`parse_tables`. A table with no rows writes no file and is
        listed in ``Result.outputs`` with ``rows`` 0 and no path.
        """
        args = self._parse_args(scope, file_types, log_source, workers)
        args += _list("--table", tables)
        args += ["--out-dir", str(out_dir), "--format", format]
        args += _opt("--file-prefix", file_prefix) + _paths(paths)
        return self._run(args, raise_on_partial=raise_on_partial)

    def _parse_args(
        self,
        scope: Scope | str,
        file_types: Sequence[str] | None,
        log_source: str | None,
        workers: int | None,
    ) -> list[str]:
        args = ["parse", "--scope", str(_scope(scope, full=True))]
        args += _list("--file-type", file_types) + _opt("--log-source", log_source)
        return args + _opt("--workers", workers)

    # ------------------------------------------------------------------
    # Read a catalog
    # ------------------------------------------------------------------

    def read_table(
        self,
        scope: Scope | str,
        table: str,
        *,
        database: str = "gnssa_l0",
        log_source: str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        columns: Sequence[str] | None = None,
        reader: Reader = "auto",
    ) -> pa.Table:
        """Read rows of one table of the catalog's ``database``.

        Args:
            scope: ``NET``, ``NET/STA`` or ``NET/STA/CAMP``.
            table: the table, e.g. ``inspva``.
            database: a database of the catalog, by the name it has there
                (``gnssa_l0``, or e.g. ``dev_gnssa_l0``).
            log_source: one stream, ``FILE_TYPE.NAME``, or every stream of a
                file type or product, the ``FILE_TYPE`` alone. Needs the full
                scope.
            start, end: the window ``[start, end)`` of the table's time
                column (``time_gpst``, GPS time, in ``gnss_observations``).
            columns: the columns, in this order (default: all, in table order).
            reader: ``auto`` reads with pyiceberg when the ``iceberg`` extra is
                installed and the read is one it serves (a local catalog, no
                time window), and with ``sfg export`` otherwise; ``native``
                raises :class:`ValueError` instead of using ``sfg export``;
                ``go`` always uses ``sfg export``. Both give the same rows
                and schema; row order is not defined.

        Returns:
            The table, with its schema even without rows.

        Raises:
            SfgUsageError: an argument ``sfg`` refuses (checked by ``sfg``
                for both readers).
            SfgError: the table is not in the catalog, or the read failed.
        """
        args = self._export_args(scope, [table], database, log_source, start, end)
        args += _columns(columns) + ["--stdout"]
        job = self._native_job(args, reader, windowed=start or end)
        if job is not None:
            return _native.read(job)[table]
        return self._stream(args)

    def read_tables(
        self,
        scope: Scope | str,
        tables: Sequence[str],
        *,
        database: str = "gnssa_l0",
        log_source: str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        columns: Sequence[str] | None = None,
        reader: Reader = "auto",
    ) -> dict[str, pa.Table]:
        """Read several tables of the catalog's ``database`` in one run.

        As :meth:`read_table`.

        Returns:
            The tables with rows, by name; a table with none is left out, so
            a read that matches no rows is ``{}``.
        """
        if not tables:
            raise ValueError("read_tables needs at least one table")
        with tempfile.TemporaryDirectory(prefix="sfg-export-") as out:
            args = self._export_args(scope, tables, database, log_source, start, end)
            args += _columns(columns)
            args += ["--out-dir", out, "--format", "arrow"]
            job = self._native_job(args, reader, windowed=start or end)
            if job is not None:
                return {k: v for k, v in _native.read(job).items() if v.num_rows > 0}
            try:
                res = self._run(args, raise_on_partial=True)
            except SfgError as e:
                if _matched_no_rows(e.result):
                    return {}
                raise
            return _read_arrow_files(res.outputs)

    def export_files(
        self,
        scope: Scope | str,
        out_dir: PathLike,
        tables: Sequence[str],
        *,
        database: str = "gnssa_l0",
        format: TableFormat = "parquet",
        file_prefix: str | None = None,
        log_source: str | None = None,
        start: TimeLike | None = None,
        end: TimeLike | None = None,
        columns: Sequence[str] | None = None,
        raise_on_partial: bool = False,
    ) -> Result:
        """Export tables of the catalog's ``database`` to one file per table
        in ``out_dir``, with ``sfg export``.

        As :meth:`read_table`. A table with no rows writes no file.
        """
        args = self._export_args(scope, tables, database, log_source, start, end)
        args += _columns(columns)
        args += ["--out-dir", str(out_dir), "--format", format]
        args += _opt("--file-prefix", file_prefix)
        return self._run(args, raise_on_partial=raise_on_partial)

    def _export_args(
        self,
        scope: Scope | str,
        tables: Sequence[str],
        database: str,
        log_source: str | None,
        start: TimeLike | None,
        end: TimeLike | None,
    ) -> list[str]:
        args = ["export", *self._catalog("reading a catalog")]
        args += ["--database", database, "--scope", str(_scope(scope))]
        args += ["--table", ",".join(tables)] + _opt("--log-source", log_source)
        return args + _opt("--start", _time(start)) + _opt("--end", _time(end))

    def _native_job(
        self, args: list[str], reader: Reader, *, windowed: Any
    ) -> dict[str, Any] | None:
        """The planned Job of the ``sfg export`` args if pyiceberg is to read
        it, else ``None`` for ``sfg export``.

        The choice is made before any table is opened: once a native read
        starts, its errors are raised, never retried through ``sfg``.
        """
        if reader not in ("auto", "native", "go"):
            raise ValueError(f"reader={reader!r}: want 'auto', 'native' or 'go'")
        if reader == "go":
            return None
        if not _native.available():
            if reader == "native":
                raise ValueError(
                    "reader='native' needs pyiceberg and PyYAML: "
                    "install earthscope-sfg-tools[iceberg]"
                )
            return None
        if windowed and reader == "auto":
            return None  # sfg applies windows; no need to plan
        # sfg checks the arguments and resolves the catalog: a refused read
        # raises SfgUsageError here, as sfg export would.
        job = _native.load_job(
            _process.call(self.binary, ["plan", *args], log_level=logging.DEBUG)
        )
        if reason := _native.unsupported(job):
            if reader == "native":
                raise ValueError(f"reader='native' cannot serve this read: {reason}")
            logger.debug("reading with sfg export: %s", reason)
            return None
        return job

    # ------------------------------------------------------------------
    # Write a catalog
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
        raise_on_partial: bool = False,
    ) -> Result:
        """Write files into the catalog, replacing each file's streams over
        its span, so ingesting again replaces.

        Args:
            paths: files, globs or directories.
            scope: ``NET/STA/CAMP``.
            database: a database of the catalog, by the name it has there.
                Level 0 (the default) takes raw files, typed by their names.
                Above it (``gnssa_l1``, ``gnssa_l2``), give one ``table``:
                PRIDE kin files, RINEX files (``rinex_qc``), or Parquet/CSV
                files of the table's rows.
            table: the one table of a Level 1 or 2 ingest.
            file_types: the raw file types read (default: all).
            log_source: at Level 0, only this stream; above it, the Level 0
                stream the product came from, which is recorded.
            workers: files parsed at once (default: ``sfg``'s).
            raise_on_partial: raise :class:`SfgPartialError` if some input
                failed, instead of returning a partial Result.
        """
        args = ["ingest", *self._catalog("ingest"), "--database", database]
        args += ["--scope", str(_scope(scope, full=True))]
        args += _opt("--table", table) + _list("--file-type", file_types)
        args += _opt("--log-source", log_source) + _opt("--workers", workers)
        return self._run(args + _paths(paths), raise_on_partial=raise_on_partial)

    def write_table(
        self,
        data: pa.Table,
        scope: Scope | str,
        table: str,
        *,
        database: str = "gnssa_l2",
        log_source: str | None = None,
        raise_on_partial: bool = False,
    ) -> Result:
        """Write rows computed in Python into a table of the catalog.

        ``data`` has exactly the table's columns, each of its type, in any
        order (anything else is an :class:`SfgUsageError`, and nothing is
        written), and every ``stream_edid`` is of ``scope``. ``sfg``
        replaces the table's rows over the data's span, so writing again
        replaces. No parser runs, so this also writes tables that files feed,
        such as ``rinex_qc`` in ``gnssa_l1``.

        Args:
            data: the rows.
            scope: ``NET/STA/CAMP``.
            table: the table written.
            database: a database of the catalog, by the name it has there.
            log_source: the Level 0 stream the rows came from, which is
                recorded.
            raise_on_partial: as :meth:`ingest`.
        """
        args = ["ingest", *self._catalog("write_table"), "--database", database]
        args += ["--scope", str(_scope(scope, full=True)), "--table", table]
        args += ["--stdin", *_opt("--log-source", log_source)]
        sink = pa.BufferOutputStream()
        with ipc.new_stream(sink, data.schema) as w:
            w.write_table(data)
        res, _ = _process.run(
            self.binary,
            args,
            raise_on_partial=raise_on_partial,
            stdin=sink.getvalue().to_pybytes(),
        )
        return res

    def build_catalog(self, databases: Sequence[str] | None = None) -> None:
        """Create the SFG databases and tables in the catalog.

        Missing databases and tables are created, and existing tables gain
        the columns their definitions added; nothing is dropped, so building
        again changes nothing. ``sfg`` then records what the catalog holds
        in its configuration file. (:meth:`ingest` and :meth:`write_table`
        also create the tables they write.)

        Args:
            databases: SFG schemas (``gnssa_l0``) or configured database names
                to build (default: every database the catalog configures, or
                all of them).

        Raises:
            SfgUsageError: an unknown database or catalog.
            SfgError: the catalog could not be built.
        """
        args = ["iceberg", "build", *self._catalog("build_catalog")]
        _process.call(self.binary, args + _list("--database", databases))

    # ------------------------------------------------------------------
    # RINEX
    # ------------------------------------------------------------------

    def export_rinex(
        self,
        out_dir: PathLike,
        *,
        settings: RinexMetadata | Mapping[str, Any] | PathLike | None = None,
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
        catalog's ``database`` for the full ``scope``.

        Args:
            out_dir: an existing directory. Files land in it only once
                ``sfg`` has written all of them.
            settings: the RINEX header: a :class:`RinexMetadata`, a mapping of
                its fields, or a JSON file of them. From the catalog it
                defaults the marker to the station.
            paths: raw files to read instead of the catalog.
            scope: ``NET/STA/CAMP``; needed from the catalog, and for QC
                ``table`` and ``catalog`` outputs.
            database: the catalog database read.
            log_source: the stream, ``FILE_TYPE.NAME`` (e.g.
                ``NOV770.RANGECMP5B_1``). Needed when the files or scope hold
                more than one stream (NOV770 has two antennas); without it,
                :class:`SfgUsageError` names the streams.
            day, start, end: from the catalog, limit the epochs (GPS time) to
                one day, or to ``[start, end)``.
            modulo_ms: keep only epochs on this interval, e.g. 1000 for 1 Hz
                or 15000 for 15 s (0 keeps all). Loss-of-lock flags on dropped
                epochs carry to the next kept one.
            compression: Hatanaka-compress (``crx``), gzip (``gz``) or both
                (``crx.gz``).
            qc: quality-check each file written, before it is compressed;
                reports and the table file go in ``out_dir`` too, and
                ``Result.qc`` holds the full reports.
            file_prefix: prefixed to every file name.

        Returns:
            The Result; ``Result.paths`` lists the files in ``out_dir``.
        """
        out_dir = Path(out_dir)
        if not out_dir.is_dir():
            raise FileNotFoundError(f"out_dir does not exist: {out_dir}")
        if compression not in ("none", "crx", "crx.gz", "gz"):
            raise ValueError(
                f"compression={compression!r}: want 'none', 'crx', 'crx.gz' or 'gz'"
            )
        if paths is not None and (day or start or end):
            raise ValueError(
                "day, start and end apply to the catalog source, not paths"
            )
        if paths is None and scope is None:
            raise ValueError("export_rinex from the catalog needs scope")
        with tempfile.TemporaryDirectory(prefix="sfg-rinex-") as tmp:
            work = Path(tmp) / "out"
            work.mkdir()
            args = ["rinex", "export", "--out-dir", str(work)]
            args += _opt("--file-prefix", file_prefix)
            if settings is not None:
                args += ["--settings", str(_settings_file(settings, Path(tmp)))]
            if paths is None:
                args += self._rinex_catalog_args(scope, database, day, start, end)
            elif scope is not None:
                args += ["--scope", str(_scope(scope))]
            args += _opt("--log-source", log_source)
            args += _rinex_output_args(modulo_ms, compression)
            if qc is not None:
                args += self._rinex_qc_args(qc, from_paths=paths is not None)
            if paths is not None:
                args += _paths(paths)
            res = self._run(args)
            for o in res.outputs:
                if o.kind == "file" and o.path:
                    o.path = str(shutil.move(o.path, out_dir / Path(o.path).name))
        return res

    def _rinex_catalog_args(
        self,
        scope: Scope | str,
        database: str,
        day: date | str | None,
        start: TimeLike | None,
        end: TimeLike | None,
    ) -> list[str]:
        """The flags that read :meth:`export_rinex`'s stream from the catalog."""
        return [
            *self._catalog("export_rinex from the catalog"),
            "--database",
            database,
            "--scope",
            str(_scope(scope, full=True)),
            *_opt("--day", _time(day)),
            *_opt("--start", _time(start)),
            *_opt("--end", _time(end)),
        ]

    def _rinex_qc_args(self, qc: QcOptions, from_paths: bool) -> list[str]:
        """The flags that quality-check the files :meth:`export_rinex` writes."""
        args = ["--qc=" + ",".join(qc.outputs), *qc.flags()]
        if "catalog" in qc.outputs:
            if from_paths:
                # From raw files, the catalog is only where QC rows go.
                flags = self._catalog("export_rinex with QC to the catalog")
                args += ["--qc-catalog" if f == "--catalog" else f for f in flags]
            args += _opt("--qc-database", qc.database)
        return args

    def check_rinex(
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
        (``FILE_TYPE.NAME``). ``Result.qc`` holds every full report, whatever
        is written; a file that fails makes the run partial.
        """
        args = ["rinex", "qc", "--output", ",".join(qc.outputs), *qc.flags()]
        if "catalog" in qc.outputs:
            args += [*self._catalog("check_rinex to the catalog")]
            args += _opt("--database", qc.database)
        if scope is not None:
            args += ["--scope", str(_scope(scope, full=True))]
        args += _opt("--log-source", log_source) + _opt("--out-dir", out_dir)
        args += _opt("--file-prefix", file_prefix)
        return self._run(args + _paths(paths))

    def rinex_qc_rows(self, paths: Paths, scope: Scope | str) -> pa.Table:
        """Quality-check RINEX 3 observation files into ``rinex_qc`` rows.

        The rows are stamped with a ``RINEXQC`` stream of ``scope``, as
        ``ingest(paths, scope, database="gnssa_l1", table="rinex_qc")``
        writes them. (:meth:`check_rinex` instead records the stream the
        RINEX was written from.)
        """
        return self.parse_table(paths, scope, "rinex_qc", file_types=["RINEXQC"])

    def convert_rinex(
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
        them.
        """
        if to not in ("crinex", "rinex"):
            raise ValueError(f"to={to!r}: want 'crinex' or 'rinex'")
        if gz and to == "rinex":
            raise ValueError("gz applies to to='crinex'")
        args = ["convert", f"--to-{to}", *(["--gzip"] if gz else [])]
        args += _opt("--out-dir", out_dir) + _opt("--file-prefix", file_prefix)
        return self._run(args + _paths(paths))

    # ------------------------------------------------------------------
    # Jobs
    # ------------------------------------------------------------------

    def run(
        self,
        job: Mapping[str, Any] | os.PathLike[str],
        *,
        raise_on_partial: bool = False,
    ) -> Result:
        """Run a Job document (``sfg run``).

        Args:
            job: a Job, as ``Result.job`` holds it, or a JSON or YAML file of
                one, as ``sfg plan`` prints it. A Job carries its catalogs
                whole, so this client's catalog is not used, and states every
                key (see :meth:`schema`): nothing is inferred, and a missing
                key raises :class:`SfgUsageError`. A Job that reads standard
                input (an ``arrow`` source) must be a file.
            raise_on_partial: as :meth:`ingest`.
        """
        if isinstance(job, Mapping):
            args, stdin = ["run", "-f", "-"], json.dumps(dict(job)).encode()
        else:
            args, stdin = ["run", "-f", os.fspath(job)], None
        res, _ = _process.run(
            self.binary, args, raise_on_partial=raise_on_partial, stdin=stdin
        )
        return res

    def schema(self, kind: Literal["job", "result"]) -> dict[str, Any]:
        """The JSON Schema of the Job document :meth:`run` takes, or of the
        Result every run returns."""
        if kind not in ("job", "result"):
            raise ValueError(f"kind={kind!r}: want 'job' or 'result'")
        return json.loads(_process.call(self.binary, ["schema", kind]))

    # ------------------------------------------------------------------

    def _catalog(self, task: str) -> list[str]:
        if self.catalog is None:
            raise ValueError(f"{task} needs a catalog: Sfg(catalog=Catalog(...))")
        return self.catalog.flags()

    def _stream(self, args: list[str]) -> pa.Table:
        """Run a command that writes one Arrow stream to stdout; return it."""
        res, out = _process.run(self.binary, args, raise_on_partial=True)
        try:
            return ipc.open_stream(out).read_all()
        except pa.ArrowInvalid as e:
            raise SfgError(f"{res.command}: unreadable Arrow stream: {e}", res) from e

    def _run(self, args: list[str], *, raise_on_partial: bool = False) -> Result:
        res, _ = _process.run(self.binary, args, raise_on_partial=raise_on_partial)
        return res


# ----------------------------------------------------------------------
# Helpers
# ----------------------------------------------------------------------


def _scope(scope: Scope | str, *, full: bool = False) -> Scope:
    s = Scope.parse(scope) if isinstance(scope, str) else scope
    if full and not s.full:
        raise ValueError(f"scope {s}: want the full NET/STA/CAMP")
    return s


def _paths(paths: Paths) -> list[str]:
    if isinstance(paths, (str, os.PathLike)):
        paths = [paths]
    out = [os.fspath(p) for p in paths]
    if not out:
        raise ValueError("no paths given")
    return out


def _settings_file(
    settings: RinexMetadata | Mapping[str, Any] | PathLike, tmp: Path
) -> Path:
    """Write the RINEX header settings into ``tmp`` as ``sfg``'s ``--settings`` file."""
    if isinstance(settings, Mapping):
        settings = dict(settings)
    elif isinstance(settings, os.PathLike):
        settings = Path(settings)
    return RinexMetadata.load(settings).write(tmp / "settings.json")


def _rinex_output_args(modulo_ms: int, compression: str) -> list[str]:
    """The flags for the epoch interval and compression of the RINEX written."""
    args = ["--modulo-ms", str(modulo_ms)] if modulo_ms else []
    if compression.startswith("crx"):
        args.append("--hatanaka")
    if compression.endswith("gz"):
        args.append("--gzip")
    return args


def _opt(flag: str, value: object) -> list[str]:
    return [] if value is None else [flag, str(value)]


def _list(flag: str, values: Sequence[str] | None) -> list[str]:
    return [flag, ",".join(values)] if values else []


def _columns(columns: Sequence[str] | None) -> list[str]:
    return ["--columns", ",".join(columns)] if columns else []


def _time(t: TimeLike | None) -> str | None:
    if t is None or isinstance(t, str):
        return t
    if isinstance(t, datetime):
        if t.tzinfo is None:
            t = t.replace(tzinfo=timezone.utc)
        return t.isoformat().replace("+00:00", "Z")
    return t.isoformat()


def _matched_no_rows(res: Result | None) -> bool:
    """Whether a file export failed only because no table had rows, which
    ``sfg export --out-dir`` reports as a failure and :meth:`Sfg.read_tables`
    returns as no tables."""
    return (
        res is not None
        and res.status == "failed"
        and not res.outputs
        and [(e.stage, e.message) for e in res.errors]
        == [("read", "selection matched no rows")]
    )


def _read_arrow_files(outputs: Iterable[Output]) -> dict[str, pa.Table]:
    """The Arrow table files of a run, by table name; one with no rows has
    no file, so is left out."""
    parts: dict[str, list[pa.Table]] = {}
    for o in outputs:
        if o.path and o.table:
            with ipc.open_file(o.path) as f:
                parts.setdefault(o.table.rsplit(".", 1)[-1], []).append(f.read_all())
    return {name: pa.concat_tables(ts) for name, ts in parts.items()}
