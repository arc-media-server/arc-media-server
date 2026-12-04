# Row cache results in detailed logs

The debug HTTP entry for a cached row route includes `row_cache` alongside its request ID and duration.

- `hit` means Arc served a stored response.
- `miss` means Arc ran the handler because the cache had no usable response.
- `bypass` means Arc skipped the cache, for example while a change was being saved.

The existing HTTP entry is the only record added to. Cache keys, request URLs, and query values
stay out of the log. Cache behavior and response headers are unchanged.

The focused request logger test covers all three outcomes, request ID correlation, and omission
of the field on an unrelated route.
