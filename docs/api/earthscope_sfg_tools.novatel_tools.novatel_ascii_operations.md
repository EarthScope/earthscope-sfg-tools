# novatel_ascii_operations

`earthscope_sfg_tools.novatel_tools.novatel_ascii_operations`

QCPIN RANGEA logs as a NovAtel ASCII file.

Write daily RINEX from a QCPIN file with ``Sfg.export_rinex(out_dir, paths=..., settings=...)``:
``sfg rinex`` reads QCPIN directly.

## `qcpin_to_novatelpin(source: str | pathlib.Path, writedir: str | pathlib.Path) -> pathlib.Path`

Write the RANGEA logs in a QCPIN JSON file to a NovAtel ASCII file.

Args:
    source: Path to the QCPIN JSON file.
    writedir: Directory for the output ``<source stem>_novpin.txt``.

Returns:
    Path to the NovAtel ASCII file, one RANGEA log per line in GPS-time
    order.
