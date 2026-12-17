"""Reading catalog tables in Python with pyiceberg, as ``sfg export`` does.

``sfg plan export ...`` resolves a read into a Job: it checks every argument
(the database and tables, the columns, the log sources against the scope)
and resolves the catalog configuration, so nothing here reads the SFG YAML
file. This module then scans the tables the Job selects, from the catalog
the Job names.

Only what has been checked against ``sfg export`` is read here; anything else
is *unsupported*, decided from the Job before any table is opened, and
:meth:`Sfg.read_table` sends it to ``sfg export`` instead:

* a ``local`` catalog without extra properties (Glue, REST and SQL catalogs
  are read by ``sfg``);
* no time window: the column a window bounds is part of ``sfg``'s table
  definitions, which the catalog does not record.

The rows are the same as ``sfg export`` gives, in no defined order, with the
same Arrow schema: a table with rows has the scanned schema, and one without
has the table's schema with each field's Parquet field id, as ``sfg`` writes
it. A failure while reading (a missing table, a permission or I/O error) is
raised, never retried through ``sfg``.
"""

from __future__ import annotations

import logging
from pathlib import Path
from typing import TYPE_CHECKING, Any

import pyarrow as pa

from .errors import SfgError

if TYPE_CHECKING:
    from pyiceberg.expressions import BooleanExpression

logger = logging.getLogger("earthscope_sfg_tools.sfg")

# The stream EDID separator (fileid.Sep in Go).
SEP = "."
# The Job's select keys this module serves; any other set key is unsupported.
_SELECT_KEYS = {"scope", "tables", "log_sources", "window", "columns"}


def available() -> bool:
    """Whether pyiceberg and PyYAML are installed (the ``iceberg`` extra)."""
    try:
        import pyiceberg  # noqa: F401
        import yaml  # noqa: F401
    except ImportError:
        return False
    return True


def load_job(text: bytes) -> dict[str, Any]:
    """The Job document ``sfg plan`` printed, as YAML."""
    import yaml

    return yaml.safe_load(text)


def unsupported(job: dict[str, Any]) -> str | None:
    """Why the Job's read is not served here, or ``None`` if it is."""
    source, select = job.get("source") or {}, job.get("select") or {}
    if source.get("kind") != "iceberg":
        return f"source kind {source.get('kind')!r} is not a catalog"
    catalog = source.get("catalog") or {}
    if catalog.get("type") != "local":
        return f"a {catalog.get('type')} catalog is read by sfg"
    if catalog.get("properties"):
        return "a catalog with properties is read by sfg"
    if select.get("window"):
        return "a time window is applied by sfg, which knows each table's time column"
    if extra := sorted(k for k, v in select.items() if v and k not in _SELECT_KEYS):
        return f"the selection sets {', '.join(extra)}"
    return None


def read(job: dict[str, Any]) -> dict[str, pa.Table]:
    """Every table the Job selects, by name, with or without rows.

    Raises:
        SfgError: a table is not in the catalog, or the local warehouse has
            no catalog.
    """
    from pyiceberg.catalog.sql import SqlCatalog
    from pyiceberg.exceptions import NoSuchNamespaceError, NoSuchTableError

    if reason := unsupported(job):
        raise ValueError(f"not a native read: {reason}")
    catalog, select = job["source"]["catalog"], job["select"]
    warehouse = Path(catalog["warehouse"])
    db = warehouse / "catalog.db"
    if not db.is_file():
        # sfg refuses this too, rather than create an empty catalog.
        raise SfgError(f"local warehouse {warehouse}: no catalog.db")
    cat = SqlCatalog(
        "default",  # the name sfg and pyiceberg's load_catalog give a local warehouse
        uri=f"sqlite:///{db}",
        warehouse=f"file://{warehouse}",
        init_catalog_tables="false",
    )
    namespace, declared = catalog["database"], catalog["schema"]
    row_filter = stream_filter(select["scope"], select.get("log_sources"))
    columns = select.get("columns") or None
    out = {}
    for name in select["tables"]:
        try:
            table = cat.load_table((namespace, name))
        except (NoSuchTableError, NoSuchNamespaceError) as e:
            raise SfgError(f"{declared}.{name}: not in the catalog") from e
        logger.info(
            "pyiceberg: reading %s.%s from %s where %s",
            namespace,
            name,
            warehouse,
            row_filter,
        )
        scan = table.scan(
            row_filter=row_filter,
            selected_fields=tuple(columns) if columns else ("*",),
        )
        rows = scan.to_arrow()
        if rows.num_rows == 0:
            rows = _empty(table.schema(), columns)
        else:
            rows = _small(rows.select(columns) if columns else rows)
        logger.info("pyiceberg: read %s.%s: %d rows", namespace, name, rows.num_rows)
        out[name] = rows
    return out


def stream_filter(scope: str, log_sources: list[str] | None) -> BooleanExpression:
    """The ``stream_edid`` filter of a scope and log sources, as
    ``storage.Selection.Filter`` makes it.

    The scope ``NET[/STA[/CAMP]]`` is a prefix of the stream EDID. A log
    source ``FILE_TYPE.NAME`` is one whole stream; a file type or product
    alone is that stream or any stream under it.
    """
    from pyiceberg.expressions import EqualTo, Or, StartsWith

    # pyiceberg's expressions take (term, literal) positionally; type
    # checkers read their pydantic fields instead, hence the ignores.
    base = SEP.join(scope.split("/"))
    if not log_sources:
        return StartsWith("stream_edid", base + SEP)  # type: ignore[call-arg, arg-type]
    terms: list[BooleanExpression] = []
    for ls in log_sources:
        stream = base + SEP + ls
        terms.append(EqualTo("stream_edid", stream))  # type: ignore[call-arg, arg-type]
        if SEP not in ls:
            terms.append(StartsWith("stream_edid", stream + SEP))  # type: ignore[call-arg, arg-type]
    expr = terms[0]
    for term in terms[1:]:
        expr = Or(expr, term)
    return expr


def _empty(schema, columns: list[str] | None) -> pa.Table:
    """A table with no rows, with the schema ``sfg export`` writes for one."""
    from pyiceberg.io.pyarrow import schema_to_pyarrow

    arrow = schema_to_pyarrow(schema, include_field_ids=True)
    if columns:
        arrow = pa.schema([arrow.field(c) for c in columns])
    return _small(arrow.empty_table())


def _small(table: pa.Table) -> pa.Table:
    """table with large strings, binaries and lists as their 32-bit kinds,
    as ``sfg`` writes them."""
    fields = [f.with_type(_small_type(f.type)) for f in table.schema]
    schema = pa.schema(fields, metadata=table.schema.metadata)
    return table if schema.equals(table.schema) else table.cast(schema)


def _small_type(t: pa.DataType) -> pa.DataType:
    if pa.types.is_large_string(t):
        return pa.string()
    if pa.types.is_large_binary(t):
        return pa.binary()
    if pa.types.is_large_list(t):
        return pa.list_(t.value_field.with_type(_small_type(t.value_type)))
    if pa.types.is_list(t):
        return pa.list_(t.value_field.with_type(_small_type(t.value_type)))
    if pa.types.is_struct(t):
        return pa.struct([f.with_type(_small_type(f.type)) for f in t])
    return t
