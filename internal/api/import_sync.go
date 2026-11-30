package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"ams/internal/importer"
	"ams/internal/store"
)

const importSyncInterval = 5 * time.Minute

var importSyncClient = importer.SyncClient(&http.Client{Timeout: 30 * time.Second})
var errSyncSource = errors.New("couldn't read or update watch state on the source server")
var errSyncProfile = errors.New("an Arc profile no longer exists")

type importSyncState struct {
	execution sync.Mutex // Excludes live database restore while a check is in progress.
	mu        sync.Mutex
	wake      chan struct{}
	pending   map[string]bool
	running   string
	cancel    context.CancelFunc
}

type importSyncProfile struct {
	AccountID string `json:"account_id"`
	Account   string `json:"account"`
	ProfileID string `json:"profile_id"`
	Profile   string `json:"profile"`
}

type importSyncSummary struct {
	At              int64  `json:"at"`
	Preview         bool   `json:"preview"`
	Matched         int    `json:"matched"`
	UnmatchedArc    int    `json:"unmatched_arc"`
	UnmatchedRemote int    `json:"unmatched_remote"`
	ToArc           int    `json:"to_arc"`
	ToRemote        int    `json:"to_remote"`
	Protected       int    `json:"protected"`
	Retry           int    `json:"retry"`
	Error           string `json:"error,omitempty"`
}

type importSyncView struct {
	ID       string              `json:"id"`
	Provider string              `json:"provider"`
	Profiles []importSyncProfile `json:"profiles"`
	Enabled  bool                `json:"enabled"`
	Running  bool                `json:"running"`
	Summary  *importSyncSummary  `json:"summary,omitempty"`
}

