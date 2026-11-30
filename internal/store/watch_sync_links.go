package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

// WatchSyncLink's connection holds an external credential. The API publishes a
// separate view of the record so this field stays server-side.
type WatchSyncLink struct {
	ID, Provider, Connection, Profiles, Summary string
	Enabled                                     bool
}

func (s *Store) WatchSyncLinks(ctx context.Context) ([]WatchSyncLink, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, provider, connection, profiles, enabled, summary FROM watch_sync_links ORDER BY provider`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []WatchSyncLink
	for rows.Next() {
		var link WatchSyncLink
		if err := rows.Scan(&link.ID, &link.Provider, &link.Connection, &link.Profiles, &link.Enabled, &link.Summary); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

func (s *Store) CreateWatchSyncLink(ctx context.Context, link WatchSyncLink) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO watch_sync_links (id, provider, connection, profiles)
		VALUES (?, ?, ?, ?) ON CONFLICT (provider) DO NOTHING`, link.ID, link.Provider, link.Connection, link.Profiles)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) EnableWatchSyncLink(ctx context.Context, id string, enabled bool) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE watch_sync_links SET enabled = ? WHERE id = ?`, boolInt(enabled), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) DeleteWatchSyncLink(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM watch_sync_links WHERE id = ?`, id)
	return err
}

func (s *Store) SaveWatchSyncSummary(ctx context.Context, id, summary string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_sync_links SET summary = ? WHERE id = ?`, summary, id)
	return err
}

type WatchSyncBaseline struct {
	Identity string
	Played   bool
}

func (s *Store) WatchSyncBaselines(ctx context.Context, link, profile string) (map[string]WatchSyncBaseline, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id, identity, played FROM watch_sync_baselines WHERE link_id = ? AND profile_id = ?`, link, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]WatchSyncBaseline{}
	for rows.Next() {
		var id string
		var b WatchSyncBaseline
		if err := rows.Scan(&id, &b.Identity, &b.Played); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

func (s *Store) SaveWatchSyncBaselines(ctx context.Context, link, profile string, changes map[string]WatchSyncBaseline) error {
	if len(changes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, b := range changes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO watch_sync_baselines (link_id, profile_id, item_id, identity, played)
			SELECT ?, ?, id, ?, ? FROM items WHERE id = ?
			ON CONFLICT (link_id, profile_id, item_id) DO UPDATE SET identity = excluded.identity, played = excluded.played`,
			link, profile, b.Identity, boolInt(b.Played), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type WatchSyncItem struct {
	ID       string
	Title    string
	Series   string
	Ref      ImportRef
	Aliases  EpisodeAliases
	Edition  string
	Played   bool
	Position int64
}

const watchSyncColumns = `items.id, items.kind, COALESCE(items.tmdb_id, 0),
	COALESCE(items.tvdb_id, 0), COALESCE(items.imdb_id, ''), COALESCE(items.movie_edition, ''),
	COALESCE(d.played, 0), COALESCE(d.position_ms, 0), items.episode_sync_aliases`

const watchSyncFrom = ` FROM items JOIN libraries l ON l.id = items.library_id
	LEFT JOIN user_item_data d ON d.item_id = items.id AND d.user_id = ?
	WHERE items.kind IN ('movie', 'episode') AND l.videos = 0 AND ` + playableSQL

func scanWatchSyncItem(row interface{ Scan(...any) error }, it *WatchSyncItem, details bool) error {
	var aliases string
	fields := []any{&it.ID, &it.Ref.Kind, &it.Ref.TMDB, &it.Ref.TVDB, &it.Ref.IMDB, &it.Edition, &it.Played, &it.Position, &aliases}
	if details {
		fields = append(fields, &it.Title, &it.Series)
	}
	if err := row.Scan(fields...); err != nil {
		return err
	}
	if it.Ref.Kind == "episode" && aliases != "" {
		return decodeEpisodeAliases(aliases, &it.Aliases)
	}
	return nil
}

func (s *Store) WatchSyncCatalog(ctx context.Context, profile string, access Access, details bool) ([]WatchSyncItem, error) {
	columns := watchSyncColumns
	if details {
		columns += `, items.title, COALESCE((SELECT p.title FROM items p WHERE p.id = items.parent_id), '')`
	}
	q, args := access.Where("items", "SELECT "+columns+watchSyncFrom, []any{profile})
	if details {
		q += " ORDER BY items.id"
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchSyncItem
	for rows.Next() {
		var it WatchSyncItem
		if err := scanWatchSyncItem(rows, &it, details); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// RecheckWatchSyncItem verifies the watched state, identity and current access in
// the write transaction before changing only the flag. This preserves resume,
// play count, dates, ratings, history and watchlist.
func (s *Store) RecheckWatchSyncItem(ctx context.Context, profile string, access Access, before WatchSyncItem, apply bool) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	q, args := access.Where("items", "SELECT "+watchSyncColumns+watchSyncFrom+` AND items.id = ?`, []any{profile, before.ID})
	if s.postgres {
		q += " FOR UPDATE OF items"
	}
	var cur WatchSyncItem
	if err := scanWatchSyncItem(tx.QueryRowContext(ctx, q, args...), &cur, false); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if cur.Ref != before.Ref || cur.Edition != before.Edition || cur.Played != before.Played || cur.Position != before.Position ||
		!slices.Equal(cur.Aliases.TMDB, before.Aliases.TMDB) || !slices.Equal(cur.Aliases.TVDB, before.Aliases.TVDB) {
		return false, nil
	}
	if apply {
		// The predicate also guards against concurrent changes in PostgreSQL.
		res, err := tx.ExecContext(ctx, `INSERT INTO user_item_data (user_id, item_id, played)
			VALUES (?, ?, ?) ON CONFLICT (user_id, item_id) DO UPDATE SET played = excluded.played
			WHERE user_item_data.played = ? AND user_item_data.position_ms = 0`,
			profile, cur.ID, boolInt(!cur.Played), boolInt(cur.Played))
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return false, err
		}
	}
	return true, tx.Commit()
}

const pauseRestoredWatchSync = `UPDATE watch_sync_links SET enabled = 0, summary = ''`
const clearRestoredWatchSync = `DELETE FROM watch_sync_baselines`

// A restored Arc database may predate changes on the other server. Require
// another read-only preview before making any outbound changes from that copy.
func (s *Store) resetRestoredWatchSync(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, pauseRestoredWatchSync); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, clearRestoredWatchSync); err != nil {
		return err
	}
	return tx.Commit()
}
