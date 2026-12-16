# client

`earthscope_sfg_tools.sfg.client`

``Sfg``: the task-oriented Python client of the ``sfg`` binary.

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

## class `Sfg`

A client of the ``sfg`` binary.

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

**Methods**

### `Sfg.build_catalog(self, databases: 'Sequence[str] | None' = None) -> 'None'`

Create the SFG databases and tables in the catalog.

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

### `Sfg.check_rinex(self, paths: 'Paths', out_dir: 'PathLike | None' = None, *, qc: 'QcOptions' = QcOptions(output='report', report_format='json', table_format='parquet', database=None), scope: 'Scope | str | None' = None, log_source: 'str | None' = None, file_prefix: 'str | None' = None) -> 'Result'`

Quality-check RINEX observation files, each once.

``qc.output`` says what is written: full reports (beside each file,
or in ``out_dir``), the ``rinex_qc`` rows as one table file in
``out_dir``, and those rows into the catalog's ``qc.database``, where
checking a file again replaces its rows. The rows need ``scope`` and
``log_source``, the stream the RINEX was written from
(``FILE_TYPE.NAME``). ``Result.qc`` holds every full report, whatever
is written; a file that fails makes the run partial.

### `Sfg.convert_rinex(self, paths: 'Paths', *, to: "Literal['crinex', 'rinex']", gz: 'bool' = False, out_dir: 'PathLike | None' = None, file_prefix: 'str | None' = None) -> 'Result'`

Hatanaka-compress RINEX (``to="crinex"``, gzipped with ``gz``) or
decompress CRINEX (``to="rinex"``). A ``.gz`` input is read as gzip.

Each output keeps its input's name with the extension swapped
(``.rnx`` to ``.crx`` or ``.crx.gz``, or back) and ``file_prefix`` in
front, beside its input or in ``out_dir``; ``Result.outputs`` lists
them.

### `Sfg.export_files(self, scope: 'Scope | str', out_dir: 'PathLike', tables: 'Sequence[str]', *, database: 'str' = 'gnssa_l0', format: 'TableFormat' = 'parquet', file_prefix: 'str | None' = None, log_source: 'str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, columns: 'Sequence[str] | None' = None, raise_on_partial: 'bool' = False) -> 'Result'`

Export tables of the catalog's ``database`` to one file per table
in ``out_dir``, with ``sfg export``.

As :meth:`read_table`. A table with no rows writes no file.

### `Sfg.export_rinex(self, out_dir: 'PathLike', *, settings: 'RinexMetadata | Mapping[str, Any] | PathLike | None' = None, paths: 'Paths | None' = None, scope: 'Scope | str | None' = None, database: 'str' = 'gnssa_l0', log_source: 'str | None' = None, day: 'date | str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, modulo_ms: 'int' = 0, compression: "Literal['none', 'crx', 'crx.gz', 'gz']" = 'none', qc: 'QcOptions | None' = None, file_prefix: 'str | None' = None) -> 'Result'`

Write one stream's daily RINEX observation files into ``out_dir``,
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

### `Sfg.ingest(self, paths: 'Paths', scope: 'Scope | str', *, database: 'str' = 'gnssa_l0', table: 'str | None' = None, file_types: 'Sequence[str] | None' = None, log_source: 'str | None' = None, workers: 'int | None' = None, raise_on_partial: 'bool' = False) -> 'Result'`

Write files into the catalog, replacing each file's streams over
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

### `Sfg.parse_files(self, paths: 'Paths', scope: 'Scope | str', out_dir: 'PathLike', *, tables: 'Sequence[str] | None' = None, file_types: 'Sequence[str] | None' = None, format: 'TableFormat' = 'parquet', file_prefix: 'str | None' = None, log_source: 'str | None' = None, workers: 'int | None' = None, raise_on_partial: 'bool' = False) -> 'Result'`

Parse raw files into one file per table in ``out_dir``.

As :meth:`parse_tables`. A table with no rows writes no file and is
listed in ``Result.outputs`` with ``rows`` 0 and no path.

### `Sfg.parse_table(self, paths: 'Paths', scope: 'Scope | str', table: 'str', *, file_types: 'Sequence[str] | None' = None, log_source: 'str | None' = None, workers: 'int | None' = None) -> 'pa.Table'`

Parse raw files into one table, stamped with the full ``scope``.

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

### `Sfg.parse_tables(self, paths: 'Paths', scope: 'Scope | str', tables: 'Sequence[str] | None' = None, *, file_types: 'Sequence[str] | None' = None, log_source: 'str | None' = None, workers: 'int | None' = None) -> 'dict[str, pa.Table]'`

Parse raw files into several tables in one run.

As :meth:`parse_table`; ``tables`` defaults to every table the file
types feed.

Returns:
    The tables with rows, by name; a table with none is left out.

### `Sfg.read_table(self, scope: 'Scope | str', table: 'str', *, database: 'str' = 'gnssa_l0', log_source: 'str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, columns: 'Sequence[str] | None' = None, reader: 'Reader' = 'auto') -> 'pa.Table'`

Read rows of one table of the catalog's ``database``.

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

### `Sfg.read_tables(self, scope: 'Scope | str', tables: 'Sequence[str]', *, database: 'str' = 'gnssa_l0', log_source: 'str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, columns: 'Sequence[str] | None' = None, reader: 'Reader' = 'auto') -> 'dict[str, pa.Table]'`

Read several tables of the catalog's ``database`` in one run.

As :meth:`read_table`.

Returns:
    The tables with rows, by name; a table with none is left out, so
    a read that matches no rows is ``{}``.

### `Sfg.rinex_qc_rows(self, paths: 'Paths', scope: 'Scope | str') -> 'pa.Table'`

Quality-check RINEX 3 observation files into ``rinex_qc`` rows.

The rows are stamped with a ``RINEXQC`` stream of ``scope``, as
``ingest(paths, scope, database="gnssa_l1", table="rinex_qc")``
writes them. (:meth:`check_rinex` instead records the stream the
RINEX was written from.)

### `Sfg.run(self, job: 'Mapping[str, Any] | os.PathLike[str]', *, raise_on_partial: 'bool' = False) -> 'Result'`

Run a Job document (``sfg run``).

Args:
    job: a Job, as ``Result.job`` holds it, or a JSON or YAML file of
        one, as ``sfg plan`` prints it. A Job carries its catalogs
        whole, so this client's catalog is not used, and states every
        key (see :meth:`schema`): nothing is inferred, and a missing
        key raises :class:`SfgUsageError`. A Job that reads standard
        input (an ``arrow`` source) must be a file.
    raise_on_partial: as :meth:`ingest`.

### `Sfg.write_table(self, data: 'pa.Table', scope: 'Scope | str', table: 'str', *, database: 'str' = 'gnssa_l2', log_source: 'str | None' = None, raise_on_partial: 'bool' = False) -> 'Result'`

Write rows computed in Python into a table of the catalog.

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

