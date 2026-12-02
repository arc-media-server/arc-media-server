# Guide friends from an invite to watching on the web

The invite opens with the friend’s profile name, the Arc server’s display name and its
address. After choosing a password and accepting, the friend gets a **Watch here** button
that opens Home in their own session. The browser removes the invite token from the URL
after successful redemption. Used, expired and replaced links explain how to sign in
or get a new invite. Temporary lookup failures offer Retry.

The existing invite lookup adds `server_name` for a valid token and sends `Cache-Control:
no-store`. The lookup includes the server identity shown to users and does not expose
the host’s account details. Redemption rechecks the same token and expiry when saving
the password. Consuming a valid link and revoking the friend’s previous sessions share
one transaction. No migration or new log events.

The isolated Chromium journey uses Android phone emulation. It covers a link replaced
while open, signup with a fresh link, Home and restricted library access, and reuse of
the consumed link. The store test covers expired and replaced tokens and prior session
revocation.
