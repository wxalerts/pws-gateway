package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/wxalerts/pws-gateway/internal/homeassistant"
)

// HomeAssistantStatus is the response of GET /api/homeassistant. It never
// carries the password, only whether one is stored.
type HomeAssistantStatus struct {
	homeassistant.Status
	PasswordSet bool `json:"password_set"`
}

// HomeAssistantSource is the local publisher as the settings page sees it.
type HomeAssistantSource interface {
	Status(ctx context.Context) HomeAssistantStatus
	SetPassword(pass string) error
	ClearPassword() error
}

type nopHomeAssistant struct{}

func (nopHomeAssistant) Status(context.Context) HomeAssistantStatus {
	return HomeAssistantStatus{Status: homeassistant.Status{State: "off"}}
}
func (nopHomeAssistant) SetPassword(string) error { return errors.New("not available") }
func (nopHomeAssistant) ClearPassword() error     { return nil }

func (s *Server) handleHomeAssistant(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opts.HomeAssistant.Status(r.Context()))
}

func (s *Server) handleHomeAssistantPasswordPut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	if err := s.opts.HomeAssistant.SetPassword(in.Password); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"password_set": true})
}

func (s *Server) handleHomeAssistantPasswordDelete(w http.ResponseWriter, _ *http.Request) {
	if err := s.opts.HomeAssistant.ClearPassword(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"password_set": false})
}
