# Season pages on the web

A show's page no longer lists its episodes. Under the show's details it has a Seasons row: one
poster card per season of the order being viewed, with the season's name, how many episodes are
available ("8 episodes", or "6 of 8 episodes" when some are missing), its unwatched count and a
tick once it's all watched. Episodes the order doesn't place get a "Not in This Order" card, so
nothing disappears.

A card opens the season's own page at `/series/:id/season/:n` (`/series/:id/season/unplaced` for
the unplaced files). It has the season's poster over the show's background, the show's name
(a link back), the season's name, year, episode count and rating, Play (the season's next episode),
Playback options, Shuffle and Watched for the season, the season's overview, then a bar of the
show's seasons to move between them and the season's episodes, with the same rows, menus and
details as before. The season page gives room for a season's own overview and artwork.

Links that pointed at a show for an episode now open the episode's season: Recently Added season
cards, episode cards (Continue Watching, On Deck and the like), the dashboard's now playing and
history, and playlists. A season the order no longer has (after changing the order) returns to
the show's page.

## Decisions

- Matches Plex: a show's page shows season posters and a season's page lists its episodes.
- A show with one season still shows its one season card. Plex's default for single-season shows
  skips the season level; this is easy to change if the extra step feels wrong.
- The season bar on a season page replaces the page rather than adding to history, so Back goes
  to where the show was opened from, not through every season looked at.
- Editing seasons stays in the show's Edit dialog (Seasons tab), as before.

## Checks

- `npx tsc -b`, `npm run build`, `go vet ./...`, `go test ./...`.
- Browser journeys: the specs that relied on episodes being on the show's page now open the
  season page (episode details, fix match, alternate order and unplaced files, preplay, Recently
  Added navigation, season labels, series file details). Full suite results are in the PR.
- `episode-details.spec.ts` "metadata ordering … on phone" fails on main too (the Edit dialog has
  four selects where it expects three); unrelated to this change.
- Screenshots from the shared screenshot library are in `2026-11-29-season-pages/`.

## Logging

None: this is web navigation over existing endpoints; no new server work or failure paths.
