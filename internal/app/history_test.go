package app

import (
	"math"
	"testing"
	"time"

	"github.com/wxalerts/pws-gateway/internal/model"
)

func TestMergeBuckets(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	bucket := func(at time.Duration, temp, gust, dir, rain float64) model.Bucket {
		return model.Bucket{Start: t0.Add(at), Fields: map[string]model.Aggregate{
			"temp_c":       {Kind: model.KindGauge, N: 1, Avg: temp, Max: temp},
			"wind_gust_ms": {Kind: model.KindGauge, N: 1, Avg: gust, Max: gust},
			"wind_dir_deg": {Kind: model.KindDirection, N: 1, Avg: dir, Vec: 1},
			"rain_mm":      {Kind: model.KindCounter, N: 1, Sum: rain, Last: 100},
		}}
	}
	got := mergeBuckets([]model.Bucket{
		bucket(0, 10, 3, 350, 0.25),
		bucket(5*time.Minute, 20, 9, 10, 0.5),
		bucket(15*time.Minute, 30, 1, 90, 0),
	}, 15*time.Minute)

	if len(got) != 2 {
		t.Fatalf("points = %d, want 2", len(got))
	}
	f := got[0].F
	if f["temp_c"] != 15 || f["wind_gust_ms"] != 9 || f["rain_mm"] != 0.75 {
		t.Errorf("first point = %v", f)
	}
	if d := f["wind_dir_deg"]; math.Min(d, 360-d) > 0.001 {
		t.Errorf("direction = %v, want north", d)
	}
}
