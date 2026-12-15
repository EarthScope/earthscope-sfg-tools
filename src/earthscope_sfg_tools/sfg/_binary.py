"""Finding the ``sfg`` binary."""

from __future__ import annotations

import os
import platform
import shutil
from pathlib import Path

from .errors import BinaryNotFoundError

_PKG = Path(__file__).resolve().parent.parent
# A platform wheel installs the binary here (see hatch_build.py).
WHEEL_BIN = _PKG / "bin"
# A source checkout builds it here (make in src/go).
SOURCE_BUILD = _PKG.parent / "go" / "build"

_ARCH = {"x86_64": "amd64", "amd64": "amd64", "arm64": "arm64", "aarch64": "arm64"}


def go_platform() -> tuple[str, str]:
    """This machine as Go names it: ``(GOOS, GOARCH)``, e.g. ``("darwin", "arm64")``."""
    return platform.system().lower(), _ARCH.get(
        platform.machine().lower(), platform.machine().lower()
    )


def find_binary() -> Path:
    """The ``sfg`` binary to run.

    Looked for in order: ``$SFG_BINARY``; the binary a platform wheel
    installs; ``src/go/build/sfg_<os>_<arch>`` in a source checkout; ``sfg``
    on ``PATH``.

    Raises:
        BinaryNotFoundError: if none is found.
    """
    exe = ".exe" if os.name == "nt" else ""
    goos, goarch = go_platform()
    candidates = []
    if env := os.environ.get("SFG_BINARY"):
        candidates.append(Path(env))
    candidates += [WHEEL_BIN / f"sfg{exe}", SOURCE_BUILD / f"sfg_{goos}_{goarch}{exe}"]
    for path in candidates:
        if path.is_file():
            return path
    if found := shutil.which("sfg"):
        return Path(found)
    raise BinaryNotFoundError(
        "no sfg binary: install a platform wheel of earthscope-sfg-tools, build it "
        "with `make` in src/go, put sfg on PATH, or set SFG_BINARY. Looked in: "
        + ", ".join(str(p) for p in candidates)
    )
