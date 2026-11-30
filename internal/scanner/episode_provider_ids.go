package scanner

import (
	"slices"

	"ams/internal/metadata"
	"ams/internal/store"
)

// episodeOrderIDs groups distinct provider IDs only when the alternate record
// and a unique aired record describe the same episode. This is independent of
// the looser matches used to lay out alternative display orders.
type episodeOrderIDs struct {
	standard map[int64]int64
	aliases  map[int64][]int64
}

func airedEpisodeIDs(orderings []metadata.Ordering, provider string) episodeOrderIDs {
	type episodeSignature struct{ date, title string }
	signature := func(e *metadata.Episode) episodeSignature {
		if e.AirDate == "" || e.PlaceholderTitle || metadata.EpisodeTitlePlaceholder(e.Title) {
			return episodeSignature{}
		}
		return episodeSignature{e.AirDate, metadata.Normalize(e.Title)}
	}

	ids := episodeOrderIDs{map[int64]int64{}, map[int64][]int64{}}
	aired := map[episodeSignature]*metadata.Episode{}
	for _, order := range orderings {
		if order.Source != provider+"_aired" {
			continue
		}
		for _, entry := range order.Entries {
			e := entry.Episode
			ids.standard[e.ID] = e.ID
			if key := signature(e); key.title != "" {
				if previous, found := aired[key]; !found {
					aired[key] = e
				} else if previous != nil && previous.ID != e.ID {
					aired[key] = nil
				}
			}
		}
	}

	// A distinct ID must have its own unique title/date in every alternate
	// order where it appears. Different known lengths can mean a split or cut.
	proposed := map[int64]int64{}
	for _, order := range orderings {
		if order.Provider() != provider || order.Source == provider+"_aired" {
			continue
		}
		counts := map[episodeSignature]int{}
		for _, entry := range order.Entries {
			counts[signature(entry.Episode)]++
		}
		for _, entry := range order.Entries {
			e := entry.Episode
			if ids.standard[e.ID] != 0 {
				continue
			}
			key := signature(e)
			var id int64
			if a := aired[key]; a != nil && counts[key] == 1 &&
				(a.RuntimeMin == 0 || e.RuntimeMin == 0 || a.RuntimeMin == e.RuntimeMin) {
				id = a.ID
			}
			if previous, found := proposed[e.ID]; found && previous != id {
				id = 0
			}
			proposed[e.ID] = id
		}
	}
	for alias, id := range proposed {
		if id != 0 {
			ids.standard[alias] = id
			ids.aliases[id] = append(ids.aliases[id], alias)
		}
	}
	for _, aliases := range ids.aliases {
		slices.Sort(aliases)
	}
	return ids
}

func (ids episodeOrderIDs) primary(id int64) int64 {
	if standard := ids.standard[id]; standard != 0 {
		return standard
	}
	return id
}

// episodeCrossReferences picks a single aired ID per episode. A whole episode
// may have several placements, but conflicting aired identities are ambiguous.
func episodeCrossReferences(mapping map[int64]int64, canonIDs, otherIDs episodeOrderIDs) map[int64]int64 {
	// An aired ID and its aliases must all point to the same episode.
	owners := map[int64]int64{}
	for other, canon := range mapping {
		standard := otherIDs.standard[other]
		if standard == 0 {
			continue
		}
		key := canonIDs.primary(canon)
		if previous, exists := owners[standard]; exists && previous != key {
			key = 0
		}
		owners[standard] = key
	}

	out := map[int64]int64{}
	for standard, key := range owners {
		if key == 0 {
			continue
		}
		if previous, exists := out[key]; exists && previous != standard {
			standard = 0
		}
		out[key] = standard
	}
	return out
}

func assignEpisodeIDs(ep *store.Item, canon string, id, crossID int64, canonIDs, otherIDs episodeOrderIDs) store.EpisodeAliases {
	if canon == "tvdb" {
		ep.TVDBID, ep.TMDBID = id, crossID
		return store.EpisodeAliases{TVDB: canonIDs.aliases[id], TMDB: otherIDs.aliases[crossID]}
	}
	ep.TMDBID, ep.TVDBID = id, crossID
	return store.EpisodeAliases{TMDB: canonIDs.aliases[id], TVDB: otherIDs.aliases[crossID]}
}
