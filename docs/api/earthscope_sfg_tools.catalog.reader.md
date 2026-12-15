# reader

`earthscope_sfg_tools.catalog.reader`

Read access to the Level 0 Iceberg catalog written by the Go ingest
(``src/go``): a local SQLite catalog (``<warehouse>/catalog.db``, catalog
name ``default``) or AWS Glue over an S3 warehouse.

Reads always go through the table's current snapshot. Never read a
warehouse's data folders directly: replacing rows rewrites data files and
leaves the superseded ones on disk until snapshots are expired.

## class `Level0Reader`

Scope- and time-windowed reads of the Level 0 tables.

Parameters
----------
catalog : pyiceberg Catalog
    From :func:`open_catalog`.

**Methods**

### `Level0Reader.read(self, table: str, scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, start: datetime.datetime | str | None = None, end: datetime.datetime | str | None = None, *, columns: collections.abc.Iterable[str] | None = None, file_type: str | None = None, log_source: str | None = None, streams: collections.abc.Iterable[str] | None = None, where: pyiceberg.expressions.BooleanExpression | None = None) -> pandas.core.frame.DataFrame`

Rows of a Level 0 table for one scope and UTC window, sorted by time.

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

### `Level0Reader.table_def(self, name: str) -> earthscope_sfg_tools.datamodels.iceberg.schemas._base.TableDef`

_No docstring._


## `open_catalog(warehouse: str | pathlib.Path, *, type: str = 'sql', region: str | None = None) -> pyiceberg.catalog.Catalog`

Open the catalog the Go ingest writes.

Parameters
----------
warehouse : str or Path
    Local warehouse directory (``type="sql"``) or ``s3://`` URI (``"glue"``).
type : {"sql", "glue"}
region : str, optional
    AWS region for Glue; the AWS default chain otherwise.

## `stream_edid(scope: earthscope_sfg_tools.datamodels.iceberg.schemas._base.Scope, file_type: str, log_source: str) -> str`

The stream EDID of a Level 0 stream: network.station.campaign.file_type.log_source.
