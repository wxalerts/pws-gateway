package uplink

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
)

const sizeAccount = "abcdefgh2345"

func sizeGauge(rnd *rand.Rand, base, spread, step float64) *contract.Gauge {
	const n = 18
	var sum float64
	lo, hi := base+spread, base-spread
	for range n {
		v := float64(int((base+(rnd.Float64()*2-1)*spread)/step)) * step
		sum += v
		lo, hi = min(lo, v), max(hi, v)
	}
	avg := sum / n
	return &contract.Gauge{Avg: &avg, Min: &lo, Max: &hi}
}

func sizeStation(rnd *rand.Rand, i int, raw bool) contract.Station {
	alt, wind := 31.0, 4.5
	rssi, snr := -10-rnd.Float64(), 9+rnd.Float64()
	st := contract.Station{
		Key: fmt.Sprintf("Fineoffset-WS90:%d:", 10000+i), N: 34,
		Meta: &contract.StationMeta{AltM: &alt, WindHeightM: &wind},
		Sig:  &contract.Signal{RSSIdB: &rssi, SNRdB: &snr},
		F: contract.Fields{
			TempC: sizeGauge(rnd, 18, 1, 0.1), HumidityPct: sizeGauge(rnd, 61, 2, 1),
			PressureStationHPa: sizeGauge(rnd, 1012, 1, 0.1), WindSpeedMS: sizeGauge(rnd, 4, 2, 0.1),
			WindGustMS: sizeGauge(rnd, 7, 3, 0.1), WindDirDeg: &contract.Direction{Vec: rnd.Float64() * 359},
			RainMM: &contract.Counter{Sum: 0.254}, UVIndex: sizeGauge(rnd, 4, 1, 0.1),
			LightLux: sizeGauge(rnd, 54000, 4000, 10), SolarWM2: sizeGauge(rnd, 430, 30, 0.1),
			LightningCount: &contract.Counter{Sum: 3}, LightningKM: sizeGauge(rnd, 12, 4, 1),
			BatteryOK: &contract.Flag{Last: 1},
		},
	}
	if raw {
		st.Raw = json.RawMessage(`{"battery_mV":3180,"data":"3fff000000----0000","firmware":160,"flags":130,"freq1":914.98,"freq2":915.03,"mic":"CRC","mod":"FSK","noise":-19.2,"supercap_V":5.1}`)
	}
	return st
}

// TestOutboxSizing measures the outbox policy (issue 4) on the real message
// builder: a day offline, one obs message and one tel message every 15
// minutes, every canonical field present. The limits asserted are the ones
// docs/contract/mqtt-v1-draft.md states.
func TestOutboxSizing(t *testing.T) {
	const capBytes, days = 25 << 20, 14
	for _, v2 := range []bool{false, true} {
		for _, stations := range []int{1, 3, 10} {
			for _, raw := range []bool{false, true} {
				shape := "v1"
				if v2 {
					shape = "v2"
				}
				t.Run(fmt.Sprintf("%s/%d_stations/raw_%t", shape, stations, raw), func(t *testing.T) {
					t.Parallel()
					ctx := context.Background()
					r := newRig(t, t0)
					if _, err := r.cfg.Update(func(c *config.Config) error {
						c.Composite = map[string]string{}
						for i, g := range config.GroupNames {
							c.Composite[g] = fmt.Sprintf("Fineoffset-WS90:%d:", 10000+i%stations)
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					u := r.uplink(func(o *Options) {
						if v2 {
							o.Account = sizeAccount
						}
					})
					rnd := rand.New(rand.NewSource(1))
					var obsBytes int64
					var largest int
					for tick := range 96 {
						now := t0.Add(time.Duration(tick+1) * Interval)
						r.clock.Set(now)
						var buckets []contract.Bucket
						for b := range NormalBuckets {
							bk := contract.Bucket{Start: now.Add(-Interval + time.Duration(b)*BucketWidth)}
							for i := range stations {
								bk.Stations = append(bk.Stations, sizeStation(rnd, i, raw))
							}
							buckets = append(buckets, bk)
						}
						st, err := u.loadState(ctx)
						if err != nil {
							t.Fatal(err)
						}
						if _, err := u.emitObs(ctx, st, buckets, now, true); err != nil {
							t.Fatal(err)
						}
						if err := u.telCycle(ctx); err != nil {
							t.Fatal(err)
						}
					}
					items, err := r.store.Pending(ctx, 1000)
					if err != nil {
						t.Fatal(err)
					}
					var total int64
					for _, it := range items {
						total += int64(len(it.Payload))
						if it.Kind == "obs" {
							obsBytes += int64(len(it.Payload))
							largest = max(largest, len(it.Payload))
						}
					}
					if len(items) != 192 {
						t.Fatalf("a day offline queued %d messages, want 192", len(items))
					}
					perBucket := obsBytes / 288
					toCap := float64(capBytes) / float64(total)
					drain := time.Duration(len(items)*days) * ReplayInterval
					t.Logf("%5d B/bucket  largest obs %6d B  %6.2f MB in %d days  cap reached after %5.1f days  %d messages drain in %s",
						perBucket, largest, float64(total)*days/(1<<20), days, toCap, len(items)*days, drain)
					if toCap < 1 {
						t.Errorf("one protected day (%d bytes) does not fit the cap", total)
					}
					if stations == 1 && toCap < days {
						t.Errorf("a single station reaches the cap after %.1f days, want %d", toCap, days)
					}
				})
			}
		}
	}
}
