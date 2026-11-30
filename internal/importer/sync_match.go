package importer

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"ams/internal/store"
)

type syncIdentity struct {
	Kind, Edition string
	IDs           map[string]string
}

func syncIdentityOf(ref store.ImportRef, edition string) syncIdentity {
	return syncIdentity{ref.Kind, strings.ToLower(strings.Join(strings.Fields(edition), " ")), SyncIdentifiers(ref)}
}

func SyncSameTitle(a, b SyncTitle) bool {
	return a.ID == b.ID && syncIdentityOf(a.Ref, a.Edition).matches(syncIdentityOf(b.Ref, b.Edition), store.EpisodeAliases{})
}

func (a syncIdentity) matches(b syncIdentity, aliases store.EpisodeAliases) bool {
	if a.Kind != b.Kind || a.Edition != b.Edition {
		return false
	}
	shared := false
	for provider, id := range a.IDs {
		if other, ok := b.IDs[provider]; ok {
			if id != other && !aliasesContain(aliases, provider, other) {
				return false
			}
			shared = true
		}
	}
	return shared
}

func aliasesContain(aliases store.EpisodeAliases, provider, id string) bool {
	var candidates []int64
	switch provider {
	case "tmdb":
		candidates = aliases.TMDB
	case "tvdb":
		candidates = aliases.TVDB
	}
	for _, alias := range candidates {
		if strconv.FormatInt(alias, 10) == id {
			return true
		}
	}
	return false
}

type SyncPair struct {
	Arc    store.WatchSyncItem
	Remote SyncTitle
}

func (p SyncPair) Identity() string {
	return p.identityWith(p.Arc.Ref)
}

func (p SyncPair) identityWith(ref store.ImportRef) string {
	encoded, _ := json.Marshal([]any{p.Remote.ID, syncIdentityOf(ref, p.Arc.Edition), syncIdentityOf(p.Remote.Ref, p.Remote.Edition)})
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

// MatchesPreviousIdentity also recognizes the old primary IDs after Arc
// promotes a verified aired record. That keeps an existing unwatch from
// being treated as a first sync.
func (p SyncPair) MatchesPreviousIdentity(previous, current string) bool {
	if previous == "" {
		return false
	}
	if previous == current {
		return true
	}
	if len(p.Arc.Aliases.TMDB)+len(p.Arc.Aliases.TVDB) == 0 {
		return false
	}
	ref := p.Arc.Ref
	tmdb := append([]int64{ref.TMDB}, p.Arc.Aliases.TMDB...)
	tvdb := append([]int64{ref.TVDB}, p.Arc.Aliases.TVDB...)
	for _, t := range tmdb {
		for _, v := range tvdb {
			ref.TMDB, ref.TVDB = t, v
			if p.identityWith(ref) == previous {
				return true
			}
		}
	}
	return false
}

// MatchSyncTitles only pairs unique identities in both directions. Editions,
// conflicting provider IDs and duplicates must not share a watched flag.
// The optional callback explains unmatched catalog entries for a preview.
func MatchSyncTitles(local []store.WatchSyncItem, remote []SyncTitle, unmatched func(fromArc bool, index int, reason string)) []SyncPair {
	type key struct{ kind, edition, provider, id string }
	index := map[key][]int{}
	localIDs := make([]syncIdentity, len(local))
	for i, it := range local {
		a := syncIdentityOf(it.Ref, it.Edition)
		localIDs[i] = a
		for provider, id := range a.IDs {
			k := key{a.Kind, a.Edition, provider, id}
			index[k] = append(index[k], i)
		}
		for provider, aliases := range map[string][]int64{"tmdb": it.Aliases.TMDB, "tvdb": it.Aliases.TVDB} {
			for _, alias := range aliases {
				k := key{a.Kind, a.Edition, provider, strconv.FormatInt(alias, 10)}
				index[k] = append(index[k], i)
			}
		}
	}
	counts := map[int]int{}
	matches := map[int]int{}
	var remoteReasons []string
	var matchedLocal []bool
	if unmatched != nil {
		remoteReasons = make([]string, len(remote))
		matchedLocal = make([]bool, len(local))
	}
	for ri, it := range remote {
		b := syncIdentityOf(it.Ref, it.Edition)
		candidates := map[int]bool{}
		for provider, id := range b.IDs {
			for _, li := range index[key{b.Kind, b.Edition, provider, id}] {
				if !candidates[li] && localIDs[li].matches(b, local[li].Aliases) {
					candidates[li] = true
					counts[li]++
				}
			}
		}
		if unmatched != nil {
			remoteReasons[ri] = syncMismatchReason(len(b.IDs), len(candidates))
		}
		if len(candidates) == 1 {
			for li := range candidates {
				matches[ri] = li
			}
		}
	}
	var pairs []SyncPair
	for ri, it := range remote {
		if li, ok := matches[ri]; ok && counts[li] == 1 {
			pairs = append(pairs, SyncPair{Arc: local[li], Remote: it})
			if unmatched != nil {
				matchedLocal[li] = true
			}
		} else if unmatched != nil {
			unmatched(false, ri, remoteReasons[ri])
		}
	}
	if unmatched != nil {
		for li, id := range localIDs {
			if !matchedLocal[li] {
				unmatched(true, li, syncMismatchReason(len(id.IDs), counts[li]))
			}
		}
	}
	return pairs
}

// A single candidate can still be ambiguous when that candidate matches
// more than one item on the opposing server.
func syncMismatchReason(ids, candidates int) string {
	switch {
	case ids == 0:
		return "missing_provider_id"
	case candidates == 0:
		return "no_compatible_match"
	default:
		return "ambiguous_match"
	}
}
