package uplink

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/wxalerts/pws-gateway/internal/collector"
	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/model"
	"github.com/wxalerts/pws-gateway/internal/platform"
	"github.com/wxalerts/pws-gateway/internal/store"
	"github.com/wxalerts/pws-gateway/internal/version"
)

// Limits from the contract's outbox and replay policy.
const (
	// BucketWidth is the aggregation bucket, and obs interval_s.
	BucketWidth = 5 * time.Minute
	// NormalBuckets is how many buckets one message carries in normal
	// operation (one 15 minute window).
	NormalBuckets = 3
	// MaxReplayBuckets is the most buckets in one message on a backlog.
	MaxReplayBuckets = 20
	// ReplayInterval is the minimum gap between outbox publishes: one message
	// every 15 seconds, which is the server limit of 4 messages a minute per
	// device. A replay therefore paces itself to the limit instead of relying
	// on the server to exempt bursts (docs/contract/mqtt-v2.md, rate limit).
	ReplayInterval = 15 * time.Second
	// TimeUnsyncedAfter is how long the clock may stay unsynced after start
	// before a time_unsynced event is published.
	TimeUnsyncedAfter = 10 * time.Minute

	// settle keeps the newest closed bucket out of a message until the
	// pipeline tick and the rollup flush have surely seen it.
	settle = time.Minute
	// firstHistory bounds the backfill of a device that never uplinked.
	firstHistory = 24 * time.Hour
	// maxResync bounds a resync range to the outbox retention.
	maxResync = 14 * 24 * time.Hour

	publishTimeout = 30 * time.Second
	checkEvery     = 30 * time.Second
	keepAlive      = 60
	maxCommandSize = contract.MaxMessageBytes
	pendingBatch   = 50
)

// Collector is what the uplink needs from the collector pipeline.
type Collector interface {
	// Readings returns recent readings of one station at or after since,
	// used for the raw passthrough and the signal block.
	Readings(key string, since time.Time) []model.Reading
	// Status reports the collector counters.
	Status() collector.Status
}

// Options configures an Uplink. Zero values take the defaults noted.
type Options struct {
	DeviceID string
	// Account is the owner's account segment (MQTT key, or decimal account
	// id) from the claim response. When it is set the uplink uses the V2
	// topic tree and the V2 obs record; when it is empty (an older claim) it
	// keeps the v1 topics and the v1 obs shape.
	Account string
	// BrokerURL is mqtts://host:port (or mqtt:// for tests). Not needed in
	// DryRun.
	BrokerURL   string
	Credentials Credentials
	// CAFile is an optional pinned CA bundle added to the system roots.
	CAFile string
	// TLS overrides the TLS configuration entirely (tests).
	TLS *tls.Config

	// CommandKey is the pinned command-signing public key. nil means every
	// command is ignored.
	CommandKey ed25519.PublicKey

	Config    *config.Store
	Store     *store.Store
	Platform  platform.Platform
	Collector Collector
	// SDRs lists the radios for tel. nil sends none.
	SDRs func() []contract.SDR
	// FlushRollups persists closed buckets before a cycle reads them.
	FlushRollups func(context.Context) error
	// UpdateState returns the updater's state for the retained update
	// message. nil reports idle.
	UpdateState func() contract.Update
	// UpdateCheck runs the update-check command. nil answers not_implemented.
	UpdateCheck func(ctx context.Context) (map[string]any, error)
	// DiagHandler runs an allow-listed diag action. nil answers not_implemented.
	DiagHandler func(ctx context.Context, body contract.DiagBody) (map[string]any, error)

	// Now is the clock. Default time.Now.
	Now    func() time.Time
	Logger *slog.Logger
	// DryRun builds and enqueues messages but never connects.
	DryRun bool

	// Test hooks and tuning. Zero values take the contract defaults.
	ReplayInterval time.Duration
	Prune          store.PrunePolicy
	Rand           func() float64
}

// Status is the live uplink state for the web layer.
type Status struct {
	Connected   bool
	Broker      string
	DeviceID    string
	LastPublish *time.Time
	DryRun      bool
}

