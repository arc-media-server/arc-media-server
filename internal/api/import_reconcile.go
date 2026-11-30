package api

import (
	"context"
	"encoding/json"
	"errors"

	"ams/internal/events"
	"ams/internal/importer"
	"ams/internal/store"
)

func (s *Server) reconcileImportSync(ctx context.Context, link store.WatchSyncLink, trace *importSyncTrace) (importSyncSummary, error) {
	report := importSyncSummary{Preview: !link.Enabled}
	var conn importer.SyncConnection
	var profiles []importSyncProfile
	if err := json.Unmarshal([]byte(link.Connection), &conn); err != nil {
		return report, err
	}
	if err := json.Unmarshal([]byte(link.Profiles), &profiles); err != nil {
		return report, err
	}
	source := importer.OpenSyncSource(importSyncClient, link.Provider, conn)
	actual, err := source.SyncServerID(ctx)
	if err != nil || actual == "" || actual != conn.ServerID {
		return report, errSyncSource
	}
	var missingProfile bool
	for _, mapping := range profiles {
		u, err := s.store.GetUser(ctx, mapping.ProfileID)
		if err != nil {
			return report, err
		}
		if u == nil || u.IsFriend {
			missingProfile = true
			continue
		}
		if err := s.reconcileSyncProfile(ctx, source, link.ID, mapping.AccountID, u, &report, trace); err != nil {
			return report, err
		}
	}
	if missingProfile {
		return report, errSyncProfile
	}
	return report, nil
}

func (s *Server) reconcileSyncProfile(ctx context.Context, source importer.SyncSource, linkID, remoteUser string, user *store.User, report *importSyncSummary, trace *importSyncTrace) error {
	remote, err := source.SyncTitles(ctx, remoteUser)
	if err != nil {
		return errSyncSource
	}
	seen := make(map[string]bool, len(remote))
	for _, title := range remote {
		if title.ID == "" || seen[title.ID] {
			return errSyncSource
		}
		seen[title.ID] = true
	}
	local, err := s.store.WatchSyncCatalog(ctx, user.ID, userAccess(user), trace != nil)
	if err != nil {
		return err
	}
	baseline, err := s.store.WatchSyncBaselines(ctx, linkID, user.ID)
	if err != nil {
		return err
	}
	var unmatched func(bool, int, string)
	if trace != nil {
		unmatched = func(fromArc bool, index int, reason string) {
			if fromArc {
				it := local[index]
				trace.unmatched(ctx, user.ID, "arc", it.Title, it.Series, it.Edition, reason)
			} else {
				it := remote[index]
				trace.unmatched(ctx, user.ID, trace.provider, it.Title, "", it.Edition, reason)
			}
		}
	}
	pairs := importer.MatchSyncTitles(local, remote, unmatched)
	report.Matched += len(pairs)
	report.UnmatchedArc += len(local) - len(pairs)
	report.UnmatchedRemote += len(remote) - len(pairs)
	changes := make(map[string]store.WatchSyncBaseline)
	flush := func() error {
		if err := s.store.SaveWatchSyncBaselines(ctx, linkID, user.ID, changes); err != nil {
			return err
		}
		clear(changes)
		return nil
	}
	for _, pair := range pairs {
		if err := ctx.Err(); err != nil {
			return err
		}
		identity := pair.Identity()
		prior := baseline[pair.Arc.ID]
		if pair.Arc.Played == pair.Remote.Played {
			if next := (store.WatchSyncBaseline{Identity: identity, Played: pair.Arc.Played}); !report.Preview && next != prior {
				changes[pair.Arc.ID] = next
				if len(changes) == 200 {
					if err := flush(); err != nil {
						return err
					}
				}
			}
			continue
		}
		// First match brings watched flags from both libraries together. After that,
		// disagreement means one side changed since the last shared flag.
		toArc := pair.Remote.Played
		if pair.MatchesPreviousIdentity(prior.Identity, identity) {
			toArc = pair.Remote.Played != prior.Played
		}
		if (toArc && pair.Arc.Position > 0) || (!toArc && pair.Remote.Resume > 0) || s.syncItemPlaying(user.ID, pair.Arc.ID) {
			report.Protected++
			continue
		}
		if trace != nil {
			trace.change(ctx, user.ID, pair, toArc)
		}
		if !report.Preview {
			applied, err := s.applySyncPair(ctx, source, remoteUser, user.ID, pair, toArc)
			if err != nil && !errors.Is(err, errSyncSource) {
				return err
			}
			if !applied {
				report.Retry++
				continue
			}
			// Save each applied change even if the next upstream request fails.
			// A retry after a crash also learns any new agreement from the catalog.
			played := pair.Arc.Played
			if toArc {
				played = pair.Remote.Played
			}
			if err := s.store.SaveWatchSyncBaselines(ctx, linkID, user.ID, map[string]store.WatchSyncBaseline{
				pair.Arc.ID: {Identity: identity, Played: played},
			}); err != nil {
				return err
			}
		}
		if toArc {
			report.ToArc++
		} else {
			report.ToRemote++
		}
	}
	return flush()
}

func (s *Server) syncItemPlaying(profile, item string) bool {
	for _, p := range s.playing.list() {
		if p.userID == profile && p.itemID == item {
			return true
		}
	}
	return false
}

func (s *Server) applySyncPair(ctx context.Context, source importer.SyncSource, remoteUser, profile string, pair importer.SyncPair, toArc bool) (bool, error) {
	now, err := source.SyncTitle(ctx, remoteUser, pair.Remote.ID)
	if err != nil {
		return false, errSyncSource
	}
	if !importer.SyncSameTitle(now, pair.Remote) || now.Played != pair.Remote.Played || now.Resume != pair.Remote.Resume || s.syncItemPlaying(profile, pair.Arc.ID) {
		return false, nil
	}
	// Access can change during a sync or when a profile is edited in another tab.
	u, err := s.store.GetUser(ctx, profile)
	if err != nil || u == nil || u.IsFriend {
		return false, err
	}
	ok, err := s.store.RecheckWatchSyncItem(ctx, profile, userAccess(u), pair.Arc, toArc)
	if err != nil || !ok {
		return ok, err
	}
	if toArc {
		s.events.Publish(events.Event{Topic: "profile", UserID: profile})
		return true, nil
	}
	if err := source.SetSyncPlayed(ctx, remoteUser, now.ID, pair.Arc.Played); err != nil {
		return false, errSyncSource
	}
	after, err := source.SyncTitle(ctx, remoteUser, now.ID)
	return err == nil && importer.SyncSameTitle(after, now) && after.Played == pair.Arc.Played, nil
}
