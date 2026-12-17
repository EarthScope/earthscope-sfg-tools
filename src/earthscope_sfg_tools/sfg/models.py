"""The values the SDK passes to and gets back from ``sfg``.

``Result`` and its parts mirror the JSON that every ``sfg`` command that does
work writes with ``--result`` (``pkg/convert/result.go``), field for field.
The SDK builds one itself only when ``sfg`` wrote none (it crashed, or could
not read its flags).
"""

from __future__ import annotations

import json
import uuid
from dataclasses import dataclass
from datetime import datetime
from pathlib import Path

from pydantic import BaseModel, Field, field_validator


@dataclass(frozen=True)
class Scope:
    """A network, station and campaign: ``NET/STA/CAMP`` on the command line.

    Station and campaign may be left out where a command takes a partial
    scope (``export``); every command that stamps rows needs all three.
    """

    network: str
    station: str | None = None
    campaign: str | None = None

    @classmethod
    def parse(cls, text: str) -> "Scope":
        """Read ``NET[/STA[/CAMP]]``."""
        parts = text.split("/")
        if not 1 <= len(parts) <= 3 or not all(parts):
            raise ValueError(f"scope {text!r}: want NET, NET/STA or NET/STA/CAMP")
        return cls(*parts)

    @property
    def full(self) -> bool:
        """Whether station and campaign are both given."""
        return self.station is not None and self.campaign is not None

    def __str__(self) -> str:
        return "/".join(p for p in (self.network, self.station, self.campaign) if p)


@dataclass(frozen=True)
class Catalog:
    """A catalog of an SFG catalog configuration file.

    ``config`` is the YAML file (``sfg catalog add`` writes one) and ``name``
    one of its catalogs; ``None`` is its default. The SDK never reads
    ``$SFG_CONFIG``. Methods name the database to use (``gnssa_l0``, or the
    name the catalog gives it, such as ``dev_gnssa_l0``).
    """

    config: str | Path
    name: str | None = None

    @classmethod
    def local(cls, warehouse: str | Path) -> "Catalog":
        """A local SQLite catalog in the directory ``warehouse``. Its
        configuration is written there, as ``sfg.yaml``."""
        warehouse = Path(warehouse).resolve()
        warehouse.mkdir(parents=True, exist_ok=True)
        config = warehouse / "sfg.yaml"
        config.write_text(
            "default: local\ncatalogs:\n  local:\n    type: local\n"
            f"    warehouse: {json.dumps(str(warehouse))}\n"
        )
        return cls(config, "local")

    def flags(self) -> list[str]:
        """The CLI flags that name this catalog."""
        out = ["--config", str(self.config)]
        if self.name is not None:
            out += ["--catalog", self.name]
        return out


@dataclass(frozen=True)
class QcOptions:
    """What to write of the quality check of RINEX files.

    ``output`` is any of ``report`` (the full report of each file, as
    ``<RINEX name>.qc.json`` or ``.qc.txt``), ``table`` (the ``rinex_qc``
    rows of all the files, as one table file) and ``catalog`` (those rows
    into the ``rinex_qc`` table of ``database``, a Level 1 database of the
    client's catalog); ``both`` is ``report`` and ``table``. ``table`` and
    ``catalog`` need the scope and the log source the RINEX was written
    from.
    """

    output: str | tuple[str, ...] = "report"
    report_format: str = "json"
    table_format: str = "parquet"
    database: str | None = None

    @property
    def outputs(self) -> list[str]:
        return [self.output] if isinstance(self.output, str) else list(self.output)

    def flags(self) -> list[str]:
        """The CLI flags of the two formats."""
        return [
            "--report-format",
            self.report_format,
            "--table-format",
            self.table_format,
        ]


class Inferred(BaseModel):
    """A value ``sfg`` filled in for a flag that was not given."""

    flag: str
    value: str
    from_: str = Field("", alias="from")

    model_config = {"populate_by_name": True}


class Input(BaseModel):
    """One input file and what became of it: ``ok``, ``skipped`` or ``failed``."""

    path: str
    type: str = ""
    status: str
    error: str | None = None


class Stream(BaseModel):
    edid: str
    table: str
    rows: int
    start: datetime
    end: datetime


class Output(BaseModel):
    """One thing written: a file (``path``) or an Iceberg commit (``table``)."""

    kind: str
    path: str | None = None
    table: str | None = None
    rows: int = 0
    bytes: int | None = None


class Error(BaseModel):
    stage: str
    subject: str | None = None
    message: str