// Uplink is the MQTT client and scheduler. Build it with New and start it
// with Run.
type Uplink struct {
	opts Options
	log  *slog.Logger
	now  func() time.Time

	connected atomic.Bool
	kick      chan struct{}
	cmds      chan queuedCommand

	mu          sync.Mutex // guards the fields below
	cm          *autopaho.ConnectionManager
	lastPublish time.Time
	baseCtx     context.Context

	buildMu sync.Mutex // serializes obs building and the uplink_state key

	gateMu        sync.Mutex // guards the time gate fields
	unsyncedSince time.Time
	// v1Fallback is set when the broker refused the V2 topics; scope() then
	// returns the v1 tree until the process restarts (or V1FallbackFor passes).
	v1Fallback     atomic.Bool
	unsyncedEvent  bool
	wasSynced      bool
	overflowActive bool
	lastEmit       map[string]time.Time
	prevReadings   int64
	havePrev       bool

	replay *kvReplayCache
	// afterEnqueue is a test hook: a non-nil error stops obsCycle right after
	// a message is enqueued, as a crash would.
	afterEnqueue func() error
	warnedNoKey  atomic.Bool
}

type queuedCommand struct {
	topic   string
	payload []byte
}

// New validates the options and builds an Uplink. It starts nothing.
func New(opts Options) (*Uplink, error) {
	if opts.DeviceID == "" || opts.Store == nil || opts.Config == nil || opts.Platform == nil {
		return nil, errors.New("uplink: DeviceID, Store, Config and Platform are required")
	}
	if !opts.DryRun && opts.BrokerURL == "" {
		return nil, errors.New("uplink: BrokerURL is required unless DryRun is set")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.ReplayInterval <= 0 {
		opts.ReplayInterval = ReplayInterval
	}
	if opts.Rand == nil {
		opts.Rand = rand.Float64
	}
	u := &Uplink{
		opts:     opts,
		log:      opts.Logger.With("component", "uplink"),
		now:      opts.Now,
		kick:     make(chan struct{}, 1),
		cmds:     make(chan queuedCommand, 16),
		lastEmit: map[string]time.Time{},
		baseCtx:  context.Background(),
		replay:   &kvReplayCache{store: opts.Store, now: opts.Now},
	}
	u.unsyncedSince = u.now()
	u.restoreFallback()
	return u, nil
}

// restoreFallback starts on the v1 topics when a recent run was refused on the
// V2 ones for this same account. The marker expires after V1FallbackFor so a
// server that has since been fixed is tried again.
func (u *Uplink) restoreFallback() {
	if u.opts.Account == "" || u.opts.Store == nil {
		return
	}
	v, ok, err := u.opts.Store.Get(context.Background(), V1FallbackKey)
	if err != nil || !ok {
		return
	}
	var acct, at string
	if _, err := fmt.Sscanf(v, "%s %s", &acct, &at); err != nil || acct != u.opts.Account {
		return
	}
	if t, err := time.Parse(time.RFC3339, at); err == nil && u.now().Sub(t) < V1FallbackFor {
		u.v1Fallback.Store(true)
	}
}

// Status reports the connection state.
func (u *Uplink) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := Status{Connected: u.connected.Load(), Broker: u.opts.BrokerURL, DeviceID: u.opts.DeviceID, DryRun: u.opts.DryRun}
	if !u.lastPublish.IsZero() {
		t := u.lastPublish
		st.LastPublish = &t
	}
	return st
}

// UpdateMessage is the retained update payload: the updater's state, or idle
// when no updater is wired.
func (u *Uplink) UpdateMessage() contract.Update {
	v := contract.Version
	if u.opts.UpdateState != nil {
		m := u.opts.UpdateState()
		m.V, m.DeviceID = &v, u.opts.DeviceID
		return m
	}
	return contract.Update{
		V: &v, DeviceID: u.opts.DeviceID,
		Current: version.Version, State: contract.UpdateIdle,
		TS: u.now().UTC().Truncate(time.Second),
	}
}

