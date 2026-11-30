package store

import "context"

// EpisodeMetadataIssues identifies provider fields that may improve after an early retry.
type EpisodeMetadataIssues int

const (
	EpisodePlaceholderTitle EpisodeMetadataIssues = 1 << iota
	EpisodeTitleFallback
	EpisodeOverviewFallback
)

const episodeTitleIssues = EpisodePlaceholderTitle | EpisodeTitleFallback

// EpisodeMetadataCandidates returns eligible episodes and the unlocked issues that
// have yet to get an early retry. A known air date or a present file admits an episode.
func (s *Store) EpisodeMetadataCandidates(ctx context.Context, seriesID, today string) (map[string]EpisodeMetadataIssues, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, (episode_refresh_issues & ~episode_refresh_attempted)
		& ((CASE WHEN `+lockedSQL("title")+` THEN 0 ELSE CAST(? AS INTEGER) END) |
		   (CASE WHEN `+lockedSQL("overview")+` THEN 0 ELSE CAST(? AS INTEGER) END))
		FROM items WHERE parent_id = ? AND kind = 'episode' AND metadata_state = 'matched'
		AND episode_refresh_issues <> episode_refresh_attempted
		AND ((release_date <> '' AND release_date <= ?) OR EXISTS (
			SELECT 1 FROM item_files f JOIN media_files m ON m.id = f.file_id
			WHERE f.item_id = items.id AND m.missing_since IS NULL))`,
		episodeTitleIssues, EpisodeOverviewFallback, seriesID, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out map[string]EpisodeMetadataIssues
	for rows.Next() {
		var id string
		var issues EpisodeMetadataIssues
		if err := rows.Scan(&id, &issues); err != nil {
			return nil, err
		}
		if issues != 0 {
			if out == nil {
				out = make(map[string]EpisodeMetadataIssues)
			}
			out[id] = issues
		}
	}
	return out, rows.Err()
}

// UpdateEpisodeMetadata saves refresh state and aliases in the same write as provider metadata.
// An issue that disappears clears its retry bit, so a later recurrence can retry again.
func (s *Store) UpdateEpisodeMetadata(ctx context.Context, it *Item, issues, attempted EpisodeMetadataIssues, aliases EpisodeAliases) error {
	encoded, err := encodeEpisodeAliases(aliases)
	if err != nil {
		return err
	}
	return s.updateMetadata(ctx, it, `,
		episode_sync_aliases = ?,
		episode_refresh_issues = ?,
		episode_refresh_attempted = (episode_refresh_attempted |
			(CASE WHEN `+lockedSQL("title")+` THEN 0 ELSE CAST(? AS INTEGER) END) |
			(CASE WHEN `+lockedSQL("overview")+` THEN 0 ELSE CAST(? AS INTEGER) END)) & CAST(? AS INTEGER)`,
		encoded, issues, attempted&episodeTitleIssues, attempted&EpisodeOverviewFallback, issues)
}
