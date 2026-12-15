# cli

`earthscope_sfg_tools.catalog.cli`

Command line for the catalog access API.

    sfg-catalog export-posfilter --warehouse DIR --site-metadata site_metadata.json \
        --network N --station S --campaign C [--survey ID | --start T --end T] --out DIR

Without --survey or a window, every survey of the campaign is exported to
its own directory under --out. Each export is then run with
``gnatss run <dir>/config.yaml --posfilter --no-run-all``, or, exported with
--solver, ``gnatss run <dir>/config.yaml`` for the posfilter and the array
position.

## `main(argv: list[str] | None = None) -> int`

_No docstring._
