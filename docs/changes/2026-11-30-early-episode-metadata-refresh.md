# Retry incomplete episode metadata sooner

Scheduled metadata refresh now makes one early check for an eligible episode with a placeholder
title such as TBA or TBD, or a title or synopsis that TMDB or TheTVDB supplied through a known
language fallback. The episode must be on disk or due to air. The check becomes due about
24 hours after the show's last metadata refresh and follows the existing maintenance and
playback rules.

If the early check leaves the same field incomplete, that field returns to the show's ordinary
refresh cadence. A newly flagged episode can get its own early check. A real title or requested
translation clears the flag. Arc keeps manually locked fields and uses the existing episode
identities and file ordering. The upgrade also recognises existing explicit placeholder titles.

The existing maintenance activity and refresh logs cover these checks. Language signals come
from the providers' fallback responses. Isolated fixtures cover both providers, the maintenance
window, the 24-hour check and weekly backoff. Eligibility and field locks were checked on
SQLite and PostgreSQL.
