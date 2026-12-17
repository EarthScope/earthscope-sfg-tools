"""Hatchling build hook: put the Go ``sfg`` binary into a platform wheel.

A wheel holds one ``sfg`` binary, at ``earthscope_sfg_tools/bin/sfg`` (``sfg.exe``
on Windows), where ``earthscope_sfg_tools.sfg.find_binary`` looks first, and
is tagged for that binary's platform, e.g. ``py3-none-macosx_12_0_arm64``.
``sfg`` is pure Go (CGO off), so one machine with Go builds every platform's
wheel: ``SFG_GOOS`` and ``SFG_GOARCH`` choose the target (default: this
machine). ``scripts/build_wheels.sh`` builds them all.

Without Go, and with no target asked for, the hook warns and builds a pure
``py3-none-any`` wheel without the binary (e.g. for the docs job); the SDK
then needs ``sfg`` on ``PATH`` or ``$SFG_BINARY``. The sdist ships the Go
source, so a wheel built from it compiles ``sfg`` the same way.
"""

from __future__ import annotations

import os
import shutil
import subprocess
from pathlib import Path

from hatchling.builders.hooks.plugin.interface import BuildHookInterface

# Wheel platform tags by Go target. A CGO-free Go binary is static, so a
# Linux wheel suits both glibc (manylinux) and musl (musllinux). Go 1.25
# needs macOS 12 and Windows 10.
PLATFORM_TAGS = {
    ("darwin", "arm64"): "macosx_12_0_arm64",
    ("darwin", "amd64"): "macosx_12_0_x86_64",
    (
        "linux",
        "amd64",
    ): "manylinux_2_17_x86_64.manylinux2014_x86_64.musllinux_1_1_x86_64",
    (
        "linux",
        "arm64",
    ): "manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64",
    ("windows", "amd64"): "win_amd64",
    ("windows", "arm64"): "win_arm64",
}


def _go_env(name: str) -> str:
    return subprocess.run(
        ["go", "env", name], capture_output=True, text=True, check=True
    ).stdout.strip()


class GoBuildHook(BuildHookInterface):
    """Compile ``sfg`` for the target platform and tag the wheel for it."""

    PLUGIN_NAME = "custom"

    def initialize(self, version, build_data):
        if self.target_name != "wheel":
            return
        go_dir = Path(self.root) / "src" / "go"
        if not (go_dir / "go.mod").exists():
            return

        asked = os.environ.get("SFG_GOOS") or os.environ.get("SFG_GOARCH")
        if shutil.which("go") is None:
            if asked:
                raise RuntimeError("SFG_GOOS/SFG_GOARCH set but `go` is not on PATH")
            self.app.display_warning(
                "`go` not found on PATH: building a py3-none-any wheel without the sfg binary."
            )
            return

        goos = os.environ.get("SFG_GOOS") or _go_env("GOOS")
        goarch = os.environ.get("SFG_GOARCH") or _go_env("GOARCH")
        platform_tag = PLATFORM_TAGS.get((goos, goarch))
        if platform_tag is None:
            raise RuntimeError(
                f"no wheel platform tag for {goos}/{goarch}; known: "
                + ", ".join(f"{o}/{a}" for o, a in PLATFORM_TAGS)
            )

        exe = "sfg.exe" if goos == "windows" else "sfg"
        out = go_dir / "build" / "wheel" / f"{goos}_{goarch}" / exe
        out.parent.mkdir(parents=True, exist_ok=True)
        self.app.display_info(f"Building sfg for {goos}/{goarch} ...")
        env = dict(os.environ, CGO_ENABLED="0", GOOS=goos, GOARCH=goarch)
        subprocess.run(
            [
                "go",
                "build",
                "-trimpath",
                "-buildvcs=false",
                "-ldflags=-s -w",
                "-o",
                str(out),
                "./cmd/sfg",
            ],
            cwd=go_dir,
            env=env,
            check=True,
        )

        build_data["force_include"][str(out)] = f"earthscope_sfg_tools/bin/{exe}"
        build_data["pure_python"] = False
        build_data["tag"] = f"py3-none-{platform_tag}"
        self.app.display_info(f"Bundled sfg; wheel tag py3-none-{platform_tag}")
