package web

import (
	"context"
	"net/http"
	"time"
)

const (
	historyMinStep   = 5 * time.Minute
	historyMaxPoints = 500
	historyMaxRange  = 366 * 24 * time.Hour
)

// HistorySource returns stored readings for one station with since <= ts < until,
// merged into points step apart. Counter fields carry the amount counted during
// the step, not the running total.
type HistorySource interface {
	History(ctx context.Context, station string, since, until time.Time, step time.Duration) ([]Reading, error)
}

// History is the response of GET /api/history.
type History struct {
	StepS    int       `json:"step_s"`
	Readings []Reading `json:"readings"`
}

// historyStep widens the step with the range so a chart stays a few hundred
// points. It is always a multiple of the rollup width.
func historyStep(span time.Duration) time.Duration {
	n := (span + historyMaxPoints*historyMinStep - 1) / (historyMaxPoints * historyMinStep)
	return max(n, 1) * historyMinStep
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	key := q.Get("station")
	if key == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "station is required")
		return
	}
	since, err := time.Parse(time.RFC3339, q.Get("since"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "since must be RFC 3339")
		return
	}
	until := s.now()
	if oldest := until.Add(-historyMaxRange); since.Before(oldest) {
		since = oldest
	}
	step := historyStep(until.Sub(since))
	out := History{StepS: int(step / time.Second), Readings: []Reading{}}
	if s.opts.History != nil {
		rs, err := s.opts.History.History(r.Context(), key, since, until, step)
		if err != nil {
			s.log.Error("web: history", "err", err)
			writeErr(w, http.StatusInternalServerError, "internal", "could not read history")
			return
		}
		if rs != nil {
			out.Readings = rs
		}
	}
	writeJSON(w, http.StatusOK, out)
}
