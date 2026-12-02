# Season posters follow the episode order

## What changed

A season's poster is now simply "the poster of this season, in the order the show is shown in",
everywhere: the show's page, Edit → Seasons, Continue Watching and Up Next cards set to season
posters, and Recently Added's season cards.

- **Every order has posters.** Before, season posters existed only in the aired orders. A show
  shown in a DVD, absolute, episode-group or custom order had no season posters on its page or
  in Edit → Seasons. Its Home and Recently Added cards fell back to the show's poster, and
  there was no way to set them.
- **Automatic posters in other orders.** A season shows the TMDB (or folder) poster of the aired
  season most of its episodes come from. For example, DVD season 2 shows aired season 2's poster,
  and an anime's third cour shows the aired season it belongs to, not aired season 3.
- **Choosing a poster.** Edit → Seasons now has one grid: the seasons of the order you're viewing,
  each with its name, summary and poster. The separate "Season posters (aired seasons)" panel is
  gone. A poster chosen or uploaded there belongs to that order's season, and "Automatic" goes
  back to the automatic one.

## How it's stored

- `season_art` now holds only what Arc fills in itself, by aired season: TMDB's season poster
  and a `season01-poster.jpg` from the show's folder.
- Posters chosen by hand are in one new table, `ordering_season_art` (order, season → poster).
  This covers the aired orders too, and the old `season_art.chosen_path` column is removed.
- The upgrade moves posters already chosen to the show's aired orders, where they applied. For a
  show without an aired order, they move to each of its orders. An upload both aired orders now
  share is only deleted when the last of them stops using it.
- The automatic poster isn't copied into every order. It's worked out when a season is shown, so
  it can't go stale when an order or TMDB changes.

## Decisions

- **Each order keeps its own chosen posters.** That includes TMDB's and TheTVDB's aired orders,
  which used to share choices. Seasons are numbered differently between orders, so a choice
  can't safely carry across. The alternative was tying choices to aired season numbers and
  mapping them through. That's what made other orders posterless, and it couldn't express "this
  cour has this poster".
- **The automatic poster is the aired season most of the season's episodes come from.** On a
  tie, the earlier season wins and specials come last. The alternative was the show's poster,
  which is what Home showed before and what the owner reported as messy.
- **Plex** shows a poster for each season it displays, and that season's Edit changes it. This
  matches that: the season you see is the season you edit.

## API

- `GET /api/series/{id}/season-art` lists the seasons of the display order (or `?ordering=`), not
  always the aired ones. The response fields are unchanged.
- `GET/PUT/POST /api/series/{id}/seasons/{n}/artwork` take `?ordering=` (the display order by
  default). For a season outside an aired order, the TMDB choices are the posters of the aired
  seasons its episodes come from.
- A chosen poster's link is `/api/series/{id}/seasons/{n}/image?ordering=<id>&v=…`. Apps use the
  `poster` and `images.season_primary` links as given, so they need no change. No contract lines
  were removed.

## Checks

- `go vet ./...`, `gofmt`.
- `go test ./...`: everything passes except four `internal/transcode` tests. Those need Arc's
  own FFmpeg build (`tonemapx`, `dovi_rpu`, which this container's FFmpeg 6.1 lacks); this
  change doesn't touch video conversion.
- New tests:
  - `TestSeasonPostersFollowTheEpisodeOrder`: automatic DVD posters; a choice wins in its order
    only; Home's `season_primary`; back to automatic.
  - `TestOrderingSeasonArtUpgradeKeepsChosenPosters`: the upgrade moves choices to the aired
    orders and not to DVD; provider art is kept; a shared upload is only handed back by its last
    user.
- PostgreSQL 16 scratch cluster:
  - `^TestPostgres` in `internal/store` and `cmd/ams` pass, including the schema and upgrade
    checks for the new step.
  - The new season test and `TestSeriesDisplayOrdersMatchesSingleSeries` pass on the parity
    fixture.
- Web: `tsc -b`, `npm run test:i18n`, `npm run test:unit`, production build.
- Browser:
  - New journey: a show in Story Order, Edit → Seasons, upload a season poster, save. The show
    then uses it, and the aired order keeps its own. Screenshot:
    `2026-12-02-season-posters-per-order/`.
  - `recent-batches.spec.ts`, `ux.spec.ts` and `journeys.spec.ts` (results in the PR).
- Not tried: the apps on real devices. They show whatever poster link the server gives.

## Logging

Nothing new. Choosing a poster is an admin request whose failures are returned and logged by
the existing request handling. Working out automatic posters is a read with no failure mode
beyond the database errors already reported.
