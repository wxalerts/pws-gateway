// Command fleetsim connects many simulated gateways to a test broker, so the
// server side and the send jitter can be exercised before real devices exist.
//
//	fleetsim -devices 10000 -secret SEED -users users.csv # write the logins, then exit
//	fleetsim -devices 10000 -secret SEED -duration 30m  # two full send cycles
//	fleetsim -devices 500 -duration 2m -speed 15        # a 15 minute cycle each minute
//
// See README.md in this directory.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/signal"
	"time"
)

// localSecret seeds the passwords only for a broker on this machine.
const localSecret = "fleetsim"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fleetsim:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		cfg         fleetConfig
		users       string
		allowRemote bool
		every       time.Duration
	)
	flag.StringVar(&cfg.Broker, "broker", "mqtt://127.0.0.1:1883", "test broker URL (mqtt, mqtts, ws or wss)")
	flag.IntVar(&cfg.Devices, "devices", 100, "number of simulated devices")
	flag.DurationVar(&cfg.Duration, "duration", 30*time.Minute, "how long to run after the first connect")
	flag.Float64Var(&cfg.Speed, "speed", 1, "schedule speed factor: 15 fits a 15 minute cycle in a minute")
	flag.Float64Var(&cfg.ConnectRate, "connect-rate", 200, "new connections per second while starting")
	flag.StringVar(&cfg.Secret, "secret", "", "seed for the per-device passwords (required with -users or -allow-remote)")
	flag.StringVar(&cfg.Account, "account", "fzeetsim2345", "account segment for V2 topics, empty for v1 topics")
	flag.StringVar(&users, "users", "", "write user_id,password,is_superuser rows to this file and exit")
	flag.BoolVar(&allowRemote, "allow-remote", false, "allow a broker that is not on this machine")
	flag.DurationVar(&every, "report", 10*time.Second, "time between progress lines")
	flag.Parse()

	if err := cfg.validate(); err != nil {
		return err
	}
	if every <= 0 {
		return errors.New("-report must be positive")
	}
	if cfg.Secret == "" {
		if users != "" || allowRemote {
			return errors.New("-secret is required with -users or -allow-remote")
		}
		cfg.Secret = localSecret
	}
	if users != "" {
		return writeUsers(users, cfg)
	}
	if err := checkBroker(cfg.Broker, allowRemote); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	f, err := newFleet(cfg)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.run(ctx)
	}()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			fmt.Fprintln(os.Stderr, f.stats.line())
		case <-done:
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(f.stats.report())
		}
	}
}

// checkBroker keeps a load test off a shared broker unless asked for by name.
func checkBroker(raw string, allowRemote bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("bad -broker: %w", err)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("bad -broker: no host")
	}
	if ip := net.ParseIP(host); allowRemote || host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("%s is not this machine; pass -allow-remote only for a broker you may load test", host)
}

func writeUsers(path string, cfg fleetConfig) (err error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 (the operator names the file)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err = fmt.Fprintln(out, "user_id,password,is_superuser"); err != nil {
		return err
	}
	for i := range cfg.Devices {
		id := deviceID(i)
		if _, err = fmt.Fprintf(out, "%s,%s,false\n", id, password(cfg.Secret, id)); err != nil {
			return err
		}
	}
	return nil
}
