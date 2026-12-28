package uplink

import (
	"context"
	"testing"
	"time"

	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/model"
)

const (
	screen = "Screen:1:"
	fiveN1 = "5n1:2:A"
	spare  = "Spare:3:"
)

func sensor(key string, rssi float64, f contract.Fields) contract.Station {
	return contract.Station{Key: key, N: 1, Sig: &contract.Signal{RSSIdB: &rssi}, F: f}
}

// series builds one bucket per entry, five minutes apart. Each entry lists the
// sensors heard in that bucket.
func series(start time.Time, heard ...[]contract.Station) []contract.Bucket {
	out := make([]contract.Bucket, len(heard))
	for i, st := range heard {
		out[i] = contract.Bucket{Start: start.Add(time.Duration(i) * BucketWidth), Stations: st}
	}
	return out
}

func temps(t *testing.T, recs []contract.Record) []float64 {
	t.Helper()
	out := make([]float64, len(recs))
	for i := range recs {
		out[i] = -1
		if recs[i].F.TempC != nil {
			out[i] = *recs[i].F.TempC.Avg
		}
	}
	return out
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

var fallbackStart = time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)

func screenCfg() config.Config {
	return config.Config{Composite: map[string]string{"temperature": screen, "pressure": screen}}
}

func TestStaleChosenSensorHandsOverAndTakesBack(t *testing.T) {
	both := []contract.Station{
		sensor(screen, -60, contract.Fields{TempC: gauge(10), PressureStationHPa: gauge(1012)}),
		sensor(fiveN1, -70, contract.Fields{TempC: gauge(20), HumidityPct: gauge(78)}),
	}
	only := []contract.Station{sensor(fiveN1, -70, contract.Fields{TempC: gauge(20), HumidityPct: gauge(78)})}
	// Screen heard in bucket 0, silent for buckets 1 to 7, back in bucket 8.
	recs := combineBuckets(screenCfg(), series(fallbackStart, both, only, only, only, only, only, only, only, both), nil,
		fallbackStart.Add(time.Hour), false, true)
	// Buckets 1 and 2 follow the last frame by less than the stale window: a
	// gap, not a swap. -1 marks a gap.
	want := []float64{10, -1, -1, 20, 20, 20, 20, 20, 10}
	if got := temps(t, recs); !equal(got, want) {
		t.Fatalf("temperature by bucket = %v, want %v", got, want)
	}
	// Nothing else reports pressure, so it stays out while the screen is silent.
	if recs[4].F.PressureStationHPa != nil {
		t.Errorf("pressure has no stand-in and must be left out: %+v", recs[4].F.PressureStationHPa)
	}
	if recs[4].F.HumidityPct == nil {
		t.Errorf("humidity from its only sensor must be kept")
	}
	if got := recs[0].Src["temp_c"]; got != screen {
		t.Errorf("src of a normal bucket = %q, want the chosen sensor", got)
	}
}

// The normal cycle builds one to three buckets, so whether the chosen sensor
// is stale has to come from the buckets before the range.
func TestShortRangeUsesTheBucketsBeforeIt(t *testing.T) {
	only := []contract.Station{sensor(fiveN1, -70, contract.Fields{TempC: gauge(20)})}
	withScreen := []contract.Station{sensor(screen, -60, contract.Fields{TempC: gauge(10)})}
	rng := series(fallbackStart, only)
	now := fallbackStart.Add(10 * time.Minute)
	cases := []struct {
		name  string
		prior []contract.Bucket
		want  float64
	}{
		{"heard one bucket before: a gap", series(fallbackStart.Add(-BucketWidth), withScreen), -1},
		{"heard two buckets before: a gap", series(fallbackStart.Add(-2*BucketWidth), withScreen), -1},
		{"last heard a full window before: stand-in", series(fallbackStart.Add(-staleAfter), withScreen), 20},
		{"not heard before: stand-in", series(fallbackStart.Add(-BucketWidth), only), 20},
	}
	for _, c := range cases {
		recs := combineBuckets(screenCfg(), rng, c.prior, now, true, true)
		if len(recs) != 1 {
			t.Fatalf("%s: got %d records, want 1 (prior buckets must not become records)", c.name, len(recs))
		}
		if got := temps(t, recs)[0]; got != c.want {
			t.Errorf("%s: temperature = %v, want %v", c.name, got, c.want)
		}
	}
}

