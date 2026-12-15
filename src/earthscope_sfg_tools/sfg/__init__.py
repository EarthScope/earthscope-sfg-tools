"""Python client of the bundled ``sfg`` binary.

``Sfg`` runs one ``sfg`` command per call: parsing raw files, ingesting into
and exporting from Iceberg catalogs, writing RINEX, and CRINEX conversion.
See :mod:`earthscope_sfg_tools.sfg.client` for which command each method runs.

    from earthscope_sfg_tools.sfg import Catalog, Sfg

    sfg = Sfg(Catalog.local("warehouse"))
    tables = sfg.parse(["x_DFOP00.raw"], "NET/STA/CAMP", file_types=["DFOP00"])
    sfg.ingest(["raw/"], "NET/STA/CAMP")
    inspva = sfg.export("NET/STA/CAMP", table="inspva")
"""

from ._binary import find_binary
from .client import Sfg
from .errors import BinaryNotFoundError, SfgError, SfgPartialError, SfgUsageError
from .models import (
    Catalog,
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