// PublishUpdate publishes the current update state as the retained update
// message. While disconnected it does nothing: the state goes out with the
// retained messages when the connection comes up.
func (u *Uplink) PublishUpdate(ctx context.Context) {
	if !u.connected.Load() {
		return
	}
	u.mu.Lock()
	cm := u.cm
	u.mu.Unlock()
	if cm == nil {
		return
	}
	upd := u.UpdateMessage()
	data, err := contract.Marshal(&upd)
	if err != nil {
		u.log.Error("build update message", "err", err)
		return
	}
	pctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	if err := u.publishVia(pctx, cm, u.scope().Topic(contract.KindUpdate), data, true); err != nil {
		u.log.Warn("publish update failed", "err", err)
	}
}

func (u *Uplink) wake() {
	select {
	case u.kick <- struct{}{}:
	default:
	}
}

// Run connects (unless DryRun) and runs the scheduler, outbox pump and
// command worker until ctx ends. It returns after a clean disconnect.
func (u *Uplink) Run(ctx context.Context) error {
	u.mu.Lock()
	u.baseCtx = ctx
	u.mu.Unlock()
	if err := u.reconcile(ctx); err != nil {
		return fmt.Errorf("uplink: reconcile outbox: %w", err)
	}
	if u.opts.CommandKey == nil && !u.opts.DryRun {
		u.log.Info("no command-signing key pinned, every command will be ignored")
	}

	var wg sync.WaitGroup
	if !u.opts.DryRun {
		if err := u.connect(ctx); err != nil {
			return err
		}
		wg.Go(func() { u.pump(ctx) })
		wg.Go(func() { u.commandWorker(ctx) })
	}
	if u.opts.DryRun {
		// A bench run wants to see payload sizes now, not in up to 15 minutes.
		u.cycle(ctx)
	}
	u.schedule(ctx)
	wg.Wait()
	if !u.opts.DryRun {
		u.shutdown()
	}
	return nil
}

func (u *Uplink) connect(ctx context.Context) error {
	srv, err := url.Parse(u.opts.BrokerURL)
	if err != nil {
		return fmt.Errorf("uplink: broker url: %w", err)
	}
	tlsCfg := u.opts.TLS
	if tlsCfg == nil {
		if tlsCfg, err = TLSConfig(srv.Hostname(), u.opts.Credentials, u.opts.CAFile); err != nil {
			return err
		}
	}
	offline, err := contract.Marshal(statusPtr(contract.StatusOffline))
	if err != nil {
		return err
	}
	cfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{srv},
		TlsCfg:                        tlsCfg,
		KeepAlive:                     keepAlive,
		CleanStartOnInitialConnection: true,
		ConnectUsername:               u.opts.Credentials.Username,
		ConnectPassword:               []byte(u.opts.Credentials.Password),
		ReconnectBackoff:              func(attempt int) time.Duration { return Backoff(attempt, u.opts.Rand) },
		ConnectTimeout:                15 * time.Second,
		WillMessage: &paho.WillMessage{
			Topic: u.scope().Topic(contract.KindStatus), Payload: offline, QoS: 1, Retain: true,
		},
		OnConnectionUp: u.onConnectionUp,
		OnConnectionDown: func() bool {
			u.connected.Store(false)
			u.log.Warn("broker connection lost")
			return true
		},
		OnConnectError: func(err error) {
			u.log.Warn("broker connect failed", "err", err)
			var ce *autopaho.ConnackError
			if errors.As(err, &ce) {
				u.noteRefusal(u.scope().Topic(contract.KindStatus), &refusedError{what: "connect", code: ce.ReasonCode})
			}
		},
		ClientConfig: paho.ClientConfig{
			ClientID: u.opts.DeviceID,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				func(pr paho.PublishReceived) (bool, error) {
					u.onMessage(pr.Packet.Topic, pr.Packet.Payload)
					return true, nil
				},
			},
			OnClientError: func(err error) { u.log.Warn("mqtt client error", "err", err) },
		},
	}
	// The connection outlives ctx so shutdown can still publish the final
	// offline status; shutdown closes it with Disconnect.
	cm, err := autopaho.NewConnection(context.WithoutCancel(ctx), cfg)
	if err != nil {
		return fmt.Errorf("uplink: start connection: %w", err)
	}
	u.mu.Lock()
	u.cm = cm
	u.mu.Unlock()
	return nil
}

func statusPtr(s contract.Status) *contract.Status { return &s }

