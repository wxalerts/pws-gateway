package collector

import (
	"context"
	"time"
)

// Run consumes src until it closes or ctx ends, then flushes open buckets
// and stations to the store. Stations saved by an earlier run are restored
// first, marked lost until heard.
func (p *Pipeline) Run(ctx context.Context, src Source) error {
	if p.cfg.Store != nil {
		if sts, err := p.cfg.Store.Stations(ctx); err != nil {
			p.log.Error("restore stations failed", "err", err)
		} else {
			p.tracker.Restore(sts)
			p.restored.Store(true)
		}
	} else {
		p.restored.Store(true)
	}
	var tick <-chan time.Time
	if p.cfg.TickEvery > 0 {
		t := time.NewTicker(p.cfg.TickEvery)
		defer t.Stop()
		tick = t.C
	}
	lines := src.Lines()
	for {
		select {
		case <-ctx.Done():
			p.Shutdown()
			return ctx.Err()
		case line, ok := <-lines:
			if !ok {
				p.Shutdown()
				return nil
			}
			p.Ingest(ctx, line)
		case <-tick:
			p.Tick(ctx, p.cfg.Now())
		}
	}
}

// Restored reports that the stored stations have been loaded.
func (p *Pipeline) Restored() bool { return p.restored.Load() }
