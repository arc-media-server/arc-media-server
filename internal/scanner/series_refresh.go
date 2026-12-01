package scanner

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ams/internal/activity"
	"ams/internal/store"
)

var ErrLibraryBusy = errors.New("the library is busy; retry when its current work finishes")

// RefreshSeries reserves the existing library slot, optionally saves a numbering change,
// then refreshes/relinks this show's known files only. It never discovers media or probes files.
func (s *Scanner) RefreshSeries(ctx context.Context, lib *store.Library, id string, deep bool, before func(context.Context) error) error {
	return s.refreshSeries(ctx, lib, id, deep, before, nil)
}

type refreshedEpisodesKey struct{}

// RefreshSeriesEpisodes returns the episode IDs saved by this request so the
// caller can acknowledge them in the current display order.
func (s *Scanner) RefreshSeriesEpisodes(ctx context.Context, lib *store.Library, id string, deep bool) (map[string]bool, error) {
	episodes := make(map[string]bool)
	ctx = context.WithValue(ctx, refreshedEpisodesKey{}, episodes)
	if err := s.RefreshSeries(ctx, lib, id, deep, nil); err != nil {
		return nil, err
	}
	return episodes, nil
}

// refreshSeries is RefreshSeries reporting to an Activity task the caller already started (nil
// starts "Refreshing <title>"). It finishes the task, unless the library is busy: then it returns
// ErrLibraryBusy and leaves the task untouched for the caller to try again with.
func (s *Scanner) refreshSeries(ctx context.Context, lib *store.Library, id string, deep bool, before func(context.Context) error,
	task *activity.Handle) (err error) {
	work, release, e := s.beginScopedWork(ctx, lib.ID, "refresh", "Refreshing selected show")
	if e != nil {
		if !errors.Is(e, ErrLibraryBusy) {
			task.Finish(e)
		}
		return e
	}
	defer func() { release(err) }()

	item, e := s.store.GetItem(work, id)
	if e != nil {
		task.Finish(e)
		return e
	}
	title := id
	if item != nil {
		title = item.Title
	}
	if task == nil {
		task = s.Activity.Start("refresh", "Refreshing "+title)
	}
	s.registerTask(lib.ID, task)
	defer func() { s.mu.Lock(); delete(s.tasks, lib.ID); s.mu.Unlock(); task.Finish(err) }()
	started := time.Now()
	defer func() {
		switch {
		case err == nil:
			s.log.Info("show refreshed", "show", title, "library", lib.Name, "deep", deep, "took", time.Since(started).Round(time.Millisecond))
		case !errors.Is(err, context.Canceled):
			s.log.Warn("refreshing show failed", "show", title, "library", lib.Name, "err", err)
		}
	}()
	if err = work.Err(); err != nil {
		return err
	}
	if before != nil {
		if err = before(work); err != nil {
			return err
		}
	}
	if err = s.SyncSeriesMetadata(work, lib, id, deep); err != nil {
		return err
	}
	return s.RelinkSeries(work, lib, id)
}

// RelinkSeries interprets only saved, present files attached to this show. Missing files stay
// missing, and new/unrelated files are left for explicit or automatic discovery.
func (s *Scanner) RelinkSeries(ctx context.Context, lib *store.Library, id string) error {
	release, ok := s.store.BeginCatalogWork()
	if !ok {
		return ErrLibraryBusy
	}
	defer release()
	episodes, err := s.store.Children(ctx, id)
	if err != nil {
		return err
	}
	files := []episodeFile{}
	seen := map[int64]bool{}
	for _, ep := range episodes {
		linked, err := s.store.ItemFiles(ctx, ep.ID)
		if err != nil {
			return err
		}
		for _, f := range linked {
			if seen[f.ID] || f.Missing {
				continue
			}
			seen[f.ID] = true
			for _, root := range lib.Paths {
				rel, err := filepath.Rel(root, f.Path)
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					continue
				}
				_, _, name, ok := ParseEpisodePath(root, f.Path)
				if ok {
					files = append(files, episodeFile{fileID: f.ID, path: f.Path, ep: name})
				}
				break
			}
		}
	}
	if _, err := s.linkEpisodeFiles(ctx, lib, id, files, true); err != nil {
		return err
	}
	_, err = s.store.DeleteOrphanEpisodes(ctx, id)
	return err
}

