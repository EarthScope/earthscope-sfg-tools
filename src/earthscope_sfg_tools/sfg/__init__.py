"""Task-oriented Python client of the bundled ``sfg`` binary.

``Sfg`` parses raw files, reads and writes Iceberg catalogs, writes, checks
and converts RINEX, and runs Jobs. See :mod:`earthscope_sfg_tools.sfg.client`
for the methods and the ``sfg`` command each runs.

    from earthscope_sfg_tools.sfg import Catalog, Sfg

    client = Sfg(catalog=Catalog.local("./warehouse"))
    observations = client.parse_table(
        "data/", scope="NET/STA/CAMP", table="gnss_observations"
    )
    result = client.ingest("data/", scope="NET/STA/CAMP")
    inspva = client.read_table("NET/STA/CAMP", "inspva")

Catalog reads use pyiceberg when the ``iceberg`` extra is installed and the
read is one it serves; see :meth:`Sfg.read_table`.
"""

from ._binary import find_binary
from .client import Sfg
from .errors import BinaryNotFoundError, SfgError, SfgPartialError, SfgUsageError
from .models import (
    Catalog,
    Error,
    Inferred,
    Input,
    Output,
    QcOptions,
    Result,
    RinexMetadata,
    Scope,
    Stream,
)

__all__ = [
    "BinaryNotFoundError",
    "Catalog",
    "Error",
    "Inferred",
    "Input",
    "Output",
    "QcOptions",
    "Result",
    "RinexMetadata",
    "Scope",
    "Sfg",
    "SfgError",
    "SfgPartialError",
    "SfgUsageError",
    "Stream",
    "find_binary",
]
