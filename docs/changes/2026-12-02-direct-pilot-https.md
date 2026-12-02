# Serve direct LAN HTTPS for the shared-linking pilot

The pilot creates a private TLS identity in the Arc data directory and uses the existing
HTTP/HTTPS port for direct LAN connections. Only home-network clients using the dedicated
LAN hostname can select the pilot certificate. Public TLS and HTTP continue to use their
existing configuration. The public HTTPS claim supplies the fingerprint of the public key
and the local port. The Worker and D1 schema are unchanged.

Linked apps verify the fingerprint and Arc instance before sending credentials. The
private key file survives restarts. If it is replaced or its certificate expires, apps
can still use the public route and link again. The initial pairing still needs public
HTTPS. The server logs a warning if its LAN identity is unavailable, without logging key
material. Physical-device verification is pending.
