// Package homeassistant publishes the selected stations to the owner's own MQTT
// broker with Home Assistant discovery. It does not depend on the WxAlerts
// uplink.
package homeassistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/wxalerts/pws-gateway/internal/atomicfile"
)

const (
	defaultInterval = 30 * time.Second
	opTimeout       = 10 * time.Second
)

// Settings is what one cycle runs with.
type Settings struct {
	Enabled                       bool
	BrokerURL, Username, Password string
}

// Options are the collaborators of a Publisher.
type Options struct {
	Settings func() Settings
	Stations func() []Station
	// Ready reports that Stations is complete. Publishing before that would
	// remove the entities of stations not yet restored. nil means ready.
	Ready func() bool
	// StateFile remembers the gateway's topic id and the discovery topics it
	// published, so they can be removed after a restart.
	StateFile string
	Interval  time.Duration
	Logger    *slog.Logger
}

// Status is what the settings page shows.
type Status struct {
	// State is off, connecting, connected or error.
	State   string `json:"state"`
	Error   string `json:"error"`
	Sensors int    `json:"sensors"`
}

type saved struct {
	ID     string   `json:"id"`
	Topics []string `json:"topics"`
	// The broker last used, so entities can be removed after the settings
	// are cleared.
	Broker   string `json:"broker,omitempty"`
	Username string `json:"username,omitempty"`
}

// Publisher owns the connection to the owner's broker.
type Publisher struct {
	o  Options
	up atomic.Bool
	// fresh is set on every new connection: retained topics are sent again.
	fresh atomic.Bool

	mu      sync.Mutex
	status  Status
	sensors int // len(state.Topics), readable from the client goroutines

	// Only Run's goroutine touches these.
	cm    *autopaho.ConnectionManager
	using Settings
	state saved
	sent  map[string]string
}

// New builds a publisher.
func New(o Options) *Publisher {
	if o.Interval <= 0 {
		o.Interval = defaultInterval
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Publisher{o: o, status: Status{State: "off"}, sent: map[string]string{}}
}

// Status returns the current state.
func (p *Publisher) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func (p *Publisher) setStatus(state, errText string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = Status{State: state, Error: errText, Sensors: p.sensors}
}

// Run publishes until ctx ends.
func (p *Publisher) Run(ctx context.Context) {
	p.load()
	t := time.NewTicker(p.o.Interval)
	defer t.Stop()
	for {
		p.step(ctx)
		select {
		case <-ctx.Done():
			p.close()
			return
		case <-t.C:
		}
	}
}

func (p *Publisher) load() {
	b, err := os.ReadFile(p.o.StateFile)
	if err == nil {
		err = json.Unmarshal(b, &p.state)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		p.o.Logger.Warn("home assistant state unreadable", "err", err)
	}
	if p.state.ID == "" {
		id := make([]byte, 4)
		_, _ = rand.Read(id) //nolint:errcheck // crypto/rand does not fail
		p.state.ID = hex.EncodeToString(id)
		p.save()
	}
}

func (p *Publisher) save() {
	b, err := json.Marshal(p.state)
	if err == nil {
		err = atomicfile.WriteFile(p.o.StateFile, b, 0o600)
	}
	if err != nil {
		p.o.Logger.Warn("home assistant state not saved", "err", err)
	}
}

func (p *Publisher) step(ctx context.Context) {
	if p.o.Ready != nil && !p.o.Ready() {
		return
	}
	s := p.o.Settings()
	if !s.Enabled && s.BrokerURL == "" {
		s.BrokerURL, s.Username = p.state.Broker, p.state.Username
	}
	// Disabled with nothing left on the broker: stay away from it.
	if s.BrokerURL == "" || (!s.Enabled && len(p.state.Topics) == 0) {
		p.close()
		p.setStatus("off", "")
		return
	}
	if p.cm != nil && p.using != s {
		p.close()
	}
	if p.cm == nil {
		if err := p.connect(ctx, s); err != nil {
			p.setStatus("error", err.Error())
			return
		}
	}
	wait, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	if err := p.cm.AwaitConnection(wait); err != nil {
		if p.Status().State != "error" {
			p.setStatus("connecting", "")
		}
		return
	}
	if err := p.publish(ctx, s.Enabled); err != nil {
		p.setStatus("error", err.Error())
		return
	}
	if !s.Enabled {
		p.close()
		p.setStatus("off", "")
		return
	}
	p.setStatus("connected", "")
}

func (p *Publisher) connect(ctx context.Context, s Settings) error {
	u, err := url.Parse(s.BrokerURL)
	if err != nil {
		return err
	}
	cm, err := autopaho.NewConnection(context.WithoutCancel(ctx), autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     60,
		CleanStartOnInitialConnection: true,
		ConnectUsername:               s.Username,
		ConnectPassword:               []byte(s.Password),
		ConnectTimeout:                opTimeout,
		WillMessage: &paho.WillMessage{
			Topic: statusTopic(p.state.ID), Payload: []byte("offline"), QoS: 1, Retain: true,
		},
		OnConnectionUp: func(*autopaho.ConnectionManager, *paho.Connack) {
			p.fresh.Store(true)
			p.up.Store(true)
		},
		OnConnectionDown: func() bool { p.up.Store(false); return true },
		OnConnectError: func(err error) {
			p.setStatus("error", err.Error())
		},
		ClientConfig: paho.ClientConfig{ClientID: "pwsgw-ha-" + p.state.ID},
	})
	if err != nil {
		return err
	}
	p.cm, p.using = cm, s
	if p.state.Broker != s.BrokerURL || p.state.Username != s.Username {
		p.state.Broker, p.state.Username = s.BrokerURL, s.Username
		p.save()
	}
	return nil
}

