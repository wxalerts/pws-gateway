package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/uplink"
)

// deviceAuth is the server's rule: each device has its own login and may only
// publish under its own topics.
type deviceAuth struct {
	mqtt.HookBase
	secret string
}

func (h *deviceAuth) ID() string { return "device-auth" }
func (h *deviceAuth) Provides(b byte) bool {
	return bytes.Contains([]byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck}, []byte{b})
}
func (h *deviceAuth) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	id := string(pk.Connect.Username)
	return id == cl.ID && string(pk.Connect.Password) == password(h.secret, id)
}
func (h *deviceAuth) OnACLCheck(cl *mqtt.Client, topic string, _ bool) bool {
	p, err := contract.ParseTopic(topic)
	return err == nil && p.DeviceID == cl.ID
}

type message struct {
	topic string
	body  []byte
}

func broker(t *testing.T, secret string) (string, func() []message) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := mqtt.New(&mqtt.Options{InlineClient: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := srv.AddHook(&deviceAuth{secret: secret}, nil); err != nil {
		t.Fatal(err)
	}
	if err := srv.AddListener(listeners.NewNet("t", ln)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []message
	for i, filter := range []string{"pws/#", "V2/#"} {
		if err := srv.Subscribe(filter, i+1, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, message{pk.TopicName, bytes.Clone(pk.Payload)})
		}); err != nil {
			t.Fatal(err)
		}
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close() })
	return "mqtt://" + ln.Addr().String(), func() []message {
		mu.Lock()
		defer mu.Unlock()
		return append([]message(nil), got...)
	}
}

func TestFleetSendsOneCyclePerDevice(t *testing.T) {
	for _, account := range []string{"", "fzeetsim2345"} {
		t.Run("account="+account, func(t *testing.T) {
			t.Parallel()
			url, got := broker(t, "s")
			// 15 simulated minutes in 6 seconds, with a margin.
			cfg := fleetConfig{Broker: url, Devices: 40, Duration: 8 * time.Second, Speed: 150, ConnectRate: 1000, Secret: "s", Account: account}
			f, err := newFleet(cfg)
			if err != nil {
				t.Fatal(err)
			}
			f.run(context.Background())
			r := f.stats.report()
			if r.Connects != 40 || r.ConnectErrors != 0 || r.Failed != 0 {
				t.Fatalf("report %+v", r)
			}
			obs, tel := map[string]int{}, map[string]int{}
			for _, m := range got() {
				p, err := contract.ParseTopic(m.topic)
				if err != nil {
					t.Fatalf("%s: %v", m.topic, err)
				}
				if p.Account != account {
					t.Fatalf("topic %s, want account %q", m.topic, account)
				}
				switch p.Kind {
				case contract.KindObs:
					kind := contract.KindObs
					if account != "" {
						kind = contract.KindObs2
					}
					if err := contract.Validate(kind, m.body); err != nil {
						t.Fatalf("obs: %v", err)
					}
					obs[p.DeviceID]++
				case contract.KindTel:
					if err := contract.Validate(contract.KindTel, m.body); err != nil {
						t.Fatalf("tel: %v", err)
					}
					tel[p.DeviceID]++
				}
			}
			if len(obs) != 40 || len(tel) < 35 {
				t.Fatalf("obs from %d devices, tel from %d", len(obs), len(tel))
			}
			for id, n := range obs {
				if n > 2 {
					t.Errorf("%s sent %d obs in about one cycle", id, n)
				}
			}
		})
	}
}

func TestWrongSecretIsCountedNotSent(t *testing.T) {
	url, got := broker(t, "right")
	f, err := newFleet(fleetConfig{Broker: url, Devices: 3, Duration: time.Second, Speed: 1000, ConnectRate: 1000, Secret: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	f.run(context.Background())
	if r := f.stats.report(); r.Connects != 0 || r.ConnectErrors < 3 || r.Acknowledged != 0 {
		t.Fatalf("report %+v", r)
	}
	if n := len(got()); n != 0 {
		t.Fatalf("%d messages reached the broker", n)
	}
}

// TestJitterSpreadsTheFleet checks the load the schedule puts on the server:
// 10,000 devices over 900 seconds is 11.1 a second on average.
func TestJitterSpreadsTheFleet(t *testing.T) {
	per := map[time.Duration]int{}
	for i := range 10000 {
		per[uplink.Offset(deviceID(i))]++
	}
	busiest := 0
	for _, n := range per {
		busiest = max(busiest, n)
	}
	if len(per) < 890 || busiest > 35 {
		t.Fatalf("%d of 900 seconds used, busiest has %d devices", len(per), busiest)
	}
}

func TestBrokerMustBeLocal(t *testing.T) {
	for _, ok := range []string{"mqtt://127.0.0.1:1883", "mqtt://localhost:1883", "ws://[::1]:8083/mqtt"} {
		if err := checkBroker(ok, false); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	const remote = "mqtts://mqtt.example.org:8883"
	if checkBroker(remote, false) == nil {
		t.Error("a remote broker was accepted without -allow-remote")
	}
	if err := checkBroker(remote, true); err != nil {
		t.Error(err)
	}
}

func TestUsersFileMatchesTheLogins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.csv")
	if err := writeUsers(path, fleetConfig{Devices: 2, Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 || lines[2] != "d_sim000001,"+password("s", "d_sim000001")+",false" {
		t.Fatalf("users file: %q", lines)
	}
}
