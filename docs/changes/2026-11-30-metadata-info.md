# Inspect a title’s metadata IDs

Admins can open **More → Metadata info** on a film, show or episode to check its stored TMDB,
TheTVDB and IMDb IDs. The panel includes the title and year or episode number so you can compare
the same item with another server. **Copy JSON** copies those fields. If clipboard access fails,
the dialog selects the JSON for manual copying.

Plex offers XML from Get Info. Arc uses a readable panel with JSON because the web API already
exposes these values. The source field shows the current configuration. For episodes it follows
the parent show’s effective file numbering order. Missing IDs stay empty in storage and appear as
**Not set** in the panel and `null` in the copy.

The dialog is read-only and uses existing API responses. The JSON contains only the fields in the
panel. Opening the dialog and copying JSON add no server logging. A clipboard failure surfaces
the manual copy field directly.

Go vet, Go tests, the production web build and browser test type checks passed. The new Chromium
journey passed for films, shows and episodes, including a regular profile, a narrow viewport and
both clipboard paths. The episode-details suite passed eight of nine journeys. The phone layout
assertion in the existing metadata-ordering journey expected three dropdowns and saw four on
both the feature branch and its base. All checks used local fixtures.