func (p *Publisher) send(ctx context.Context, topic string, payload []byte, retain bool) error {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	_, err := p.cm.Publish(ctx, &paho.Publish{Topic: topic, Payload: payload, QoS: 1, Retain: retain})
	return err
}

// publish brings the broker in line: new or changed discovery configs, removal
// of those no longer wanted, then the current values.
func (p *Publisher) publish(ctx context.Context, enabled bool) error {
	if p.fresh.Swap(false) {
		clear(p.sent)
		if err := p.send(ctx, statusTopic(p.state.ID), []byte("online"), true); err != nil {
			return err
		}
	}
	var configs, states []message
	if enabled {
		announced := map[string]bool{}
		for _, t := range p.state.Topics {
			announced[t] = true
		}
		configs, states = messages(p.state.ID, p.o.Stations(), announced)
	}
	topics := make([]string, 0, len(configs))
	for _, m := range configs {
		topics = append(topics, m.topic)
	}
	slices.Sort(topics)
	for _, old := range p.state.Topics {
		if slices.Contains(topics, old) {
			continue
		}
		if err := p.send(ctx, old, nil, true); err != nil { // an empty retained config removes the entity
			return err
		}
		delete(p.sent, old)
	}
	p.mu.Lock()
	p.sensors = len(topics)
	p.mu.Unlock()
	// Recorded before publishing, so a crash halfway leaves nothing untracked.
	if !slices.Equal(topics, p.state.Topics) {
		p.state.Topics = topics
		p.save()
	}
	for _, m := range configs {
		if p.sent[m.topic] == string(m.payload) {
			continue
		}
		if err := p.send(ctx, m.topic, m.payload, true); err != nil {
			return err
		}
		p.sent[m.topic] = string(m.payload)
	}
	// Values are not retained: a broker or Home Assistant restart must not
	// replay old readings as fresh ones.
	for _, m := range states {
		if err := p.send(ctx, m.topic, m.payload, false); err != nil {
			return err
		}
	}
	return nil
}

func (p *Publisher) close() {
	if p.cm == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	if p.up.Load() {
		_ = p.send(ctx, statusTopic(p.state.ID), []byte("offline"), true) //nolint:errcheck // best effort
	}
	_ = p.cm.Disconnect(ctx) //nolint:errcheck // it is being dropped either way
	p.cm = nil
	p.up.Store(false)
}
