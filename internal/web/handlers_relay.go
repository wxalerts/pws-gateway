package web

import (
	"net/http"

	"github.com/wxalerts/pws-gateway/internal/relay/cwop"
)

// handleRelay returns the CWOP and APRS relay settings and delivery state.
// Passcodes are never in the answer, only whether one is stored.
func (s *Server) handleRelay(w http.ResponseWriter, r *http.Request) {
	c := s.opts.Config.Get().Relay
	writeJSON(w, http.StatusOK, map[string]any{
		"cwop": relayView(c.CWOP, s.opts.Relay.CWOP(r.Context())),
		"aprs": relayView(c.APRS, s.opts.Relay.APRS(r.Context())),
	})
}

func relayView(cfg cwop.Config, status cwop.Status) map[string]any {
	return map[string]any{
		"config": map[string]any{
			"owner": cfg.Owner, "station": cfg.Station, "id": cfg.ID,
			"server": cfg.Server, "position_opt_in": cfg.PositionOptIn,
			"lat": cfg.Lat, "lon": cfg.Lon,
		},
		"needs_passcode": cwop.ClassifyID(cfg.ID) == cwop.IDHam,
		"status":         status,
	}
}

func (s *Server) handleCWOPPasscodePut(w http.ResponseWriter, r *http.Request) {
	putPasscode(w, r, s.opts.Relay.SetCWOPPasscode)
}

func (s *Server) handleAPRSPasscodePut(w http.ResponseWriter, r *http.Request) {
	putPasscode(w, r, s.opts.Relay.SetAPRSPasscode)
}

func putPasscode(w http.ResponseWriter, r *http.Request, set func(string) error) {
	var in struct {
		Passcode string `json:"passcode"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	if err := set(in.Passcode); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passcode_set": true})
}

func (s *Server) handleCWOPPasscodeDelete(w http.ResponseWriter, _ *http.Request) {
	clearPasscode(w, s.opts.Relay.ClearCWOPPasscode)
}

func (s *Server) handleAPRSPasscodeDelete(w http.ResponseWriter, _ *http.Request) {
	clearPasscode(w, s.opts.Relay.ClearAPRSPasscode)
}

func clearPasscode(w http.ResponseWriter, remove func() error) {
	if err := remove(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passcode_set": false})
}
