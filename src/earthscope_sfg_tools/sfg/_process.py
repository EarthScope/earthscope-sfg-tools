"""Running ``sfg``: one process per call, its standard error forwarded to
logging while it runs, its exit code mapped to a Result or an exception."""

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


def _forward(stream, tail: collections.deque) -> None:
    for line in stream:
        line = line.rstrip("\n")
        if line:
            tail.append(line)
            logger.log(level_of(line), "sfg: %s", line)


def _env() -> dict[str, str]:
    # The SDK never reads $SFG_CONFIG: a configured catalog names its file.
    env = dict(os.environ)
    env.pop("SFG_CONFIG", None)
    return env


def run(
    binary: Path,
    args: list[str],
    *,
    strict: bool = False,
    cwd: Path | None = None,
    stdin: bytes | None = None,
) -> tuple[Result, bytes]:
    """Run ``sfg ARGS``; return its Result and standard output.

    ``stdin`` is written to its standard input, which is otherwise empty.

    The Result is read from ``--result``; if ``sfg`` wrote none, the SDK
    makes one from the exit code.

    Raises:
        SfgUsageError: exit 2.
        SfgPartialError: exit 3 with ``strict``.
        SfgError: any other failure.
    """
    with tempfile.TemporaryDirectory(prefix="sfg-") as tmp:
        result_path = Path(tmp) / "result.json"
        argv = [str(binary), *args, "--result", str(result_path)]
        shown = shlex.join(["sfg", *args])
        logger.info("%s", shown)

        proc = subprocess.Popen(
            argv,
            stdin=subprocess.DEVNULL if stdin is None else subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            cwd=cwd,
            env=_env(),
        )
        tail: collections.deque = collections.deque(maxlen=_TAIL)
        stderr_text = _text(proc.stderr)
        forwarder = threading.Thread(
            target=_forward, args=(stderr_text, tail), daemon=True
        )
        forwarder.start()
        if stdin is not None:
            # On its own thread, so a full pipe can't block reading stdout.
            threading.Thread(
                target=_feed, args=(proc.stdin, stdin), daemon=True
            ).start()
        try:
            stdout = proc.stdout.read()
            code = proc.wait()
        except KeyboardInterrupt:
            _stop(proc)
            raise
        finally:
            forwarder.join(timeout=5)

        stderr = "\n".join(tail)
        res = None
        if result_path.exists() and result_path.stat().st_size:
            try:
                res = Result.model_validate_json(result_path.read_text())
            except ValueError as e:
                raise SfgError(f"{shown}: unreadable result: {e}", stderr=stderr) from e
        if res is None:
            res = Result(
                command=shown, status=_STATUS.get(code, "failed"), exit_code=code
            )

    if code == EXIT_OK:
        return res, stdout
    message = _message(res, stderr) or f"exit {code}"
    if code == EXIT_USAGE:
        raise SfgUsageError(f"{res.command}: {message}", res, stderr)
    if code == EXIT_PARTIAL:
        if strict:
            raise SfgPartialError(
                f"{res.command}: some inputs failed: {message}", res, stderr
            )
        return res, stdout
    raise SfgError(f"{res.command} exited {code}: {message}", res, stderr)


_STATUS = {EXIT_OK: "ok", EXIT_USAGE: "usage", EXIT_PARTIAL: "partial"}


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
