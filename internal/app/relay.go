package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wxalerts/pws-gateway/internal/aggregate"
	"github.com/wxalerts/pws-gateway/internal/atomicfile"
	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/relay"
	"github.com/wxalerts/pws-gateway/internal/relay/cwop"
	"github.com/wxalerts/pws-gateway/internal/uplink"
	"github.com/wxalerts/pws-gateway/internal/version"
	"github.com/wxalerts/pws-gateway/internal/web"
)

// relaySettle keeps the newest closed bucket out of a relay until the writer
// has stored it, like the uplink does.
const relaySettle = time.Minute

func (a *App) setupRelay() {
	a.cwop = cwop.NewRunner(cwop.RunnerOptions{
		Config:       func() cwop.Config { return a.deps.Config.Get().Relay.CWOP },
		Source:       relaySource{a: a},
		Sender:       cwop.TCPSender{},
		LoadPasscode: func(c cwop.Config) (string, error) { return a.readPasscode(c) },
		TimeSynced:   a.timeSynced(),
		Version:      version.Version,
		Now:          a.now,
		Logger:       a.log,
	})
	a.aprs = cwop.NewRunner(cwop.RunnerOptions{
		Config:       func() cwop.Config { return a.deps.Config.Get().Relay.APRS },
		Problems:     cwop.Config.APRSProblems,
		Source:       relaySource{a: a},
		Sender:       cwop.TCPSender{},
		LoadPasscode: func(c cwop.Config) (string, error) { return a.readPasscode(aprsConfig(c)) },
		TimeSynced:   a.timeSynced(),
		Version:      version.Version,
		Now:          a.now,
		Logger:       a.log.With("relay", "aprs"),
	})
}

func (a *App) passcodePath(c cwop.Config) string {
	name := c.CredentialFile
	if name == "" {
		name = "cwop.credential"
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(a.deps.DataDir, name)
}

// aprsConfig is relay.aprs with its own default credential file, so that it
// never reads or overwrites the CWOP one.
func aprsConfig(c cwop.Config) cwop.Config {
	if c.CredentialFile == "" {
		c.CredentialFile = "aprs.credential"
	}
	return c
}

func (a *App) readPasscode(c cwop.Config) (string, error) {
	b, err := os.ReadFile(a.passcodePath(c))
	return strings.TrimSpace(string(b)), err
}

// relaySource adapts the rollup store to cwop.Source.
type relaySource struct{ a *App }

// relayLookback is how far back the newest record may be. The writer stores
// buckets in batches, so the latest closed one is not always there yet.
const relayLookback = 20 * time.Minute

// Latest returns the newest combined record, the same values the uplink sends
// to WxAlerts, with the rolling rain totals. ok is false when there is none.
func (r relaySource) Latest(ctx context.Context, now time.Time) (relay.Observation, bool, error) {
	a := r.a
	cfg := a.deps.Config.Get()
	to := aggregate.Align(now.UTC().Add(-relaySettle), uplink.BucketWidth)
	// Rain still queued in the writer belongs in the totals.
	if err := a.writer.Flush(ctx); err != nil {
		a.log.Warn("flushing rollups before relay", "err", err)
	}
	// Sources are decided over the whole day, so that a sensor missing one
	// bucket does not hand its reading to another.
	day, err := uplink.Combined(ctx, a.store, cfg, to.Add(-24*time.Hour), to)
	if err != nil || len(day) == 0 {
		return relay.Observation{}, false, err
	}
	rec := day[len(day)-1]
	// A record with no weather in it (nothing chosen, or everything silent)
	// is not worth a packet.
	if rec.Start.Before(to.Add(-relayLookback)) || rec.F == (contract.Fields{}) {
		return relay.Observation{}, false, nil
	}
	obs := relay.Observation{
		Start: rec.Start, IntervalS: int(uplink.BucketWidth / time.Second),
		Station: contract.Station{Key: "gateway", N: rec.N, F: rec.F, Meta: rec.Meta},
	}
	// The rain windows end where the record does, not now: the newest stored
	// record can be several minutes old.
	end := rec.Start.Add(uplink.BucketWidth)
	y, m, d := rec.Start.In(time.Local).Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	var tot relay.RainTotals
	seen := false
	for i := range day {
		rain := day[i].F.RainMM
		if rain == nil {
			continue
		}
		seen = true
		tot.Last24hMM += rain.Sum
		if !day[i].Start.Before(end.Add(-time.Hour)) {
			tot.Last1hMM += rain.Sum
		}
		if !day[i].Start.Before(midnight) {
			tot.SinceMidnightMM += rain.Sum
		}
	}
	// Without rain in this record the gauge is silent, and totals built from
	// earlier records would report dry weather.
	if seen && rec.F.RainMM != nil {
		obs.Rain = &tot
	}
	return obs, true, nil
}

// Relay returns the web.RelaySource.
func (a *App) Relay() web.RelaySource { return relayAdapter{a: a} }

type relayAdapter struct{ a *App }

func (r relayAdapter) CWOP(context.Context) cwop.Status {
	return r.status(r.a.cwop, r.a.deps.Config.Get().Relay.CWOP)
}

func (r relayAdapter) APRS(context.Context) cwop.Status {
	return r.status(r.a.aprs, aprsConfig(r.a.deps.Config.Get().Relay.APRS))
}

func (r relayAdapter) status(run *cwop.Runner, c cwop.Config) cwop.Status {
	pass, err := r.a.readPasscode(c)
	return run.Status(err == nil && pass != "")
}

func (r relayAdapter) SetCWOPPasscode(pass string) error {
	return r.setPasscode(r.a.deps.Config.Get().Relay.CWOP, pass)
}

func (r relayAdapter) SetAPRSPasscode(pass string) error {
	return r.setPasscode(aprsConfig(r.a.deps.Config.Get().Relay.APRS), pass)
}

func (r relayAdapter) setPasscode(c cwop.Config, pass string) error {
	pass = strings.TrimSpace(pass)
	if pass == "" || strings.ContainsAny(pass, "\r\n\x00") || len(pass) > 64 {
		return errors.New("passcode must be 1 to 64 characters on one line")
	}
	return atomicfile.WriteFile(r.a.passcodePath(c), []byte(pass+"\n"), 0o600)
}

func (r relayAdapter) ClearCWOPPasscode() error {
	return r.clearPasscode(r.a.deps.Config.Get().Relay.CWOP)
}

func (r relayAdapter) ClearAPRSPasscode() error {
	return r.clearPasscode(aprsConfig(r.a.deps.Config.Get().Relay.APRS))
}

func (r relayAdapter) clearPasscode(c cwop.Config) error {
	err := os.Remove(r.a.passcodePath(c))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
