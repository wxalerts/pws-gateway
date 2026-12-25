package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wxalerts/pws-gateway/internal/atomicfile"
	"github.com/wxalerts/pws-gateway/internal/homeassistant"
	"github.com/wxalerts/pws-gateway/internal/web"
)

// haFresh is how old a value may be and still be published.
const haFresh = 30 * time.Minute

func (a *App) setupHomeAssistant() {
	a.ha = homeassistant.New(homeassistant.Options{
		Settings: func() homeassistant.Settings {
			c := a.deps.Config.Get().HomeAssistant
			return homeassistant.Settings{
				Enabled: c.Enabled, BrokerURL: c.BrokerURL, Username: c.Username,
				Password: a.haPassword(),
			}
		},
		Stations:  a.haStations,
		Ready:     func() bool { return a.pipeline.Restored() },
		StateFile: filepath.Join(a.deps.DataDir, "homeassistant.json"),
		Logger:    a.log.With("component", "homeassistant"),
	})
}

// haStations merges each selected station's recent messages: some stations
// split their fields across several.
func (a *App) haStations() []homeassistant.Station {
	now := a.now()
	var out []homeassistant.Station
	stations := a.pipeline.Stations(now)
	for i := range stations {
		st := &stations[i]
		ok, fields := a.selection(*st)
		if !ok {
			continue
		}
		s := homeassistant.Station{
			Key: st.Key, Name: a.deps.Config.Get().Stations[st.Key].Name, Model: st.Model,
			Fields: fields, Values: map[string]float64{},
		}
		readings := a.pipeline.Readings(st.Key, now.Add(-haFresh))
		for j := range readings {
			for _, f := range fields {
				if v, ok := readings[j].Fields[f]; ok {
					s.Values[f] = v
				}
			}
		}
		out = append(out, s)
	}
	return out
}

func (a *App) haPasswordPath() string {
	return filepath.Join(a.deps.DataDir, "homeassistant.credential")
}

func (a *App) haPassword() string {
	b, err := os.ReadFile(a.haPasswordPath())
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), "\r\n")
}

// HomeAssistant returns the web.HomeAssistantSource.
func (a *App) HomeAssistant() web.HomeAssistantSource { return haAdapter{a: a} }

type haAdapter struct{ a *App }

func (h haAdapter) Status(context.Context) web.HomeAssistantStatus {
	return web.HomeAssistantStatus{Status: h.a.ha.Status(), PasswordSet: h.a.haPassword() != ""}
}

func (h haAdapter) SetPassword(pass string) error {
	if pass == "" || strings.ContainsAny(pass, "\r\n\x00") || len(pass) > 256 {
		return errors.New("password must be 1 to 256 characters on one line")
	}
	return atomicfile.WriteFile(h.a.haPasswordPath(), []byte(pass+"\n"), 0o600)
}

func (h haAdapter) ClearPassword() error {
	err := os.Remove(h.a.haPasswordPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
