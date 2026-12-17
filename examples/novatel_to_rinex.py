"""Write daily RINEX from NovAtel NOV000/NOV770 files with the sfg SDK.

Each ``Sfg.export_rinex`` call is one ``sfg rinex export`` run over the files of one
type, and writes one stream (one antenna) as daily RINEX files. The command
line is logged at INFO, so it can be re-run in a shell.
"""

import logging
from pathlib import Path

from earthscope_sfg_tools.sfg import RinexMetadata, Sfg

logging.basicConfig(level=logging.INFO)

NETWORK = "cascadia-gorda"
STATION = "GCC1"
CAMPAIGN = "2023_A_1063"
PROJECT_DIRECTORY = Path("/path/to/project/directory")

raw = PROJECT_DIRECTORY / NETWORK / STATION / CAMPAIGN / "raw"
out = PROJECT_DIRECTORY / NETWORK / STATION / CAMPAIGN / "processed"
out.mkdir(parents=True, exist_ok=True)

# The RINEX header. Fields left out take RinexMetadata's defaults.
settings = RinexMetadata(marker_name=STATION, run_by="EarthScope")

# modulo_ms decimates: 1000 keeps 1 Hz epochs, 15000 every 15 s, 0 all of
# them. Loss-of-lock flags on dropped epochs carry to the next kept one.
sfg = Sfg()
written = []
for file_type, log_source in [
    ("NOV000", None),  # one stream per file
    ("NOV770", "NOV770.RANGECMP5B"),  # two antennas: RANGECMP5B and RANGECMP5B_1
]:
    files = sorted(raw.glob(f"*{file_type}*"))
    if files:
        res = sfg.export_rinex(
            out,
            paths=files,
            settings=settings,
            log_source=log_source,
            modulo_ms=1000,
        )
        written += res.paths

print(f"Generated {len(written)} RINEX files:")
for path in written:
    print(f" - {path}")
