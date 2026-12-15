# misc

`earthscope_sfg_tools.utils.misc`

Miscellaneous lightweight utility functions.

## `listify(value)`

Wrap a non-list value in a list, or return it unchanged.

Args:
    value: Any value. If already a list, returned as-is.

Returns:
    The original list, or ``[value]`` for any non-list input.
