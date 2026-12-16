"""QCPIN RANGEA logs as a NovAtel ASCII file.

Write daily RINEX from a QCPIN file with ``Sfg.export_rinex(out_dir, paths=..., settings=...)``:
``sfg rinex`` reads QCPIN directly.
"""

from pathlib import Path

from .rangea_parser import _parse_header, extract_rangea_strings_from_qcpin


def qcpin_to_novatelpin(source: str | Path, writedir: str | Path) -> Path:
    """Write the RANGEA logs in a QCPIN JSON file to a NovAtel ASCII file.

    Args:
        source: Path to the QCPIN JSON file.
        writedir: Directory for the output ``<source stem>_novpin.txt``.

    Returns:
        Path to the NovAtel ASCII file, one RANGEA log per line in GPS-time
        order.
    """
    source = Path(source)
    rangea = extract_rangea_strings_from_qcpin(source)
    rangea.sort(key=lambda log: _parse_header(log.split(";", 1)[0])[:2])
    novatel_pin = Path(writedir) / f"{source.stem}_novpin.txt"
    novatel_pin.write_text("".join(log.rstrip("\n") + "\n" for log in rangea))
    return novatel_pin