// completeLibraryWork captures the finished run before releasing queued discovery.
func (s *Scanner) completeLibraryWork(libraryID int64, err error) {
	s.mu.Lock()
	st := s.status[libraryID]
	st.FinishedAt = time.Now()
	st.Running = false
	if st.Stopping || errors.Is(err, context.Canceled) {
		st.Stopped, st.Stopping, st.Phase = true, false, "Stopped"
	} else if err != nil {
		st.Error = err.Error()
	}
	completed := *st
	s.finishLibraryWorkLocked(libraryID)
	s.mu.Unlock()

	if err != nil && !errors.Is(err, context.Canceled) {
		name := completed.libraryName
		if name == "" {
			name = strconv.FormatInt(libraryID, 10)
		}
		level := slog.LevelError
		if errors.Is(err, ErrScanRootsUnsafe) {
			level = slog.LevelWarn
		}
		s.log.Log(s.ctx, level, "scan failed", "library", name, "library_id", libraryID,
			"operation", completed.Operation, "phase", completed.Phase, "files_seen", completed.FilesSeen, "err", err)
	}
	if s.OnFinish != nil {
		s.OnFinish(libraryID, completed)
	}
}

// Empty trash has its own completion outcome and must not emit scan notifications.
func (s *Scanner) finishLibraryWork(libraryID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishLibraryWorkLocked(libraryID)
}

func (s *Scanner) finishLibraryWorkLocked(libraryID int64) {
	s.status[libraryID].Running = false
	delete(s.jobs, libraryID)
	if s.status[libraryID].Stopped {
		delete(s.again, libraryID)
		delete(s.pendingPaths, libraryID)
	}
	s.startPendingLibraryWorkLocked(libraryID)
}

// Caller holds mu. Library settings saves resume watcher requests without inventing a scan outcome.
func (s *Scanner) startPendingLibraryWorkLocked(libraryID int64) {
	if s.again[libraryID] {
		if s.startLocked(libraryID) {
			delete(s.again, libraryID)
			delete(s.pendingPaths, libraryID)
		}
	} else if next := s.pendingPaths[libraryID]; len(next) > 0 {
		if s.startLocked(libraryID, next...) {
			delete(s.pendingPaths, libraryID)
		}
	}
}

// beginScopedWork shares discovery's single library lease and exact-run cancellation machinery.
func (s *Scanner) beginScopedWork(ctx context.Context, id int64, operation, phase string) (context.Context, func(error), error) {
	s.mu.Lock()
	if s.configuring[id] {
		s.mu.Unlock()
		return nil, nil, ErrLibraryBusy
	}
	if st := s.status[id]; st != nil && st.Running {
		s.mu.Unlock()
		return nil, nil, ErrLibraryBusy
	}
	if err := s.ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, nil, err
	}
	releaseCatalog, ok := s.store.BeginCatalogWork()
	if !ok {
		s.mu.Unlock()
		return nil, nil, ErrLibraryBusy
	}
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	s.nextJob++
	s.jobs[id] = &jobControl{id: s.nextJob, ctx: work, cancel: cancel}
	s.status[id] = &Status{JobID: s.nextJob, Operation: operation, Running: true, StartedAt: time.Now(), Phase: phase}
	s.wg.Add(1)
	s.mu.Unlock()
	return work, func(err error) {
		defer s.wg.Done()
		defer releaseCatalog()
		stop()
		cancel()
		s.completeLibraryWork(id, err)
	}, nil

}
