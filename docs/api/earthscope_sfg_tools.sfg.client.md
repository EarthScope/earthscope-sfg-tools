# client

`earthscope_sfg_tools.sfg.client`

``Sfg``: the Python client of the ``sfg`` binary.

Each method is one ``sfg`` run. The command line is logged at INFO on the
``earthscope_sfg_tools.sfg`` logger before it runs, so it can be read and
re-run in a shell, and ``sfg``'s standard error is forwarded to the same
logger at each line's level while it runs.

The methods call today's commands:

========================  =====================================================
Method                    Command
========================  =====================================================
``ingest``, ``write``     ``sfg iceberg ingest``
``parse``, ``parse_files``, ``rinex_qc_rows``
                          ``sfg convert --source raw --sink files``
``export``, ``export_files``
                          ``sfg iceberg export``
``rinex_export``          ``sfg rinex``
``rinex_qc``              ``sfg rnxqc``
``convert``               ``sfg crinex compress|decompress``
========================  =====================================================

Methods that return tables (``parse``, ``export``, ``rinex_qc_rows``) read
Arrow files from a temporary directory and raise :class:`SfgPartialError` if
any input failed. Methods that write files return the :class:`Result`;
``strict=True`` makes a partial run raise too.

## class `Sfg`

A client of the ``sfg`` binary.

Args:
    catalog: the Iceberg catalog that ``ingest``, ``write``, ``export``
        and ``rinex_export`` from the catalog use.
    binary: the ``sfg`` binary; default :func:`find_binary`.

Raises:
    BinaryNotFoundError: if no binary is given or found.

**Methods**

### `Sfg.convert(self, path: 'PathLike', out_path: 'PathLike', *, to: "Literal['crinex', 'rinex']", gz: 'bool' = False) -> 'Result'`

Hatanaka-compress RINEX (``to="crinex"``, gzipped with ``gz``) or
decompress CRINEX (``to="rinex"``). A ``.gz`` input is read as gzip.

### `Sfg.export(self, scope: 'Scope | str', *, table: 'str | None' = None, tables: 'Sequence[str] | None' = None, file_type: 'str | None' = None, log_source: 'str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, columns: 'Sequence[str] | None' = None) -> 'pa.Table | dict[str, pa.Table]'`

Read catalog tables: rows of ``scope`` (``NET[/STA[/CAMP]]``), optionally
one file type or product (``file_type``), one stream (``log_source``,
the name only, with ``file_type``), and the window ``[start, end)``.

As :meth:`parse`, ``table`` returns one table and ``tables`` a dict
that leaves out tables with no rows.

### `Sfg.export_files(self, scope: 'Scope | str', out_dir: 'PathLike', *, tables: 'Sequence[str]', format: "Literal['parquet', 'csv', 'arrow']" = 'parquet', file_type: 'str | None' = None, log_source: 'str | None' = None, start: 'TimeLike | None' = None, end: 'TimeLike | None' = None, columns: 'Sequence[str] | None' = None, strict: 'bool' = False) -> 'Result'`

Export catalog tables to ``out_dir/<database>/<table>/part-00000.<format>``.

### `Sfg.ingest(self, paths: 'Paths', scope: 'Scope | str', *, database: 'str | None' = None, table: 'str | None' = None, file_types: 'Sequence[str] | None' = None, log_source: 'str | None' = None, source_stream: 'str | None' = None, workers: 'int | None' = None, strict: 'bool' = False) -> 'Result'`

Write files into the catalog, replacing each file's streams over its span.

Level 0 (the default ``database``): raw files, typed by their names.
Above it, give ``database`` (``gnssa_l1`` or ``gnssa_l2``) and one
``table``: PRIDE kin files, RINEX files (``rinex_qc``), or Parquet/CSV
files of the table's rows. ``source_stream`` records the Level 0
stream a product came from.

### `Sfg.parse(self, paths: 'Paths', scope: 'Scope | str', *, file_types: 'Sequence[str]', table: 'str | None' = None, tables: 'Sequence[str] | None' = None, log_source: 'str | None' = None, workers: 'int | None' = None) -> 'pa.Table | dict[str, pa.Table]'`

Parse raw files into tables, stamped with the full ``scope``.

``table`` returns that one table; otherwise a dict by table name of
``tables`` (default every table ``file_types`` feed). A table with no
rows is left out of the dict, and ``table`` then gives a table with
no columns: ``sfg`` writes no file for it.

``log_source`` is ``FILE_TYPE.NAME``, e.g. ``NOV770.RANGECMP5B_1``.

### `Sfg.parse_files(self, paths: 'Paths', scope: 'Scope | str', out_dir: 'PathLike', *, file_types: 'Sequence[str]', tables: 'Sequence[str] | None' = None, format: "Literal['parquet', 'csv', 'arrow']" = 'parquet', log_source: 'str | None' = None, workers: 'int | None' = None, strict: 'bool' = False) -> 'Result'`

Parse raw files into ``out_dir/<database>/<table>/<raw file stem>.<format>``.

### `Sfg.rinex_export(self, out_dir: 'PathLike', *, file_type: 'str', settings: 'RinexMetadata | dict | PathLike | None' = None, paths: 'Paths | None' = None, scope: 'Scope | str | None' = None, log_source: 'str | None' = None, day: 'date | str | None' = None, modulo_ms: 'int' = 0) -> 'Result'`

Write one stream's daily RINEX observation files into ``out_dir``.

From raw files when ``paths`` is given (``settings`` required),
otherwise from the catalog's ``gnss_observations`` for the full
``scope`` (``day`` limits it to one GPS day; ``settings`` defaults
the marker to the station). ``file_type`` is NOV000, NOV770 or QCPIN.
A file holding more than one stream (NOV770 has two antennas) needs
``log_source``, the name only (e.g. ``RANGECMP5B_1``), or the call
raises :class:`SfgUsageError` naming the streams.

Files land in ``out_dir`` only once ``sfg`` has written all of them;
``Result.outputs`` lists them.

### `Sfg.rinex_qc(self, path: 'PathLike') -> 'Result'`

Quality-check one RINEX observation file. ``sfg rnxqc`` writes the text
report beside it as ``<path>.S``, the one output listed.

### `Sfg.rinex_qc_rows(self, paths: 'Paths', scope: 'Scope | str') -> 'pa.Table'`

Quality-check RINEX 3 observation files into ``rinex_qc`` rows, as
``ingest(paths, scope, database="gnssa_l1", table="rinex_qc")`` writes
them to the catalog.

### `Sfg.write(self, data: 'pa.Table', table: 'str', scope: 'Scope | str', *, database: 'str' = 'gnssa_l2', source_stream: 'str | None' = None, strict: 'bool' = False) -> 'Result'`

Write rows computed in Python into a Level 1 or 2 table.

``data`` has the table's columns, and every ``stream_edid`` is of
``scope``. ``sfg`` checks both against its table definition and
replaces the rows over the data's span, so writing again replaces.

