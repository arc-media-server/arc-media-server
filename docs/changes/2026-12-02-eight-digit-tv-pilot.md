# Eight-digit TV linking pilot

The staging TV and browser pilot show one code, and the web approval page accepts it
with or without a separator. The person approving the device still confirms its name and
scope before the TV checks the server address and signs the direct challenge.

With `AMS_LINK_NUMERIC_PILOT=true`, Arc checks all eight digits against the device's
temporary public key. This gives about 27 bits of key verification for manual entry.
The QR keeps the 48-bit fingerprint, and earlier two-code builds remain supported.
Only the staging Worker issues eight-digit codes. The shorter check is an explicit pilot
option on the Arc server. There's no D1 migration and expiry still applies to all codes.

The same rate limits, expiry and proof of possession apply. Ordinary conflicts and
wrong codes return the existing user-facing errors. Existing diagnostics log failures
without recording any code, key, session or request body.
