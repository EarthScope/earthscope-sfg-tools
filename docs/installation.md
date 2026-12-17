# Installation

## Prerequisites

- [pixi](https://pixi.sh) — used for environment and task management
- Python 3.11+
- Go 1.25+ *(only required if building the optional Go binaries)*

### Install pixi

::::{tab-set}
:::{tab-item} macOS (Homebrew)
```bash
brew install pixi
```
:::
:::{tab-item} macOS / Linux
```bash
curl -fsSL https://pixi.sh/install.sh | bash
```
:::
::::

## Set up the project

Clone the repository and install all dependencies:

```bash
git clone https://github.com/EarthScope/earthscope-sfg-tools.git
cd earthscope-sfg-tools
pixi install
```

This creates isolated environments under `.pixi/envs/`.

## Environments

Two environments are available depending on what you need:

| Environment | Includes | Use when |
|-------------|----------|----------|
| `default` | Core Python deps, Go, pyiceberg | General development and testing |
| `geolab` | + Jupyter | Interactive exploration |

Activate a specific environment:

```bash
pixi shell -e geolab
```

## The `sfg` binary

Parsing, Iceberg ingest and export, RINEX and CRINEX are done by the Go `sfg`
binary, driven from Python by `earthscope_sfg_tools.sfg.Sfg`. The SDK looks for
it in this order: `$SFG_BINARY`, the binary inside a platform wheel,
`src/go/build/sfg_<os>_<arch>` in a source checkout, then `sfg` on `PATH`.

In a source checkout, build it with (Go 1.25+):

```bash
pixi run build-go
```

### Native catalog reads

`Sfg.read_table` and `Sfg.read_tables` read a local catalog with pyiceberg
when the `iceberg` extra is installed, and with `sfg export` otherwise; the
rows and Arrow schema are the same either way. `sfg` still checks every read
and resolves the catalog configuration, and reads that pyiceberg does not
serve here (a time window, or a Glue, REST or SQL catalog) go to `sfg export`.
`reader="go"` or `reader="native"` chooses explicitly.

```bash
uv pip install "earthscope-sfg-tools[iceberg]"
```

The pixi `default` environment includes it.

## Install with uv

Each platform wheel carries its own `sfg` binary, so no Go is needed to install
one. Build the wheels (needs uv and Go; `sfg` is pure Go, so one machine builds
every platform):

```bash
scripts/build_wheels.sh
```

or only some platforms:

```bash
scripts/build_wheels.sh darwin/arm64 linux/amd64
```

The wheels land in `dist/`, one per platform: macOS arm64 and x86_64 (12+),
Linux x86_64 and aarch64 (glibc or musl), and Windows amd64 and arm64. Install
the matching one into a uv environment:

```bash
uv pip install --find-links dist earthscope-sfg-tools
```

or add it to a uv project:

```bash
uv add --find-links dist earthscope-sfg-tools
```

`uv pip install .` from a checkout builds a wheel for this machine, compiling
`sfg` if Go is on `PATH`; without Go it installs the Python package alone.

## Releasing to PyPI

`.github/workflows/release.yml` publishes a release when a `v*` tag is pushed.
It builds the sdist and every platform wheel with `scripts/build_wheels.sh`,
installs each wheel on Linux (x86_64 and arm64), macOS and Windows and runs its
`sfg`, then uploads to PyPI through trusted publishing (no API token).

1. Bump `version` in `pyproject.toml` and merge it to `main`.
2. Tag that commit with the same version and push the tag:

   ```bash
   git tag v0.3.0 && git push origin v0.3.0
   ```

The build fails if the tag and `pyproject.toml` disagree. Running the workflow
by hand (Actions → Release to PyPI → Run workflow) builds and tests the wheels
without publishing.

One-time setup: on PyPI, add a trusted publisher for the project
`earthscope-sfg-tools` with owner `EarthScope`, repository
`earthscope-sfg-tools`, workflow `release.yml` and environment `pypi`; and in
the GitHub repository create the `pypi` environment (Settings → Environments),
optionally with required reviewers.

## Verify the installation

```bash
pixi run test
```