// onConnectionUp runs inside the client and must not block, so the retained
// messages and the subscription go from a goroutine.
func (u *Uplink) onConnectionUp(cm *autopaho.ConnectionManager, _ *paho.Connack) {
	go func() {
		ctx, cancel := context.WithTimeout(u.base(), publishTimeout)
		defer cancel()
		online, err := contract.Marshal(statusPtr(contract.StatusOnline))
		if err == nil {
			err = u.publishVia(ctx, cm, u.scope().Topic(contract.KindStatus), online, true)
		}
		if err != nil {
			u.log.Warn("publish online status failed", "err", err)
			return
		}
		upd := u.UpdateMessage()
		if data, merr := contract.Marshal(&upd); merr != nil {
			u.log.Error("build update message", "err", merr)
		} else if perr := u.publishVia(ctx, cm, u.scope().Topic(contract.KindUpdate), data, true); perr != nil {
			u.log.Warn("publish update failed", "err", perr)
		}
		filter := u.scope().CommandFilter()
		sub, err := cm.Subscribe(ctx, &paho.Subscribe{Subscriptions: []paho.SubscribeOptions{
			{Topic: filter, QoS: 1},
		}})
		if err != nil {
			u.log.Warn("subscribe to commands failed", "err", err)
			return
		}
		for _, rc := range sub.Reasons {
			if rc >= 0x80 {
				rerr := &refusedError{what: "subscribe to " + filter, code: rc}
				u.log.Warn("subscribe to commands refused", "err", rerr)
				u.noteRefusal(filter, rerr)
				return
			}
		}
		u.connected.Store(true)
		u.log.Info("connected to broker", "broker", u.opts.BrokerURL)
		u.wake()
	}()
}

func (u *Uplink) base() context.Context {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.baseCtx
}

func (u *Uplink) publishVia(ctx context.Context, cm *autopaho.ConnectionManager, topic string, payload []byte, retain bool) error {
	resp, err := cm.Publish(ctx, &paho.Publish{Topic: topic, Payload: payload, QoS: 1, Retain: retain})
	// paho reports a refusal as an error and a response carrying the code.
	if resp != nil && resp.ReasonCode >= 0x80 {
		rerr := &refusedError{what: "publish to " + topic, code: resp.ReasonCode}
		u.noteRefusal(topic, rerr)
		return rerr
	}
	if err != nil {
		return err
	}
	u.mu.Lock()
	u.lastPublish = u.now()
	u.mu.Unlock()
	return nil
}

// shutdown announces offline (a clean DISCONNECT does not fire the LWT) and
// closes the connection.
func (u *Uplink) shutdown() {
	u.mu.Lock()
	cm := u.cm
	u.mu.Unlock()
	if cm == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if u.connected.Load() {
		if off, err := contract.Marshal(statusPtr(contract.StatusOffline)); err == nil {
			if err := u.publishVia(ctx, cm, u.scope().Topic(contract.KindStatus), off, true); err != nil {
				u.log.Debug("publish offline status failed", "err", err)
			}
		}
	}
	if err := cm.Disconnect(ctx); err != nil {
		u.log.Debug("disconnect", "err", err)
	}
	u.connected.Store(false)
}

// schedule runs the 15 minute cycle at this device's offset and the 30 second
// housekeeping tick until ctx ends.
func (u *Uplink) schedule(ctx context.Context) {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	next := NextSend(u.opts.DeviceID, u.now())
	for {
		timer := time.NewTimer(max(next.Sub(u.now()), 0))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-tick.C:
			timer.Stop()
			u.checkTimeGate(ctx)
		case <-timer.C:
			u.cycle(ctx)
			next = NextSend(u.opts.DeviceID, u.now())
		}
	}
}

// cycle is one 15 minute round: obs, then tel, then prune.
func (u *Uplink) cycle(ctx context.Context) {
	if _, err := u.obsCycle(ctx); err != nil {
		u.log.Error("obs cycle failed", "err", err)
	}
	if err := u.telCycle(ctx); err != nil {
		u.log.Error("tel cycle failed", "err", err)
	}
	u.prune(ctx)
}

