package homeassistant

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

func TestPublishAndRemove(t *testing.T) {
	broker := mqtt.New(&mqtt.Options{InlineClient: true})
	if err := broker.AddHook(new(auth.AllowHook), nil); err != nil {
		t.Fatal(err)
	}
	l := listeners.NewTCP(listeners.Config{ID: "t", Address: "127.0.0.1:0"})
	if err := broker.AddListener(l); err != nil {
		t.Fatal(err)
	}
	go func() { _ = broker.Serve() }()
	t.Cleanup(func() { _ = broker.Close() })

	var mu sync.Mutex
	got := map[string]string{}
	err := broker.Subscribe("#", 1, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
		mu.Lock()
		defer mu.Unlock()
		got[pk.TopicName] = string(pk.Payload)
	})
	if err != nil {
		t.Fatal(err)
	}

	enabled := true
	p := New(Options{
		Settings: func() Settings {
			mu.Lock()
			defer mu.Unlock()
			return Settings{Enabled: enabled, BrokerURL: "mqtt://" + l.Address()}
		},
		Stations: func() []Station {
			return []Station{{
				Key: "Acurite-5n1:1:A", Model: "Acurite-5n1",
				Fields: []string{"temp_c", "rain_mm"}, Values: map[string]float64{"temp_c": 4.5},
			}}
		},
		StateFile: filepath.Join(t.TempDir(), "ha.json"),
		Interval:  20 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			yes := ok()
			mu.Unlock()
			if yes {
				return
			}
		}
		t.Fatalf("timed out waiting for %s: %v", what, got)
	}
	find := func(suffix string) (string, bool) {
		for topic, payload := range got {
			if strings.HasSuffix(topic, suffix) {
				return payload, true
			}
		}
		return "", false
	}
	wait("discovery and state", func() bool {
		cfg, ok := find("/temp_c/config")
		state, okState := find("/Acurite_5n1_1_A")
		return ok && okState && strings.Contains(cfg, `"device_class":"temperature"`) && state == `{"temp_c":4.5}`
	})
	mu.Lock()
	if _, ok := find("/rain_mm/config"); ok {
		t.Error("a field with no value was announced")
	}
	enabled = false
	mu.Unlock()
	wait("removal", func() bool {
		cfg, ok := find("/temp_c/config")
		return ok && cfg == ""
	})
}
