"""Running ``sfg``: one process per call, its standard error forwarded to
logging while it runs, its exit code mapped to a Result or an exception.

Two kinds of command run here. A *work* command (every verb, and ``run``)
writes a JSON Result to ``--result`` and is run with :func:`run`. Any other
command (``schema``, ``plan``, ``iceberg build``) writes no Result, so
:func:`call` runs it and returns its standard output, raising on failure
rather than making up a Result.
"""

from __future__ import annotations

import collections
import io
import logging
import os
import re
import shlex
import signal
import subprocess
import tempfile
import threading
from dataclasses import dataclass
from pathlib import Path

from .errors import SfgError, SfgPartialError, SfgUsageError
from .models import Result

logger = logging.getLogger("earthscope_sfg_tools.sfg")

EXIT_OK, EXIT_FATAL, EXIT_USAGE, EXIT_PARTIAL = 0, 1, 2, 3

# Go's log/slog default: "2026/12/14 20:10:49 WARN message k=v".
_SLOG = re.compile(r"^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d (DEBUG|INFO|WARN|ERROR) ")
# logrus, from libraries: `time="..." level=warning msg="..."`.
_LOGRUS = re.compile(r"\blevel=(\w+)")
_LEVELS = {
    "trace": logging.DEBUG,
    "debug": logging.DEBUG,
    "info": logging.INFO,
    "warn": logging.WARNING,
    "warning": logging.WARNING,
    "error": logging.ERROR,
    "fatal": logging.CRITICAL,
    "panic": logging.CRITICAL,
}
_TAIL = 40  # stderr lines kept for an error message


def level_of(line: str) -> int:
    """The logging level of one line of ``sfg`` standard error."""
    if m := _SLOG.match(line) or _LOGRUS.search(line):
        return _LEVELS.get(m.group(1).lower(), logging.INFO)
    if line.startswith("Error:"):
        return logging.ERROR
    return logging.INFO


@dataclass
class _Exit:
    """How one ``sfg`` process ended."""

    code: int
    stdout: bytes
    stderr: str  # its last lines


def run(
    binary: Path,
    args: list[str],
    *,
    raise_on_partial: bool = False,
    stdin: bytes | None = None,
) -> tuple[Result, bytes]:
    """Run the work command ``sfg ARGS``; return its Result and standard output.

    ``stdin`` is written to its standard input, which is otherwise empty.
    The Result is read from ``--result``; if ``sfg`` wrote none (it crashed,
    or could not read its flags), the SDK makes one from the exit code.

    Raises:
        SfgUsageError: exit 2.
        SfgPartialError: exit 3 with ``raise_on_partial``.
        SfgError: any other failure, or an unreadable Result.
    """
    shown = shlex.join(["sfg", *args])
    with tempfile.TemporaryDirectory(prefix="sfg-") as tmp:
        result_path = Path(tmp) / "result.json"
        logger.info("%s", shown)
        ended = _spawn([str(binary), *args, "--result", str(result_path)], stdin)
        res = None
        if result_path.exists() and result_path.stat().st_size:
            try:
                res = Result.model_validate_json(result_path.read_text())
            except ValueError as e:
                raise SfgError(
                    f"{shown}: unreadable result: {e}", stderr=ended.stderr
                ) from e
    if res is None:
        res = Result(
            command=shown,
            status=_STATUS.get(ended.code, "failed"),
            exit_code=ended.code,
        )

    code, stderr = ended.code, ended.stderr
    if code == EXIT_OK:
        return res, ended.stdout
    message = _message(res, stderr) or f"exit {code}"
    if code == EXIT_USAGE:
        raise SfgUsageError(f"{res.command}: {message}", res, stderr)
    if code == EXIT_PARTIAL:
        if raise_on_partial:
            raise SfgPartialError(
                f"{res.command}: some inputs failed: {message}", res, stderr
            )
        return res, ended.stdout
    raise SfgError(f"{res.command} exited {code}: {message}", res, stderr)


def call(binary: Path, args: list[str], *, log_level: int = logging.INFO) -> bytes:
    """Run ``sfg ARGS``, a command that writes no Result; return its
    standard output.

    The command line is logged at ``log_level``.

    Raises:
        SfgUsageError: exit 2.
        SfgError: any other non-zero exit.
    """
    shown = shlex.join(["sfg", *args])
    logger.log(log_level, "%s", shown)
    ended = _spawn([str(binary), *args], None)
    if ended.code == EXIT_OK:
        return ended.stdout
    message = _stderr_message(ended.stderr) or f"exit {ended.code}"
    if ended.code == EXIT_USAGE:
        raise SfgUsageError(f"{shown}: {message}", stderr=ended.stderr)
    raise SfgError(f"{shown} exited {ended.code}: {message}", stderr=ended.stderr)


def _spawn(argv: list[str], stdin: bytes | None) -> _Exit:
    """Run argv to its end, forwarding its standard error to logging."""
    proc = subprocess.Popen(
        argv,
        stdin=subprocess.DEVNULL if stdin is None else subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        env=_env(),
    )
    tail: collections.deque = collections.deque(maxlen=_TAIL)
    forwarder = threading.Thread(
        target=_forward, args=(_text(proc.stderr), tail), daemon=True
    )
    forwarder.start()
    if stdin is not None:
        # On its own thread, so a full pipe can't block reading stdout.
        threading.Thread(target=_feed, args=(proc.stdin, stdin), daemon=True).start()
    try:
        stdout = proc.stdout.read()
        code = proc.wait()
    except KeyboardInterrupt:
        _stop(proc)
        raise
    finally:
        forwarder.join(timeout=5)
    return _Exit(code, stdout, "\n".join(tail))


_STATUS = {EXIT_OK: "ok", EXIT_USAGE: "usage", EXIT_PARTIAL: "partial"}


def _env() -> dict[str, str]:
    # The SDK never reads $SFG_CONFIG (a configured catalog names its file),
    # nor lets $SFG_STRICT change what a call means.
    env = dict(os.environ)
    env.pop("SFG_CONFIG", None)
    env.pop("SFG_STRICT", None)
    return env


def _forward(stream, tail: collections.deque) -> None:
    for line in stream:
        line = line.rstrip("\n")
        if line:
            tail.append(line)
            logger.log(level_of(line), "sfg: %s", line)


def _feed(pipe, data: bytes) -> None:
    """Write data to pipe and close it; sfg may exit before reading it all."""
    try:
        pipe.write(data)
        pipe.close()
    except (BrokenPipeError, OSError):
        pass


def _text(stream):
    return io.TextIOWrapper(stream, encoding="utf-8", errors="replace")


def _message(res: Result, stderr: str) -> str:
    if res.errors:
        return "; ".join(e.message for e in res.errors)
    if failed := res.failed:
        return "; ".join(f"{i.path}: {i.error}" for i in failed)
    return _stderr_message(stderr)


def _stderr_message(stderr: str) -> str:
    errors = [ln for ln in stderr.splitlines() if ln.startswith("Error:")]
    if errors:
        return errors[-1].removeprefix("Error:").strip()
    return stderr.splitlines()[-1] if stderr else ""


def _stop(proc: subprocess.Popen) -> None:
    """Interrupt ``sfg``, then kill it if it is still running after 10 s."""
    try:
        if os.name == "nt":
            proc.terminate()
        else:
            proc.send_signal(signal.SIGINT)
        proc.wait(timeout=10)
    except (subprocess.TimeoutExpired, OSError):
        proc.kill()
        proc.wait()
