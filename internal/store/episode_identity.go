package store

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// EpisodeIdentity snapshots keys and file ownership before a provider response replaces orders.
type EpisodeIdentity struct {
	MatchKey  string
	OwnsFiles bool
}

func (s *Store) EpisodeIdentities(ctx context.Context, seriesID string) (map[string]EpisodeIdentity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,i.match_key,EXISTS(SELECT 1 FROM item_files f WHERE f.item_id=i.id)
 FROM items i WHERE i.parent_id=? AND i.kind='episode'`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]EpisodeIdentity{}
	for rows.Next() {
		var id string
		var identity EpisodeIdentity
		if err := rows.Scan(&id, &identity.MatchKey, &identity.OwnsFiles); err != nil {
			return nil, err
		}
		result[id] = identity
	}
	return result, rows.Err()
}

// EpisodeAliases are alternate-order identities verified against the corresponding
// aired provider IDs. They do not describe where the episode is placed in Arc.
type EpisodeAliases struct {
	TMDB []int64
	TVDB []int64
}

func encodeEpisodeAliases(aliases EpisodeAliases) (string, error) {
	if len(aliases.TMDB)+len(aliases.TVDB) == 0 {
		return "", nil
	}
	ids := make([]string, 0, len(aliases.TMDB)+len(aliases.TVDB))
	for _, id := range aliases.TMDB {
		ids = append(ids, "tmdb:"+strconv.FormatInt(id, 10))
	}
	for _, id := range aliases.TVDB {
		ids = append(ids, "tvdb:"+strconv.FormatInt(id, 10))
	}
	data, err := json.Marshal(ids)
	return string(data), err
}

func decodeEpisodeAliases(data string, out *EpisodeAliases) error {
	var ids []string
	if err := json.Unmarshal([]byte(data), &ids); err != nil {
		return err
	}
	for _, raw := range ids {
		provider, id, _ := strings.Cut(raw, ":")
		number, err := strconv.ParseInt(id, 10, 64)
		if err != nil || number <= 0 {
			continue
		}
		switch provider {
		case "tmdb":
			out.TMDB = append(out.TMDB, number)
		case "tvdb":
			out.TVDB = append(out.TVDB, number)
		}
	}
	return nil
}
