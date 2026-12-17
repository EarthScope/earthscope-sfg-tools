#!/usr/bin/env bash
# Build the sdist and one platform wheel per Go target into dist/.
#
#   scripts/build_wheels.sh                 # every platform
#   scripts/build_wheels.sh darwin/arm64    # some platforms
#
# Needs uv and Go; sfg is pure Go, so this machine builds every platform.
# Install one with:  uv pip install dist/earthscope_sfg_tools-*-<platform>.whl
# (or uv add / uv pip install --find-links dist earthscope-sfg-tools).
set -euo pipefail

cd "$(dirname "$0")/.."
targets=("$@")
if [ ${#targets[@]} -eq 0 ]; then
  targets=(darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64)
fi

uv build --sdist --out-dir dist
for target in "${targets[@]}"; do
  SFG_GOOS="${target%/*}" SFG_GOARCH="${target#*/}" uv build --wheel --out-dir dist
done
ls -l dist
