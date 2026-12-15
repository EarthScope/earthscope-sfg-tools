# errors

`earthscope_sfg_tools.sfg.errors`

Errors the SDK raises, one per ``sfg`` exit code that is not a success.

## class `BinaryNotFoundError`

No ``sfg`` binary was found (see :func:`find_binary`).

## class `SfgError`

``sfg`` failed (exit 1), or its output could not be read.

``result`` is the run's Result when ``sfg`` wrote one; ``stderr`` is the
tail of its standard error.

## class `SfgPartialError`

Some inputs failed (exit 3) on a call made with ``strict=True``.
``result.failed`` lists them.

## class `SfgUsageError`

``sfg`` refused the call as stated (exit 2): a missing, inapplicable or
invalid argument, found before anything was written. Fix the call.
