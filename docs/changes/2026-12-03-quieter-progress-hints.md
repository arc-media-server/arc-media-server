# Progress reports refresh other screens only when something changed

## What changed

While anything played, every progress report (every 10 seconds) told all of that profile's
devices "your profile changed". Kodi's Home and Recommended, and the web app's open screens,
reloaded all their rows each time. That included the playing device's own Home behind the player.

Now a progress report sends that hint only when lists of titles would show the title differently:

- a new viewing starts (it moves to the front of Continue Watching);
- the resume point appears (after the first minute) or is cleared;
- it becomes watched;
- the player stops (its final resume point).

A report that only moves the resume point along sends nothing. Other screens' progress bars catch up
when playback stops.

## Decisions

- **The rule is decided where progress is saved** (`store.ReportProgressAt` reports `shown`), from
  the row before and after, so it can't drift from what Continue Watching and the watched badges read.
- **A report 60 seconds or more after the title's last one counts as a new viewing.** Players
  report every 10 seconds, so this only happens when playback starts again later.
- **Pausing sends nothing.** Stopping does. Plex likewise refreshes other clients' hubs on state
  changes, not on every timeline report. Sending one on pause is easy to add if wanted.
- Other personal changes (watched, watchlist, ratings, resume edits) still send their hint on every
  change, as before.

## Checks

- `go vet ./...`.
- `go test ./internal/... ./cmd/...`: everything passes except the four `internal/transcode` tests
  that need Arc's own FFmpeg build (`tonemapx`, `dovi_rpu`); this change doesn't touch them.
- New tests:
  - `TestReportProgressShownOnlyWhenListsChange` (store): new viewing, resume point appearing,
    watched, and a later viewing count; playing on doesn't.
  - `TestProgressReportsHintOnlyWhatChanged` (API): through the handler and the request boundary,
    one hint for start, resume point and stop; none for playing on or pausing.
- Not tried: the apps on real devices. The apps need no change: they refetch on the hints they get.

## Logging

Nothing new: hints aren't logged (`docs/EVENTS-API.md`).
