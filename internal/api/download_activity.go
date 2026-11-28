package api

import (
	"errors"
	"net/http"

	"ams/internal/store"
)

type downloadActivityProfile struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type downloadActivityItem struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	Year          int    `json:"year,omitempty"`
	ParentID      string `json:"parent_id,omitempty"`
	SeriesTitle   string `json:"series_title,omitempty"`
	SeasonNumber  *int   `json:"season_number,omitempty"`
	EpisodeNumber *int   `json:"episode_number,omitempty"`
}

type downloadActivityDTO struct {
	ID              string                  `json:"id"`
	Item            downloadActivityItem    `json:"item"`
	Profile         downloadActivityProfile `json:"profile"`
	Device          string                  `json:"device,omitempty"`
	Quality         string                  `json:"quality,omitempty"`
	State           string                  `json:"state"`
	ProgressPercent *int                    `json:"progress_percent,omitempty"`
	TransferBytes   int64                   `json:"transfer_bytes,omitempty"`
	SentBytes       *int64                  `json:"sent_bytes,omitempty"`
}

// listDownloadActivity: GET /api/download-activity lists live download preparation and media transfers.
// Transfer bytes describe the current HTTP response, including when it is a single range.
func (s *Server) listDownloadActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	out := []downloadActivityDTO{}
	if s.downloads == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	for _, active := range s.downloads.ActiveDownloads() {
		d := active.Download
		if _, err := s.store.DownloadSource(ctx, d); err != nil {
			if errors.Is(err, store.ErrDownloadNotFound) {
				continue
			}
			s.fail(w, err)
			return
		}
		item, err := s.store.GetItem(ctx, d.ItemID)
		if err != nil {
			s.fail(w, err)
			return
		}
		user, err := s.store.GetUser(ctx, d.UserID)
		if err != nil {
			s.fail(w, err)
			return
		}
		session, err := s.store.GetSession(ctx, d.SessionHash)
		if err != nil {
			s.fail(w, err)
			return
		}
		if item == nil || user == nil || session == nil || session.UserID != d.UserID {
			continue
		}
		row := downloadActivityDTO{ID: d.ID, Item: downloadActivityItem{ID: item.ID, Kind: item.Kind, Title: item.Title, Year: item.Year, ParentID: item.ParentID},
			Profile: downloadActivityProfile{Name: user.Name, Color: user.Color},
			Device:  session.Device, Quality: d.Quality, State: "preparing", ProgressPercent: active.Progress}
		if item.Kind == "episode" {
			if series, err := s.store.GetItem(ctx, item.ParentID); err == nil && series != nil {
				row.Item.SeriesTitle = series.Title
				positions, _, _ := s.orderPositions(ctx, series)
				if pos, ok := positions[item.ID]; ok {
					row.Item.SeasonNumber, row.Item.EpisodeNumber = new(pos[0]), new(pos[1])
				}
			}
		}
		switch {
		case active.TransferBytes > 0:
			row.State = "transferring"
			row.TransferBytes, row.SentBytes = active.TransferBytes, new(active.SentBytes)
		case active.Progress != nil:
			row.State = "converting"
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, out)
}