// listImportSync: GET /api/import-sync (admin) lists ongoing Plex and Jellyfin
// connections, their profile mappings and current or last sync outcome.
func (s *Server) listImportSync(w http.ResponseWriter, r *http.Request) {
	links, err := s.store.WatchSyncLinks(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	state := &s.importSync
	state.mu.Lock()
	defer state.mu.Unlock()
	out := make([]importSyncView, 0, len(links))
	for _, link := range links {
		v := importSyncView{ID: link.ID, Provider: link.Provider, Enabled: link.Enabled, Running: state.running == link.ID || state.pending[link.ID]}
		if err := json.Unmarshal([]byte(link.Profiles), &v.Profiles); err != nil {
			s.fail(w, err)
			return
		}
		if link.Summary != "" {
			v.Summary = &importSyncSummary{}
			if err := json.Unmarshal([]byte(link.Summary), v.Summary); err != nil {
				s.fail(w, err)
				return
			}
		}
		out = append(out, v)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// createImportSync: POST /api/imports/{id}/sync {"profiles":{"source-account":"arc-profile"}}
// saves an authenticated import connection and queues a read-only watched-status preview.
func (s *Server) createImportSync(w http.ResponseWriter, r *http.Request) {
	sess := s.importFromPath(w, r)
	if sess == nil {
		return
	}
	var body struct {
		Profiles map[string]string `json:"profiles"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body) != nil || len(body.Profiles) == 0 {
		writeError(w, http.StatusBadRequest, "match at least one account to an existing Arc profile")
		return
	}
	sess.mu.Lock()
	if !sess.syncMode || sess.stage != "choose_accounts" || sess.preparing {
		sess.mu.Unlock()
		writeError(w, http.StatusConflict, "connect to the source again")
		return
	}
	sess.preparing = true
	source, serverID, provider := sess.src, sess.syncServerID, sess.source
	accounts := append([]importer.Account(nil), sess.accounts...)
	sess.mu.Unlock()
	defer func() {
		sess.mu.Lock()
		sess.preparing = false
		sess.mu.Unlock()
	}()
	connSource, ok := source.(interface {
		SyncConnection() importer.SyncConnection
	})
	if !ok {
		writeError(w, http.StatusConflict, "this connection does not support ongoing sync")
		return
	}
	conn := connSource.SyncConnection()
	conn.ServerID = serverID
	ctx := r.Context()
	if _, err := importer.SyncAddress(conn.Base); err != nil || conn.ServerID == "" || conn.Token == "" {
		writeError(w, http.StatusBadGateway, "couldn't verify the source server")
		return
	}
	var profiles []importSyncProfile
	used := make(map[string]bool)
	for _, account := range accounts {
		id := body.Profiles[account.ID]
		if id == "" || (provider == "plex" && !account.Owner) {
			continue
		}
		u, err := s.store.GetUser(ctx, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil || u.IsFriend || used[id] {
			writeError(w, http.StatusBadRequest, "choose a different existing household profile for each account")
			return
		}
		profiles = append(profiles, importSyncProfile{account.ID, account.Name, u.ID, u.Name})
		used[id] = true
	}
	if len(profiles) != len(body.Profiles) {
		writeError(w, http.StatusBadRequest, "choose only accounts available for sync")
		return
	}
	encoded, _ := json.Marshal(conn)
	mapping, _ := json.Marshal(profiles)
	id := store.NewID()
	state := &s.importSync
	state.mu.Lock()
	defer state.mu.Unlock()
	created, err := s.store.CreateWatchSyncLink(ctx, store.WatchSyncLink{ID: id, Provider: provider, Connection: string(encoded), Profiles: string(mapping)})
	if err != nil {
		s.fail(w, err)
		return
	}
	if !created {
		writeError(w, http.StatusConflict, "disconnect the existing connection before setting up a new one")
		return
	}
	sess.mu.Lock()
	sess.src, sess.plexToken, sess.servers, sess.login = nil, "", nil, nil
	sess.stage = "done"
	sess.mu.Unlock()
	s.queueImportSync(id)
	w.WriteHeader(http.StatusNoContent)
}

// controlImportSync: POST /api/import-sync/{id} {"action":"enable"|"pause"|"run"|"preview"}
// enables periodic sync, pauses it, or queues one preview or sync.
func (s *Server) controlImportSync(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<10)).Decode(&body) != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	state := &s.importSync
	state.mu.Lock()
	defer state.mu.Unlock()
	ctx, id := r.Context(), r.PathValue("id")
	links, err := s.store.WatchSyncLinks(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, link := range links {
		if link.ID != id {
			continue
		}
		switch body.Action {
		case "enable":
			var summary importSyncSummary
			if json.Unmarshal([]byte(link.Summary), &summary) != nil || summary.Error != "" && summary.Preview {
				writeError(w, http.StatusConflict, "finish a successful preview before enabling sync")
				return
			}
			if _, err := s.store.EnableWatchSyncLink(ctx, id, true); err != nil {
				s.fail(w, err)
				return
			}
			s.queueImportSync(id)
		case "pause":
			if _, err := s.store.EnableWatchSyncLink(ctx, id, false); err != nil {
				s.fail(w, err)
				return
			}
			s.stopImportSync(id)
		case "run", "preview":
			if (body.Action == "run") != link.Enabled {
				writeError(w, http.StatusConflict, "the connection has changed; refresh its status")
				return
			}
			if state.running != id {
				s.queueImportSync(id)
			}
		default:
			writeError(w, http.StatusBadRequest, "unknown sync action")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "sync connection not found")
}

// deleteImportSync: DELETE /api/import-sync/{id} removes the credential and sync
// baseline for this connection.
func (s *Server) deleteImportSync(w http.ResponseWriter, r *http.Request) {
	state := &s.importSync
	state.mu.Lock()
	defer state.mu.Unlock()
	id := r.PathValue("id")
	if err := s.store.DeleteWatchSyncLink(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	s.stopImportSync(id)
	w.WriteHeader(http.StatusNoContent)
}

// Hold the sync state lock when queuing or stopping a connection.
func (s *Server) queueImportSync(id string) {
	s.importSync.pending[id] = true
	select {
	case s.importSync.wake <- struct{}{}:
	default:
	}
}

func (s *Server) stopImportSync(id string) {
	state := &s.importSync
	delete(state.pending, id)
	if state.running == id {
		state.cancel()
	}
}

func (s *Server) importSyncLoop(ctx context.Context) {
	ticker := time.NewTicker(importSyncInterval)
	defer ticker.Stop()
	s.runImportSyncLinks(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runImportSyncLinks(ctx, true)
		case <-s.importSync.wake:
			s.runImportSyncLinks(ctx, false)
		}
	}
}

func (s *Server) runImportSyncLinks(ctx context.Context, scheduled bool) {
	state := &s.importSync
	state.execution.Lock()
	defer state.execution.Unlock()
	links, err := s.store.WatchSyncLinks(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("could not load watch sync connections")
		}
		return
	}
	for _, link := range links {
		state.mu.Lock()
		// Refresh this link right before starting. An earlier job might have
		// run while the admin paused or disconnected this one.
		current, err := s.store.WatchSyncLinks(ctx)
		if err != nil {
			state.mu.Unlock()
			if ctx.Err() == nil {
				s.log.Warn("could not load watch sync connections")
			}
			return
		}
		found := false
		for _, candidate := range current {
			if candidate.ID == link.ID {
				link, found = candidate, true
				break
			}
		}
		if !found || !state.pending[link.ID] && !(scheduled && (link.Enabled || link.Summary == "")) {
			state.mu.Unlock()
			continue
		}
		requested := state.pending[link.ID]
		delete(state.pending, link.ID)
		job, cancel := context.WithTimeout(ctx, 4*time.Minute)
		state.running, state.cancel = link.ID, cancel
		state.mu.Unlock()

		var trace *importSyncTrace
		if requested && !link.Enabled && s.log.Enabled(job, slog.LevelDebug) {
			trace = newImportSyncTrace(s.log, link.Provider)
		}
		summary, runErr := s.reconcileImportSync(job, link, trace)
		if trace != nil && job.Err() == nil {
			trace.finish(job)
		}
		state.mu.Lock()
		if errors.Is(job.Err(), context.DeadlineExceeded) {
			summary.Error = "timeout"
		} else if job.Err() == nil && runErr != nil {
			switch {
			case errors.Is(runErr, errSyncSource):
				summary.Error = "source"
			case errors.Is(runErr, errSyncProfile):
				summary.Error = "profile"
			default:
				summary.Error = "storage"
			}
		}
		if !errors.Is(job.Err(), context.Canceled) && ctx.Err() == nil {
			summary.At = time.Now().Unix()
			payload, _ := json.Marshal(summary)
			if err := s.store.SaveWatchSyncSummary(ctx, link.ID, string(payload)); err != nil {
				s.log.Warn("could not save watch sync result", "provider", link.Provider)
			} else if summary.Error != "" || summary.Retry > 0 {
				var last importSyncSummary
				_ = json.Unmarshal([]byte(link.Summary), &last)
				if last.Error != summary.Error || last.Retry == 0 && summary.Retry > 0 {
					s.log.Warn("watch sync needs attention", "provider", link.Provider, "reason", summary.Error, "retry", summary.Retry)
				}
			} else {
				s.log.Debug("watch sync checked", "provider", link.Provider, "preview", summary.Preview,
					"matched", summary.Matched, "to_arc", summary.ToArc, "to_source", summary.ToRemote, "protected", summary.Protected)
			}
		}
		state.running, state.cancel = "", nil
		state.mu.Unlock()
		cancel()
	}
}
