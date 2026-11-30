package api

import (
	"context"
	"log/slog"
	"strings"

	"ams/internal/importer"
	"ams/internal/store"
)

// Four independent limits keep unmatched entries from pushing proposed changes
// out of the same preview capture.
const syncPreviewLogLimit = 100

type importSyncTrace struct {
	log      *slog.Logger
	provider string
	seen     map[string]int
}

func newImportSyncTrace(log *slog.Logger, provider string) *importSyncTrace {
	return &importSyncTrace{
		log:      log.With("provider", provider, "preview_id", store.NewID()),
		provider: provider,
		seen:     make(map[string]int, 4),
	}
}

func (t *importSyncTrace) include(category string) bool {
	t.seen[category]++
	return t.seen[category] <= syncPreviewLogLimit
}

func (t *importSyncTrace) change(ctx context.Context, profile string, pair importer.SyncPair, toArc bool) {
	target, played := t.provider, pair.Arc.Played
	if toArc {
		target, played = "arc", pair.Remote.Played
	}
	if !t.include("change_" + target) {
		return
	}
	t.log.DebugContext(ctx, "watch sync preview change",
		"profile_id", profile, "target", target, "match", "unique", "watched", played,
		"title", syncLogTitle(pair.Arc.Title), "series", syncLogTitle(pair.Arc.Series),
		"source_title", syncLogTitle(pair.Remote.Title), "edition", syncLogTitle(pair.Arc.Edition))
}

func (t *importSyncTrace) unmatched(ctx context.Context, profile, side, title, series, edition, reason string) {
	if !t.include("unmatched_" + side) {
		return
	}
	t.log.DebugContext(ctx, "watch sync preview unmatched",
		"profile_id", profile, "side", side, "reason", reason,
		"title", syncLogTitle(title), "series", syncLogTitle(series), "edition", syncLogTitle(edition))
}

func (t *importSyncTrace) finish(ctx context.Context) {
	for category, count := range t.seen {
		if count > syncPreviewLogLimit {
			t.log.DebugContext(ctx, "watch sync preview detail capped", "category", category, "omitted", count-syncPreviewLogLimit)
		}
	}
}

// Catalog names can be manually entered. Bound their size and leave URL-like
// values out of diagnostics.
func syncLogTitle(title string) string {
	if strings.Contains(title, "://") {
		return "[location removed]"
	}
	title = strings.Join(strings.Fields(title), " ")
	for offset := range title {
		if offset >= 200 {
			return title[:offset] + "…"
		}
	}
	return title
}
