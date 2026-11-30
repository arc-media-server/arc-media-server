package activity

import (
	"context"
	"errors"
	"slices"
	"time"
)

// MetadataProgress identifies the show and the provider order of the seasons
// whose metadata is being fetched or saved. Fields are replaced as a snapshot.
type MetadataProgress struct {
	SeriesID string `json:"series_id"`
	Order    string `json:"order,omitempty"`
	Seasons  []int  `json:"seasons,omitempty"`
}

// MetadataEvent is a recent milestone. One summary per season keeps large
// episode catalogues from flooding Activity with individual episode saves.
type MetadataEvent struct {
	ID       int64     `json:"id"`
	SeriesID string    `json:"series_id"`
	Title    string    `json:"title"`
	Order    string    `json:"order,omitempty"`
	Season   *int      `json:"season,omitempty"`
	Outcome  string    `json:"outcome"`
	At       time.Time `json:"at"`
}

const keepMetadata = 100

func (t *Tracker) MetadataHistory() []MetadataEvent {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	history := slices.Clone(t.metadata)
	for i := range history {
		if season := history[i].Season; season != nil {
			value := *season
			history[i].Season = &value
		}
	}
	slices.Reverse(history)
	return history
}

// BeginMetadata and the methods below are scoped to an existing activity
// operation. They work for concurrent scans and for manual and scheduled refreshes.
func (w *Work) BeginMetadata(seriesID string) {
	w.change(func(o *Operation) {
		o.Metadata = &MetadataProgress{SeriesID: seriesID}
		w.recordMetadata(o, "started", "", nil)
	})
}

func (w *Work) MetadataSeasons(order string, seasons []int) {
	w.change(func(o *Operation) {
		if o.Metadata != nil {
			o.Metadata = &MetadataProgress{SeriesID: o.Metadata.SeriesID, Order: order, Seasons: slices.Clone(seasons)}
		}
	})
}

func (w *Work) MetadataSeasonFinished(order string, season int) {
	w.change(func(o *Operation) {
		if o.Metadata != nil {
			w.recordMetadata(o, "finished", order, &season)
		}
	})
}

func (w *Work) FinishMetadata(err error, matched bool) {
	w.change(func(o *Operation) {
		if o.Metadata == nil {
			return
		}
		outcome := "finished"
		if errors.Is(err, context.Canceled) {
			outcome = "stopped"
		} else if err != nil {
			outcome = "failed"
		} else if !matched {
			outcome = "unmatched"
		}
		w.recordMetadata(o, outcome, "", nil)
		o.Metadata = nil
	})
}

func (w *Work) recordMetadata(o *Operation, outcome, order string, season *int) {
	t := w.h.t
	t.nextOperation++
	if len(t.metadata) == keepMetadata {
		copy(t.metadata, t.metadata[1:])
		t.metadata = t.metadata[:keepMetadata-1]
	}
	t.metadata = append(t.metadata, MetadataEvent{
		ID: t.nextOperation, SeriesID: o.Metadata.SeriesID, Title: o.Subject,
		Order: order, Season: season, Outcome: outcome, At: time.Now(),
	})
}