// enqueue stores a message in the outbox and wakes the pump. The outbox is
// the only way a message reaches the broker.
func (u *Uplink) enqueue(ctx context.Context, topic string, payload []byte) error {
	seq, err := u.opts.Store.Enqueue(ctx, topic, payload, u.now())
	if err != nil {
		return err
	}
	if u.opts.DryRun {
		u.log.Info("dry run: message enqueued", "topic", topic, "bytes", len(payload), "outbox_seq", seq)
	}
	return nil
}

// publishMessage marshals, validates and enqueues a non-obs message.
func (u *Uplink) publishMessage(ctx context.Context, topic string, m contract.Message) error {
	data, err := contract.Marshal(m)
	if err != nil {
		return err
	}
	if err := u.enqueue(ctx, topic, data); err != nil {
		return err
	}
	u.wake()
	return nil
}

// Emit queues an event message. detail may be nil.
func (u *Uplink) Emit(ctx context.Context, typ string, detail map[string]any) {
	raw := json.RawMessage(`{}`)
	if len(detail) > 0 {
		b, err := json.Marshal(detail)
		if err != nil {
			u.log.Error("event detail", "type", typ, "err", err)
			return
		}
		raw = b
	}
	ev := &contract.Event{V: contract.Version, DeviceID: u.opts.DeviceID, TS: u.now().UTC().Truncate(time.Second), Type: typ, Detail: raw}
	if err := u.publishMessage(ctx, u.scope().Topic(contract.KindEvent), ev); err != nil {
		u.log.Error("queue event failed", "type", typ, "err", err)
	}
}

// EmitThrottled is Emit with a minimum gap per key, for events a failing
// subsystem would repeat every few seconds (sdr_missing).
func (u *Uplink) EmitThrottled(ctx context.Context, typ, key string, every time.Duration, detail map[string]any) {
	id := typ + "/" + key
	u.gateMu.Lock()
	last, ok := u.lastEmit[id]
	if ok && u.now().Sub(last) < every {
		u.gateMu.Unlock()
		return
	}
	u.lastEmit[id] = u.now()
	u.gateMu.Unlock()
	u.Emit(ctx, typ, detail)
}

// HandleCollectorEvent turns pipeline events into contract events. Only
// stations the owner selected are reported.
func (u *Uplink) HandleCollectorEvent(e collector.Event) {
	if e.Station == nil {
		return
	}
	var typ string
	switch e.Type {
	case collector.EventSensorFound:
		typ = contract.EventSensorFound
	case collector.EventSensorLost:
		typ = contract.EventSensorLost
	default:
		return
	}
	if !u.opts.Config.Get().Stations[e.Station.Key].Selected {
		return
	}
	ctx, cancel := context.WithTimeout(u.base(), 10*time.Second)
	defer cancel()
	u.Emit(ctx, typ, map[string]any{"key": e.Station.Key})
}

// prune applies the outbox policy and publishes one outbox_overflow event per
// overflow episode: the first prune that drops anything starts an episode,
// and it ends at the first prune that drops nothing and is back under the cap.
func (u *Uplink) prune(ctx context.Context) {
	res, err := u.opts.Store.Prune(ctx, u.now(), u.opts.Prune)
	if err != nil {
		u.log.Error("outbox prune failed", "err", err)
		return
	}
	dropped := res.DroppedByAge + res.DroppedEvents + res.DroppedObs
	u.gateMu.Lock()
	start := dropped > 0 && !u.overflowActive
	switch {
	case dropped > 0:
		u.overflowActive = true
	case !res.OverCap:
		u.overflowActive = false
	}
	u.gateMu.Unlock()
	if start {
		u.log.Warn("outbox overflow, oldest entries dropped", "events", res.DroppedEvents, "obs", res.DroppedObs, "aged", res.DroppedByAge)
		u.Emit(ctx, contract.EventOutboxOverflow, map[string]any{
			"dropped": dropped, "dropped_obs": res.DroppedObs,
		})
	}
}

// scope is the topic tree of this device: V2 when it holds a user id.
func (u *Uplink) scope() contract.Scope {
	if u.v1Fallback.Load() {
		return contract.Scope{DeviceID: u.opts.DeviceID}
	}
	return contract.Scope{DeviceID: u.opts.DeviceID, Account: u.opts.Account}
}

