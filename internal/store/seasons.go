package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// SeasonArt is what an aired season has for a poster: the provider's path and a poster file next
// to the media, which wins. Posters chosen by hand are kept per episode order
// (OrderingSeasonPosters).
type SeasonArt struct {
	Path  string
	Local string
}

// SetSeasonPosters replaces a show's provider season posters (season number -> TMDB path).
func (s *Store) SetSeasonPosters(ctx context.Context, seriesID string, posters map[int]string) error {
	return s.setSeasonArt(ctx, seriesID, "poster_path", posters)
}

// SetSeasonLocalPosters replaces the season poster files found in a show's folder.
func (s *Store) SetSeasonLocalPosters(ctx context.Context, seriesID string, files map[int]string) error {
	return s.setSeasonArt(ctx, seriesID, "local_poster", files)
}

func (s *Store) setSeasonArt(ctx context.Context, seriesID, col string, values map[int]string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT season_number, `+col+` FROM season_art WHERE series_id = ? AND `+col+` <> ''`, seriesID)
	if err != nil {
		return err
	}
	same, count, wanted := true, 0, 0
	for _, value := range values {
		if value != "" {
			wanted++
		}
	}
	for rows.Next() {
		var n int
		var value string
		if err := rows.Scan(&n, &value); err != nil {
			rows.Close()
			return err
		}
		count++
		if values[n] != value {
			same = false
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if same && count == wanted {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE season_art SET `+col+` = '' WHERE series_id = ?`, seriesID); err != nil {
		return err
	}
	for n, v := range values {
		if v == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO season_art (series_id, season_number, `+col+`) VALUES (?, ?, ?)
			ON CONFLICT (series_id, season_number) DO UPDATE SET `+col+` = excluded.`+col, seriesID, n, v); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM season_art WHERE series_id = ? AND poster_path = '' AND local_poster = ''`, seriesID); err != nil {
		return err
	}
	return tx.Commit()
}

// SeasonPosters returns a show's season posters by season number.
func (s *Store) SeasonPosters(ctx context.Context, seriesID string) (map[int]SeasonArt, error) {
	posters, err := s.SeasonPostersBySeries(ctx, []string{seriesID})
	return posters[seriesID], err
}

// SeasonPostersBySeries loads season artwork for the displayed series in one batch.
func (s *Store) SeasonPostersBySeries(ctx context.Context, seriesIDs []string) (map[string]map[int]SeasonArt, error) {
	out := make(map[string]map[int]SeasonArt, len(seriesIDs))
	for ids := range chunks(seriesIDs, 100) {
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
			out[id] = map[int]SeasonArt{}
		}
		rows, err := s.db.QueryContext(ctx, `SELECT series_id, season_number, poster_path, local_poster
			FROM season_art WHERE series_id IN (`+placeholders(len(ids))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var n int
			var a SeasonArt
			if err := rows.Scan(&id, &n, &a.Path, &a.Local); err != nil {
				rows.Close()
				return nil, err
			}
			out[id][n] = a
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RecentEpisodes selects recent shows before collecting their episodes. A large show cannot
// consume an episode sample and starve other cards; complete selected groups retain their counts.
func (s *Store) RecentEpisodes(ctx context.Context, libraryID int64, acc Access, limit int) ([]Item, error) {
	q, args := recentEpisodesQuery(libraryID, acc, limit)
	return s.queryItems(ctx, q, args...)
}

func recentEpisodesQuery(libraryID int64, acc Access, limit int) (string, []any) {
	// Rank one eligible episode per parent, using items_parent_added to stop early, rather than
	// window-sorting every episode in the library. Recheck visibility when expanding full groups.
	where := "library_id = ? AND kind = 'episode' AND " + playableSQL
	conditions, accessArgs := acc.Conds("items")
	if len(conditions) > 0 {
		where += " AND " + strings.Join(conditions, " AND ")
	}
	arrivalOrder := `COALESCE((SELECT sequence FROM item_arrivals WHERE item_id=items.id),0)`
	q := `WITH parents AS (SELECT DISTINCT parent_id FROM items WHERE library_id=? AND kind='episode'),
 latest AS MATERIALIZED (
 SELECT (SELECT items.id FROM items WHERE items.parent_id=p.parent_id AND ` + where + `
 AND items.added_at=(SELECT recent.added_at FROM items recent WHERE recent.parent_id=p.parent_id AND ` + strings.ReplaceAll(where, "items.", "recent.") + ` ORDER BY recent.added_at DESC LIMIT 1)
 ORDER BY ` + arrivalOrder + ` DESC,release_date DESC,id LIMIT 1) AS id FROM parents p
 ), selected AS (
 SELECT i.parent_id FROM latest l JOIN items i ON i.id=l.id LEFT JOIN item_arrivals a ON a.item_id=i.id
 ORDER BY i.added_at DESC,COALESCE(a.sequence,0) DESC,i.release_date DESC,i.id LIMIT ?
 ) SELECT ` + prefixCols("items.", itemCols) + ` FROM selected CROSS JOIN items WHERE items.parent_id=selected.parent_id AND ` + where + `
 ORDER BY added_at DESC,` + arrivalOrder + ` DESC,release_date DESC,id`
	args := []any{libraryID, libraryID}
	args = append(args, accessArgs...)
	args = append(args, libraryID)
	args = append(args, accessArgs...)
	args = append(args, limit, libraryID)
	args = append(args, accessArgs...)
	return q, args
}

// OrderingSeasonPosters returns the posters chosen by hand for episode orders' seasons (ordering id
// -> season number -> a provider path or an upload).
func (s *Store) OrderingSeasonPosters(ctx context.Context, orderingIDs []int64) (map[int64]map[int]string, error) {
	out := make(map[int64]map[int]string, len(orderingIDs))
	for ids := range chunks(orderingIDs, 100) {
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
			out[id] = map[int]string{}
		}
		rows, err := s.db.QueryContext(ctx, `SELECT ordering_id, season_number, chosen_path FROM ordering_season_art
			WHERE ordering_id IN (`+placeholders(len(ids))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var n int
			var path string
			if err := rows.Scan(&id, &n, &path); err != nil {
				rows.Close()
				return nil, err
			}
			out[id][n] = path
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SetOrderingSeasonChosen sets the poster chosen for a season of an episode order ("" to go back to
// automatic) and returns the one it replaces.
func (s *Store) SetOrderingSeasonChosen(ctx context.Context, orderingID int64, season int, path string) (old string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT chosen_path FROM ordering_season_art WHERE ordering_id = ? AND season_number = ?`, orderingID, season).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if path == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM ordering_season_art WHERE ordering_id = ? AND season_number = ?`, orderingID, season)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO ordering_season_art (ordering_id, season_number, chosen_path) VALUES (?, ?, ?)
			ON CONFLICT (ordering_id, season_number) DO UPDATE SET chosen_path = excluded.chosen_path`, orderingID, season, path)
	}
	if err != nil {
		return "", err
	}
	// Posters chosen before episode orders kept their own can be shared by both aired orders: an
	// upload still in use isn't the caller's to remove.
	if old != "" {
		var users int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ordering_season_art WHERE chosen_path = ?`, old).Scan(&users); err != nil {
			return "", err
		}
		if users > 0 {
			old = ""
		}
	}
	return old, tx.Commit()
}
