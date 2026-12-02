# Help shared-linked apps use the same Arc server over the LAN

A claim can include the server ID and a private IPv4 address from the direct upstream
connection. The latter helps an app reach a reverse proxy on the LAN while using the same
HTTPS hostname, port and certificate checks. The app verifies the server ID before routing
credentials locally. These details travel directly from Arc to the linked device.

Both fields are optional. The broker, D1 schema, expiry and session access rules stay the
same. The pilot returns no address for direct HTTPS, loopback or a public peer. Existing
pairing diagnostics remain and exclude addresses, keys and tokens. Physical tests are pending.