// reasonNotAuthorized is the MQTT 5 reason code for a refused topic or login.
const reasonNotAuthorized = 0x87

// refusedError is a broker refusal (a reason code of 0x80 or more).
type refusedError struct {
	what string
	code byte
}

func (e *refusedError) Error() string {
	return fmt.Sprintf("broker refused %s: reason 0x%02x", e.what, e.code)
}

// noteRefusal falls back to the v1 topics when the broker refuses something on
// the V2 tree as not authorized: the connect (it checks the will topic), the
// command subscription or a publish. A refusal on a v1 topic, or any other
// reason, changes nothing. This is how a gateway keeps working if the server's
// V2 rules are not in place yet, or the owner it believes in has changed.
func (u *Uplink) noteRefusal(topic string, err error) {
	var re *refusedError
	if !errors.As(err, &re) || re.code != reasonNotAuthorized {
		return
	}
	if !strings.HasPrefix(topic, contract.TopicPrefixV2+"/") || !u.scope().V2() {
		return
	}
	if !u.v1Fallback.CompareAndSwap(false, true) {
		return
	}
	u.log.Warn("the broker refused the V2 topics, falling back to the v1 topics", "err", err)
	go u.switchToV1()
}

// V1FallbackKey is the store key that remembers a refusal, so a gateway the
// broker keeps refusing does not retry V2 on every start. V2 is tried again
// after V1FallbackFor.
const (
	V1FallbackKey = "v2_refused"
	V1FallbackFor = 24 * time.Hour
)

// switchToV1 moves everything queued for the V2 tree off it and reconnects
// with the v1 will and subscription. Messages that cannot be republished on v1
// are dropped (a v2 obs is a different shape): the observation cursor is
// rewound so the next cycle rebuilds those buckets in the v1 shape.
func (u *Uplink) switchToV1() {
	ctx := u.base()
	if ctx == nil {
		return
	}
	u.connected.Store(false)
	mark := fmt.Sprintf("%s %s", u.opts.Account, u.now().UTC().Format(time.RFC3339))
	if err := u.opts.Store.Set(ctx, V1FallbackKey, mark); err != nil {
		u.log.Warn("could not remember the V2 refusal", "err", err)
	}
	if err := u.dropV2Outbox(ctx); err != nil {
		u.log.Error("move the outbox to the v1 topics failed", "err", err)
	}
	var old *autopaho.ConnectionManager
	for range 20 { // a connect refusal can arrive before Run has stored the manager
		u.mu.Lock()
		old = u.cm
		u.cm = nil
		u.mu.Unlock()
		if old != nil || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if old != nil {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err := old.Disconnect(dctx); err != nil {
			u.log.Debug("disconnect before the v1 fallback", "err", err)
		}
		cancel()
	}
	if err := u.connect(ctx); err != nil {
		u.log.Error("reconnect on the v1 topics failed", "err", err)
	}
}

// dropV2Outbox deletes the queued V2 messages and rewinds the cursor to the
// first dropped observation bucket.
func (u *Uplink) dropV2Outbox(ctx context.Context) error {
	u.buildMu.Lock()
	defer u.buildMu.Unlock()
	items, err := u.opts.Store.Pending(ctx, 100000)
	if err != nil {
		return err
	}
	var drop []int64
	var earliest time.Time
	for _, it := range items {
		if !strings.HasPrefix(it.Topic, contract.TopicPrefixV2+"/") {
			continue
		}
		drop = append(drop, it.Seq)
		if it.Kind != store.KindObs {
			continue
		}
		var m struct {
			Buckets []struct {
				Start time.Time `json:"start"`
			} `json:"buckets"`
		}
		if json.Unmarshal(it.Payload, &m) == nil && len(m.Buckets) > 0 {
			if first := m.Buckets[0].Start; earliest.IsZero() || first.Before(earliest) {
				earliest = first
			}
		}
	}
	if err := u.opts.Store.Ack(ctx, drop...); err != nil {
		return err
	}
	if earliest.IsZero() {
		return nil
	}
	st, err := u.loadState(ctx)
	if err != nil {
		return err
	}
	if earliest.Before(st.BuiltThrough) {
		st.BuiltThrough = earliest
		return u.saveState(ctx, st)
	}
	return nil
}
