# Make friend invites easier to share

Open **Settings → Access & devices → Invite a friend** to use the existing friend form.
Before copying the invite, review the library names, no library access, or all libraries
including future additions. The confirmation also works for replacement links. With
one library, an owner can share just that library without granting access to future ones.

Arc uses a configured Public server URL first, then the outside address shown in Remote
access, then the address open in the browser. The invite flags private-network addresses
and links to Access & devices. When the invite uses the outside address, **Check address**
runs the existing Remote access check. It tests an Arc health response from the server’s
network, so check from your friend’s network before sharing if reachability is uncertain.
The check is optional to support split DNS and networks that cannot reach their own public IP
from inside. A failed check leaves the link available to copy.

The web confirmation keeps the one-time link on the server that issued it. Password setup,
expiry and library authorization use the existing flow. No new API, persisted data or logs.

The isolated browser test exercises the Access & devices entry, restricted library
selection, public URL and browser fallback, discovered outside address and retry after
a failed check. The external reachability check is simulated.
