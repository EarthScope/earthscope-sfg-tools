"""Errors the SDK raises, one per ``sfg`` exit code that is not a success."""

from __future__ import annotations

from .models import Result


class SfgError(Exception):
    """``sfg`` failed (exit 1), or its output could not be read.

    ``result`` is the run's Result when ``sfg`` wrote one; ``stderr`` is the
    tail of its standard error.
    """

    def __init__(self, message: str, result: Result | None = None, stderr: str = ""):
        super().__init__(message)
        self.result = result
        self.stderr = stderr


class SfgUsageError(SfgError):
    """``sfg`` refused the call as stated (exit 2): a missing, inapplicable or
    invalid argument, found before anything was written. Fix the call."""


class SfgPartialError(SfgError):
    """Some inputs failed (exit 3) on a call made with ``strict=True``.
    ``result.failed`` lists them."""


class BinaryNotFoundError(SfgError):
    """No ``sfg`` binary was found (see :func:`find_binary`)."""
