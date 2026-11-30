# Keep watched status in sync with Plex and Jellyfin

Settings → Libraries & metadata → Import and sync offers a read-only preview beside the existing one-time import.
Sign in using Plex's approval page or a Jellyfin administrator account, then link each source
account to its own existing Arc household profile. Plex sync supports the owned server's primary
account. Jellyfin supports multiple account mappings. Each provider can have one saved connection.

Preview and enable are separate actions. New, unambiguous title matches combine watched flags
from both sides. After Arc records agreement, it carries a watched or unwatched change to the other
server. The server checks about every five minutes and offers Sync now, Pause and Disconnect.
Pausing retains the baseline and disconnecting removes the saved token and baseline. The source
password is used only to sign in. Restoring a database through Arc’s SQLite or PostgreSQL recovery tools pauses restored
connections and clears their old baselines, so they need a new preview before writing to another server.

Arc matches direct TMDB, TheTVDB and IMDb IDs, checks movie edition labels and skips ambiguous
matches. Arc reports the number of titles without a unique counterpart. Episode numbers can vary
across orderings, so episodes require their own provider IDs. Jellyfin titles have no Plex-style
edition label in this integration. Arc skips changes that would affect a saved destination resume
point and defers changes during active Arc playback. Sync changes the watched flag in Arc while
preserving its resume, ratings, lists and history. The source server's watched action can update
its own play count and dates. Use one-time import for the other data it supports.

Plex can sync Plex viewing through its account. Arc's setting sits alongside the importer
because this connects independent self-hosted servers and profiles. Arc uses the existing
sign-in and matching metadata, keeps the connection server-side and uses the selected server's own
played/unplayed actions. No extra service is required.

Per-check counts and successful outcomes are logged at debug. The first failure and changed
failure reasons are logged with the provider and a generic reason. Activity and source credentials,
URLs, request bodies and title names are excluded from sync logs.

Validated with isolated Arc data and HTTP fixtures for Plex and Jellyfin. The Plex reconciliation
test also passed against a disposable PostgreSQL 17 database. Browser coverage checks the preview,
enabling, restarting Arc, outbound unwatch, pausing and disconnecting. Desktop and phone captures
show the read-only preview. Checks used fixtures, with no real Plex or Jellyfin deployment,
physical device or production library.