// Combined is what the relay reads. A one bucket request must look at the
// stored buckets before it, and give the same answer as a longer request.
func TestCombinedLoadsTheStaleWindowFromTheStore(t *testing.T) {
	r := newRig(t, fallbackStart)
	ctx := context.Background()
	if _, err := r.cfg.Update(func(c *config.Config) error {
		c.Stations[screen] = config.Station{Selected: true, Name: "Screen"}
		c.Composite = map[string]string{"temperature": screen}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	temp := func(key string, i int, v float64) model.Bucket {
		return model.Bucket{Start: fallbackStart.Add(time.Duration(i) * BucketWidth), StationKey: key, N: 1,
			Fields: map[string]model.Aggregate{model.FieldTempC: {Kind: model.KindGauge, N: 1, Avg: v, Min: v, Max: v}}}
	}
	// The roof sensor reports in every bucket, the screen only in the first.
	bs := []model.Bucket{temp(screen, 0, 10)}
	for i := range 5 {
		bs = append(bs, temp(stationKey, i, 20))
	}
	if err := r.store.WriteRollups(ctx, bs); err != nil {
		t.Fatal(err)
	}
	at := func(i int) time.Time { return fallbackStart.Add(time.Duration(i) * BucketWidth) }
	whole, err := Combined(ctx, r.store, r.cfg.Get(), at(0), at(5))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := temps(t, whole), []float64{10, -1, -1, 20, 20}; !equal(got, want) {
		t.Fatalf("whole range = %v, want %v", got, want)
	}
	for i := range 5 {
		one, err := Combined(ctx, r.store, r.cfg.Get(), at(i), at(i+1))
		if err != nil {
			t.Fatal(err)
		}
		if got := temps(t, one); len(got) != 1 || got[0] != temps(t, whole)[i] {
			t.Errorf("bucket %d alone = %v, want %v as in the whole range", i, got, temps(t, whole)[i])
		}
	}
}

func TestStandInPrefersMoreFieldsThenSignal(t *testing.T) {
	cfg := config.Config{Composite: map[string]string{"wind": screen, "temperature": screen}}
	b := series(fallbackStart, []contract.Station{
		// Strongest signal but only wind speed.
		sensor(spare, -40, contract.Fields{WindSpeedMS: gauge(9), TempC: gauge(30)}),
		// Weaker, but speed and direction.
		sensor(fiveN1, -80, contract.Fields{WindSpeedMS: gauge(3), WindDirDeg: &contract.Direction{Vec: 180}, TempC: gauge(20)}),
	})
	r := combineBuckets(cfg, b, nil, fallbackStart.Add(10*time.Minute), true, true)[0]
	if r.F.WindSpeedMS == nil || *r.F.WindSpeedMS.Avg != 3 || r.F.WindDirDeg == nil {
		t.Errorf("wind must come whole from the sensor with more of the group: %+v", r.F)
	}
	// Both carry the one temperature field, so signal decides.
	if r.F.TempC == nil || *r.F.TempC.Avg != 30 {
		t.Errorf("temperature must come from the stronger signal: %+v", r.F.TempC)
	}
	if r.Src["wind_speed_ms"] != fiveN1 || r.Src["temp_c"] != spare {
		t.Errorf("src must name the stand-ins: %v", r.Src)
	}
}

func TestAmbiguousGroupStillLeftOutWithoutAChoice(t *testing.T) {
	b := series(fallbackStart, []contract.Station{
		sensor(spare, -40, contract.Fields{TempC: gauge(30)}),
		sensor(fiveN1, -80, contract.Fields{TempC: gauge(20)}),
	})
	r := combineBuckets(config.Config{}, b, nil, fallbackStart.Add(10*time.Minute), true, true)[0]
	if r.F.TempC != nil {
		t.Errorf("no owner choice and two candidates: must be left out, got %v", *r.F.TempC.Avg)
	}
}
