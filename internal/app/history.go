package app

import (
	"context"
	"math"
	"time"

	"github.com/wxalerts/pws-gateway/internal/aggregate"
	"github.com/wxalerts/pws-gateway/internal/model"
	"github.com/wxalerts/pws-gateway/internal/store"
	"github.com/wxalerts/pws-gateway/internal/web"
)

// historySource serves web.HistorySource from the stored rollups.
type historySource struct{ store *store.Store }

func (h historySource) History(ctx context.Context, station string, since, until time.Time, step time.Duration) ([]web.Reading, error) {
	buckets, err := h.store.Rollups(ctx, station, since, until)
	if err != nil {
		return nil, err
	}
	return mergeBuckets(buckets, step), nil
}

type fieldSum struct {
	kind         model.Kind
	n            int
	sum, sx, sy  float64
	peak, latest float64
}

// mergeBuckets folds rollups, oldest first, into points step apart: gauges
// average, gusts keep the peak, directions average as vectors and counters add.
func mergeBuckets(buckets []model.Bucket, step time.Duration) []web.Reading {
	var out []web.Reading
	var start time.Time
	sums := map[string]*fieldSum{}
	flush := func() {
		f := map[string]float64{}
		for name, s := range sums {
			switch {
			case s.kind == model.KindFlag:
				f[name] = s.latest
			case s.n == 0:
			case s.kind == model.KindCounter:
				f[name] = s.sum
			case s.kind == model.KindDirection:
				f[name] = aggregate.VectorMean(s.sx, s.sy)
			case name == "wind_gust_ms":
				f[name] = s.peak
			default:
				f[name] = s.sum / float64(s.n)
			}
		}
		if len(f) > 0 {
			out = append(out, web.Reading{TS: start, F: f})
		}
		clear(sums)
	}
	for _, b := range buckets {
		if t := b.Start.UTC().Truncate(step); !t.Equal(start) {
			flush()
			start = t
		}
		for name, a := range b.Fields {
			s := sums[name]
			if s == nil {
				s = &fieldSum{kind: a.Kind, peak: math.Inf(-1)}
				sums[name] = s
			}
			s.n += a.N
			s.latest = a.Last
			switch a.Kind {
			case model.KindCounter:
				s.sum += a.Sum
			case model.KindDirection:
				weight := a.Vec * float64(a.N)
				s.sx += weight * math.Cos(a.Avg*math.Pi/180)
				s.sy += weight * math.Sin(a.Avg*math.Pi/180)
			default:
				s.sum += a.Avg * float64(a.N)
				s.peak = math.Max(s.peak, a.Max)
			}
		}
	}
	flush()
	return out
}
