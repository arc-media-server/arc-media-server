# Show title-level details in watch sync preview logs

A manual Plex or Jellyfin preview now logs proposed watched and unwatched changes when Detailed
logging is enabled. Each entry shows the title, destination and proposed flag. Arc reports which
titles lack a unique counterpart and whether their provider IDs are missing, incompatible with any
counterpart, or ambiguous.

A preview ID groups the rows. Diagnostics cap the output at 100 proposed changes per destination
and 100 unmatched titles per side, with an omission count. The preview remains read-only and
scheduled sync checks continue to log summaries. The logs include library title names with
URL-like names removed. Connection details never enter these records.

Fixture coverage checks that an explicit preview logs a unique match without writing any watched
state, a scheduled preview keeps the titles private, and unmatched reasons agree with the existing
matching rules.
