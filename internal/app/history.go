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
	// A day at a time: the store has one connection and the Pi little memory,
	// so a long range must not be held in either.
	m := newMerger(step)
	for from := since; from.Before(until); from = from.Add(historyChunk) {
		to := from.Add(historyChunk)
		if to.After(until) {
			to = until
		}
		buckets, err := h.store.Rollups(ctx, station, from, to)
		if err != nil {
			return nil, err
		}
		m.add(buckets)
	}
	return m.done(), nil
}

const historyChunk = 24 * time.Hour

type fieldSum struct {
	kind         model.Kind
	n            int
	sum, sx, sy  float64
	peak, latest float64
}

// merger folds rollups, oldest first, into points step apart: gauges average,
// gusts keep the peak, directions average as vectors and counters add.
type merger struct {
	step  time.Duration
	start time.Time
	sums  map[string]*fieldSum
	out   []web.Reading
}

func newMerger(step time.Duration) *merger {
	return &merger{step: step, sums: map[string]*fieldSum{}}
}

func (m *merger) flush() {
	f := map[string]float64{}
	for name, s := range m.sums {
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
		m.out = append(m.out, web.Reading{TS: m.start, F: f})
	}
	clear(m.sums)
}

func (m *merger) add(buckets []model.Bucket) {
	for i := range buckets {
		b := &buckets[i]
		if t := b.Start.UTC().Truncate(m.step); !t.Equal(m.start) {
			m.flush()
			m.start = t
		}
		for name, a := range b.Fields {
			s := m.sums[name]
			if s == nil {
				s = &fieldSum{kind: a.Kind, peak: math.Inf(-1)}
				m.sums[name] = s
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
}

func (m *merger) done() []web.Reading {
	m.flush()
	return m.out
}

// mergeBuckets is the merger over one slice.
func mergeBuckets(buckets []model.Bucket, step time.Duration) []web.Reading {
	m := newMerger(step)
	m.add(buckets)
	return m.done()
}