class Result(BaseModel):
    """What one ``sfg`` run did.

    ``command`` is the run as a long-form shell command line, to read or
    re-run, and ``job`` the same run as a Job document, which
    :meth:`Sfg.run` runs again. ``status`` is ``ok``, or ``partial`` when some inputs failed
    (exit 3); ``usage`` and ``failed`` runs raise, with the Result on the
    exception. ``elapsed_ms`` is how long ``sfg`` took.
    """

    schema_: int = Field(0, alias="schema")
    command: str
    status: str
    exit_code: int
    elapsed_ms: int = 0
    #: The resolved Job that ran: the document ``Sfg.run`` and ``sfg run -f``
    #: take. ``None`` when the run was refused before it had one.
    job: dict | None = None
    #: The values ``sfg`` filled in that the call did not give.
    inferred: list[Inferred] = Field(default_factory=list)
    inputs: list[Input] = Field(default_factory=list)
    streams: list[Stream] = Field(default_factory=list)
    outputs: list[Output] = Field(default_factory=list)
    errors: list[Error] = Field(default_factory=list)
    #: The full QC report of each RINEX file checked, in order.
    qc: list[dict] = Field(default_factory=list)

    model_config = {"populate_by_name": True}

    @property
    def ok(self) -> bool:
        """Whether every input was read and written."""
        return self.status == "ok"

    @property
    def failed(self) -> list[Input]:
        """The inputs that failed."""
        return [i for i in self.inputs if i.status == "failed"]

    @property
    def paths(self) -> list[Path]:
        """The files written, in order."""
        return [Path(o.path) for o in self.outputs if o.path and o.kind != "iceberg"]


class RinexMetadata(BaseModel):
    """Validated, immutable metadata for any NovAtel-to-RINEX conversion.

    Use ``RinexMetadata.load()`` as the single entry point regardless of
    whether the source is a dict, a JSON file path, an existing instance,
    or just a site code.  Call ``write()`` explicitly when a JSON file is
    needed on disk (e.g. to pass to a Go binary via ``-settings``).
    """

    model_config = {"frozen": True}

    marker_name: str = Field(..., description="Site name")
    rinex_version: str | None = Field(default="4.02")
    rinex_type: str | None = Field(default="O")
    rinex_system: str | None = Field(default="M")
    marker_number: str | None = Field(default="0001")
    marker_type: str | None = Field(default="GEODETIC")
    observer: str | None = Field(default="EarthScope")
    agency: str | None = Field(default="EarthScope")
    program: str | None = Field(default="gnsstools")
    run_by: str | None = Field(default="")
    date: str | None = Field(default=None)
    receiver_model: str | None = Field(default="NOV")
    receiver_serial: str | None = Field(default="XXXXXXXXXX")
    receiver_firmware: str | None = Field(default="0.0.0")
    antenna_model: str | None = Field(default="NOV850 NONE", validate_default=True)
    antenna_serial: str | None = Field(default="987654321")
    antenna_position: list[float] | None = Field(
        default_factory=lambda: [0.0, 0.0, 0.0]
    )
    antenna_offsetHEN: list[float] | None = Field(
        default_factory=lambda: [0.0, 0.0, 0.0]
    )

    @field_validator("antenna_model")
    @classmethod
    def normalize_antenna_model(cls, value: str | None) -> str | None:
        """Format the RINEX A20 antenna field as model (16) + radome (4).

        ``sfg`` writes the field as given, so ``"NOV850 NONE"`` would put the
        radome in the model's columns. Accept legacy combined strings and
        already padded fields. A missing radome means NONE; reject values that
        would otherwise be truncated.
        """
        if value is None:
            return None
        fields = value.split()
        if len(value) == 20 and len(fields) == 1:
            fields = [value[:16], value[16:]]
        if not fields:
            return ""
        if len(fields) > 2:
            raise ValueError("antenna_model must contain a model and optional radome")
        model = fields[0]
        radome = fields[1] if len(fields) == 2 else "NONE"
        if not model.isascii() or len(model) > 16:
            raise ValueError("antenna model must be at most 16 ASCII characters")
        if not radome.isascii() or len(radome) != 4 or not radome.isalnum():
            raise ValueError(
                "antenna radome must be four ASCII alphanumeric characters"
            )
        return f"{model:<16}{radome}"

    @classmethod
    def load(
        cls,
        source: "dict | Path | str | RinexMetadata | None" = None,
        *,
        site: str | None = None,
    ) -> "RinexMetadata":
        """Resolve and validate metadata from any supported source.

        Parameters
        ----------
        source:
            dict, Path/str to a JSON file, an existing RinexMetadata (returned
            as-is), or None (requires ``site``).
        site:
            4-character site code.  Used only when ``source`` is None.

        Raises
        ------
        ValueError
            Unsupported ``source`` type, or neither ``source`` nor ``site`` given.
        FileNotFoundError
            ``source`` is a path that does not exist.
        pydantic.ValidationError
            The resolved data fails model validation.
        """
        if source is None:
            if site is None:
                raise ValueError("Either source or site must be provided")
            if len(site) != 4:
                raise ValueError(f"site must be 4 characters, got {site!r}")
            return cls(marker_name=site, receiver_serial=uuid.uuid4().hex[:10])
        if isinstance(source, cls):
            return source
        if isinstance(source, dict):
            return cls(**source)
        if isinstance(source, (str, Path)):
            p = Path(source)
            if not p.exists():
                raise FileNotFoundError(f"Metadata file not found: {p}")
            with p.open() as fh:
                return cls(**json.load(fh))
        raise ValueError(
            f"source must be a dict, path, RinexMetadata, or None; got {type(source)}"
        )

    def write(self, path: Path | str) -> Path:
        """Serialise to JSON and return the resolved path."""
        path = Path(path)
        path.write_text(self.model_dump_json(indent=4))
        return path
