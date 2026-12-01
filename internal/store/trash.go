package store

import "context"

// TrashTitleSample supplies a bounded Activity summary, using the exact deletion predicate.
func (s *Store) TrashTitleSample(ctx context.Context, libraryID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT title FROM items WHERE id IN (`+goneItemsSQL+`) ORDER BY title LIMIT 5`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	titles := []string{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, err
		}
		titles = append(titles, title)
	}
	return titles, rows.Err()
}

// PresentLibraryFiles supplies lightweight filesystem anchors for conservative automatic
// cleanup. Unlinked files count too; metadata matching is independent of root availability.
func (s *Store) PresentLibraryFiles(ctx context.Context, libraryID int64) ([]MediaFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, path, size FROM media_files WHERE library_id = ? AND missing_since IS NULL`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []MediaFile{}
	for rows.Next() {
		var f MediaFile
		if err := rows.Scan(&f.ID, &f.Path, &f.Size); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// SeenLibraryFiles supplies this scan's indexed presence proof, excluding old unvisited paths.
func (s *Store) SeenLibraryFiles(ctx context.Context, libraryID, seenAt int64) ([]MediaFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,path,size FROM media_files WHERE library_id=? AND last_seen_at=? AND missing_since IS NULL`, libraryID, seenAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []MediaFile{}
	for rows.Next() {
		var f MediaFile
		if err := rows.Scan(&f.ID, &f.Path, &f.Size); err != nil {
			return nil, err
		}
		result = append(result, f)
	}
	return result, rows.Err()
}

// cataloguedSQL still requires a linked file. Provider-only episodes or shows
// that have never had a file do not belong in a library's trash.
const cataloguedSQL = `(EXISTS (
	SELECT 1 FROM item_files f WHERE f.item_id = items.id)
	OR (items.kind = 'series' AND EXISTS (
		SELECT 1 FROM items c JOIN item_files f ON f.item_id = c.id
		WHERE c.parent_id = items.id)))`

// UnavailableItems reports fully missing titles from a bounded page of
// already access-checked catalog items, or the title being opened.
func (s *Store) UnavailableItems(ctx context.Context, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM items WHERE id IN (`+placeholders(len(ids))+`)
		AND `+cataloguedSQL+` AND NOT `+playableSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	unavailable := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		unavailable[id] = true
	}
	return unavailable, rows.Err()
}
