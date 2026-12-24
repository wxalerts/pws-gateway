package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/uplink"
)

const publishTimeout = 30 * time.Second

type fleetConfig struct {
	Broker      string
	Devices     int
	Duration    time.Duration
	Speed       float64
	ConnectRate float64
	Secret      string
	Account     string
}

func (c fleetConfig) validate() error {
	if c.Devices < 1 || c.Duration <= 0 || c.Speed <= 0 || c.ConnectRate <= 0 {
		return errors.New("need -devices >= 1 and -duration, -speed and -connect-rate > 0")
	}
	if c.Account != "" && !contract.ValidAccount(c.Account) {
		return errors.New("-account is not a valid account segment")
	}
	return nil
}

func deviceID(i int) string { return fmt.Sprintf("d_sim%06d", i) }

// password derives a device's login from the seed, so the broker's user list
// and a later run agree without a stored secret per device.
func password(secret, id string) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write([]byte(id))
	return hex.EncodeToString(m.Sum(nil)[:16])
}

type fleet struct {
	cfg    fleetConfig
	broker *url.URL
	stats  *stats
	epoch  time.Time
}

func newFleet(cfg fleetConfig) (*fleet, error) {
	u, err := url.Parse(cfg.Broker)
	if err != nil {
		return nil, err
	}
	return &fleet{cfg: cfg, broker: u, stats: newStats(cfg.Devices), epoch: time.Now()}, nil
}

// now is the simulated time: real time from the start, times the speed.
func (f *fleet) now() time.Time {
	return f.epoch.Add(time.Duration(float64(time.Since(f.epoch)) * f.cfg.Speed)).UTC()
}

// sleepUntil waits for a simulated instant and reports false when ctx ends.
func (f *fleet) sleepUntil(ctx context.Context, at time.Time) bool {
	d := time.Duration(float64(at.Sub(f.now())) / f.cfg.Speed)
	select {
	case <-ctx.Done():
		return false
	case <-time.After(max(d, 0)):
		return true
	}
}

func (f *fleet) run(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, f.cfg.Duration)
	defer cancel()
	gap := time.NewTicker(max(time.Duration(float64(time.Second)/f.cfg.ConnectRate), time.Microsecond))
	defer gap.Stop()
	var wg sync.WaitGroup
	for i := range f.cfg.Devices {
		select {
		case <-ctx.Done():
		case <-gap.C:
			wg.Go(func() { f.device(ctx, i) })
		}
	}
	wg.Wait()
}

// device is one gateway: it connects with its own login, announces itself and
// sends one obs and one tel per cycle at its hash offset.
func (f *fleet) device(ctx context.Context, i int) {
	id := deviceID(i)
	scope := contract.Scope{DeviceID: id, Account: f.cfg.Account}
	online, offline := statusPayload(contract.StatusOnline), statusPayload(contract.StatusOffline)
	statusTopic := scope.Topic(contract.KindStatus)
	first := true
	cm, err := autopaho.NewConnection(context.WithoutCancel(ctx), autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{f.broker},
		KeepAlive:                     60,
		CleanStartOnInitialConnection: true,
		ConnectUsername:               id,
		ConnectPassword:               []byte(password(f.cfg.Secret, id)),
		ConnectTimeout:                15 * time.Second,
		ReconnectBackoff:              func(n int) time.Duration { return uplink.Backoff(n, rand.Float64) }, // #nosec G404 (jitter)
		WillMessage:                   &paho.WillMessage{Topic: statusTopic, Payload: offline, QoS: 1, Retain: true},
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			f.stats.up(first)
			first = false
			go func() {
				pctx, cancel := context.WithTimeout(ctx, publishTimeout)
				defer cancel()
				bestEffort(cm.Publish(pctx, &paho.Publish{Topic: statusTopic, Payload: online, QoS: 1, Retain: true}))
			}()
		},
		OnConnectionDown: func() bool { f.stats.down(); return true },
		OnConnectError:   func(error) { f.stats.connectError() },
		ClientConfig:     paho.ClientConfig{ClientID: id},
	})
	if err != nil {
		f.stats.connectError()
		return
	}
	defer func() {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		bestEffort(cm.Publish(dctx, &paho.Publish{Topic: statusTopic, Payload: offline, QoS: 1, Retain: true}))
		bestEffortErr(cm.Disconnect(dctx))
	}()
	if cm.AwaitConnection(ctx) != nil {
		return
	}
	started := f.now()
	for seq := uint64(1); ; seq++ {
		at := uplink.NextSend(id, f.now())
		if !f.sleepUntil(ctx, at) {
			return
		}
		f.publish(ctx, cm, scope.Topic(contract.KindObs), obsPayload(id, f.cfg.Account != "", seq, at))
		// The device's own pace between messages, which keeps it under the
		// server's 4 a minute.
		if !f.sleepUntil(ctx, f.now().Add(uplink.ReplayInterval)) {
			return
		}
		f.publish(ctx, cm, scope.Topic(contract.KindTel), telPayload(id, at, at.Sub(started)))
	}
}

func (f *fleet) publish(ctx context.Context, cm *autopaho.ConnectionManager, topic string, msg contract.Message) {
	data, err := contract.Marshal(msg)
	if err != nil {
		f.stats.published(0, 0, err)
		return
	}
	pctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	sent := time.Now()
	resp, err := cm.Publish(pctx, &paho.Publish{Topic: topic, Payload: data, QoS: 1})
	if err == nil && resp != nil && resp.ReasonCode >= 0x80 {
		err = fmt.Errorf("refused: reason 0x%02x", resp.ReasonCode)
	}
	if err != nil && ctx.Err() != nil {
		return
	}
	f.stats.published(len(data), time.Since(sent), err)
}

// bestEffort and bestEffortErr drop the result of a status publish or a
// disconnect: a failure there is not part of what the load test measures.
func bestEffort(_ *paho.PublishResponse, _ error) {}

func bestEffortErr(error) {}
