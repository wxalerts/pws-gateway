package uplink

import (
	"testing"
	"time"

	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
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
	for i, r := range recs {
		out[i] = -1
		if r.F.TempC != nil {
			out[i] = *r.F.TempC.Avg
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
	recs := combineBuckets(screenCfg(), series(fallbackStart, both, only, only, only, only, only, only, only, both),
		fallbackStart.Add(time.Hour), false, true)
	// Buckets 1 and 2 follow the last frame and 6 and 7 precede the next by
	// less than the stale window: a gap, not a swap. -1 marks a gap.
	want := []float64{10, -1, -1, 20, 20, 20, -1, -1, 10}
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

func TestChosenSensorSilentForTheWholeRange(t *testing.T) {
	only := []contract.Station{sensor(fiveN1, -70, contract.Fields{TempC: gauge(20)})}
	recs := combineBuckets(screenCfg(), series(fallbackStart, only, only, only), fallbackStart.Add(15*time.Minute), true, true)
	if got, want := temps(t, recs), []float64{20, 20, 20}; !equal(got, want) {
		t.Fatalf("temperature by bucket = %v, want %v", got, want)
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
	r := combineBuckets(cfg, b, fallbackStart.Add(10*time.Minute), true, true)[0]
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
	r := combineBuckets(config.Config{}, b, fallbackStart.Add(10*time.Minute), true, true)[0]
	if r.F.TempC != nil {
		t.Errorf("no owner choice and two candidates: must be left out, got %v", *r.F.TempC.Avg)
	}
}
