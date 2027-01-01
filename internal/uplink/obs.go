package uplink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/wxalerts/pws-gateway/internal/aggregate"
	"github.com/wxalerts/pws-gateway/internal/collector/mapping"
	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/model"
	"github.com/wxalerts/pws-gateway/internal/store"
)

// obsCycle builds the obs messages for every closed bucket that has not been
// enqueued yet and enqueues them. It returns the number of messages. It does
// nothing while the clock is unsynced.
func (u *Uplink) obsCycle(ctx context.Context) (int, error) {
	if !u.checkTimeGate(ctx) {
		u.log.Info("clock unsynced, observations held back")
		return 0, nil
	}
	if u.opts.FlushRollups != nil {
		if err := u.opts.FlushRollups(ctx); err != nil {
			return 0, fmt.Errorf("flush rollups: %w", err)
		}
	}
	u.buildMu.Lock()
	defer u.buildMu.Unlock()

	now := u.now().UTC()
	// Only buckets that closed at least `settle` ago are complete in the store.
	to := aggregate.Align(now.Add(-settle), BucketWidth)
	st, err := u.loadState(ctx)
	if err != nil {
		return 0, err
	}
	from := st.BuiltThrough
	if from.IsZero() {
		from = to.Add(-firstHistory)
	}
	from = laterOf(from, now.Add(-maxResync))
	if !to.After(from) {
		return 0, nil
	}
	cfg := u.opts.Config.Get()
	keys := selectedKeys(cfg)
	if len(keys) == 0 {
		return 0, nil
	}
	buckets, err := u.loadBuckets(ctx, cfg, keys, from, to)
	if err != nil {
		return 0, err
	}
	n, err := u.emitObs(ctx, st, buckets, now, true)
	if err != nil {
		return n, err
	}
	// Everything up to `to` is now accounted for, including buckets with no
	// data, so an empty gap is not scanned again.
	st, err = u.loadState(ctx)
	if err != nil {
		return n, err
	}
	if to.After(st.BuiltThrough) {
		st.BuiltThrough = to
		if err := u.saveState(ctx, st); err != nil {
			return n, err
		}
	}
	return n, nil
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// selectedKeys lists the stations the owner marked selected, sorted.
func selectedKeys(cfg config.Config) []string {
	var keys []string
	for k, s := range cfg.Stations {
		if s.Selected {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// loadBuckets reads the rollups of the selected stations in [from, to) and
// groups them by bucket start, oldest first.
func (u *Uplink) loadBuckets(ctx context.Context, cfg config.Config, keys []string, from, to time.Time) ([]contract.Bucket, error) {
	return loadBuckets(ctx, u.opts.Store, u.opts.Collector, cfg, keys, from, to)
}

// Combined returns the gateway's combined records for the buckets in
// [from, to), oldest first: the same values the uplink sends.
func Combined(ctx context.Context, db *store.Store, cfg config.Config, from, to time.Time) ([]contract.Record, error) {
	keys := selectedKeys(cfg)
	buckets, err := loadBuckets(ctx, db, nil, cfg, keys, from, to)
	if err != nil {
		return nil, err
	}
	prior, err := priorBuckets(ctx, db, cfg, keys, from)
	if err != nil {
		return nil, err
	}
	return combineBuckets(cfg, buckets, prior, to, false, true), nil
}

func loadBuckets(ctx context.Context, db *store.Store, collector Collector, cfg config.Config, keys []string, from, to time.Time) ([]contract.Bucket, error) {
	byStart := map[time.Time][]contract.Station{}
	for _, key := range keys {
		rolls, err := db.Rollups(ctx, key, from, to)
		if err != nil {
			return nil, err
		}
		if len(rolls) == 0 {
			continue
		}
		var recent []model.Reading
		if collector != nil {
			recent = collector.Readings(key, rolls[0].Start)
		}
		for i := range rolls {
			st, ok := stationFromBucket(&rolls[i], cfg.Stations[key], recent)
			if !ok {
				continue
			}
			byStart[rolls[i].Start] = append(byStart[rolls[i].Start], st)
		}
	}
	starts := make([]time.Time, 0, len(byStart))
	for s := range byStart {
		starts = append(starts, s)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	out := make([]contract.Bucket, 0, len(starts))
	for _, s := range starts {
		out = append(out, contract.Bucket{Start: s.UTC(), Stations: byStart[s]})
	}
	return out, nil
}

// selectFields returns b limited to the station's effective fields. The
// collector already stores only those, but the owner may have unticked a field
// since, and history stored earlier must not leak out through a resync.
func selectFields(b *model.Bucket, ann config.Station) *model.Bucket {
	mod := b.StationKey
	if m, _, _, ok := model.SplitStationKey(b.StationKey); ok {
		mod = m
	}
	keep := ann.EffectiveFields(mapping.DefaultFields(mod, b.FieldNames()))
	out := *b
	out.Fields = make(map[string]model.Aggregate, len(keep))
	for _, name := range keep {
		if a, ok := b.Fields[name]; ok {
			out.Fields[name] = a
		}
	}
	return &out
}

// stationFromBucket converts one stored rollup to the wire form, adding the
// owner's site metadata, the radio signal block and, when the owner allows it
// (config.Station.RawIncluded), the raw passthrough from the readings still
// held in memory for that bucket. Rollups carry no raw or
// signal data, so a bucket older than the in-memory window (a long replay)
// goes out without them.
func stationFromBucket(b *model.Bucket, ann config.Station, recent []model.Reading) (contract.Station, bool) {
	f := fieldsFromBucket(selectFields(b, ann))
	end := b.Start.Add(BucketWidth)
	st := contract.Station{Key: b.StationKey, N: b.N, F: f}
	alt, wind := ann.AltM, ann.WindHeightM
	st.Meta = &contract.StationMeta{AltM: &alt, WindHeightM: &wind}

	raw := map[string]any{}
	var rssi, snr float64
	levels, count := 0, 0
	for i := range recent {
		r := &recent[i]
		if r.Time.Before(b.Start) || !r.Time.Before(end) {
			continue
		}
		count++
		for k, v := range r.Raw {
			raw[k] = v
		}
		if r.Signal.HasLevel {
			rssi += r.Signal.RSSI
			snr += r.Signal.SNR
			levels++
		}
	}
	if count > st.N {
		st.N = count
	}
	if levels > 0 {
		a, s := finite(rssi/float64(levels)), finite(snr/float64(levels))
		st.Sig = &contract.Signal{RSSIdB: &a, SNRdB: &s}
	}
	if len(raw) > 0 && ann.RawIncluded() {
		if data, err := json.Marshal(raw); err == nil {
			st.Raw = data
		}
	}
	return st, true
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// fieldsFromBucket maps stored aggregates to the contract field types. A
// field with a non finite number is skipped rather than failing the message.
func fieldsFromBucket(b *model.Bucket) contract.Fields {
	var f contract.Fields
	gauge := func(a model.Aggregate) *contract.Gauge {
		if !allFinite(a.Avg, a.Min, a.Max) {
			return nil
		}
		avg, lo, hi := a.Avg, a.Min, a.Max
		return &contract.Gauge{Avg: &avg, Min: &lo, Max: &hi}
	}
	for _, name := range b.FieldNames() {
		a := b.Fields[name]
		switch name {
		case model.FieldTempC:
			f.TempC = gauge(a)
		case model.FieldHumidityPct:
			f.HumidityPct = gauge(a)
		case model.FieldPressureHPa:
			f.PressureStationHPa = gauge(a)
		case model.FieldWindSpeedMS:
			f.WindSpeedMS = gauge(a)
		case model.FieldWindGustMS:
			f.WindGustMS = gauge(a)
		case model.FieldUVIndex:
			f.UVIndex = gauge(a)
		case model.FieldLightLux:
			f.LightLux = gauge(a)
		case model.FieldSolarWM2:
			f.SolarWM2 = gauge(a)
		case model.FieldLightningKM:
			f.LightningKM = gauge(a)
		case model.FieldWindDirDeg:
			if allFinite(a.Avg) {
				f.WindDirDeg = &contract.Direction{Vec: math.Mod(math.Mod(a.Avg, 360)+360, 360)}
			}
		case model.FieldRainMM:
			if allFinite(a.Sum) {
				f.RainMM = &contract.Counter{Sum: a.Sum}
			}
		case model.FieldLightningCount:
			if allFinite(a.Sum) {
				f.LightningCount = &contract.Counter{Sum: a.Sum}
			}
		case model.FieldBatteryOK:
			last := 0
			if a.Last >= 0.5 {
				last = 1
			}
			f.BatteryOK = &contract.Flag{Last: last}
		}
	}
	return f
}

func allFinite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// obsBatch is the list of things one obs message carries: v1 per station
// buckets or v2 combined records. It lets the packing and the 64 KB split be
// written once.
type obsBatch interface {
	size() int
	// start is the start of the i-th item.
	start(i int) time.Time
	// encode serializes the first n items as message seq.
	encode(u *Uplink, seq uint64, n int, now time.Time) ([]byte, error)
	// stripRaw drops the raw passthrough of the first item and reports
	// whether there was any.
	stripRaw() bool
	// rest drops the first n items.
	rest(n int) obsBatch
}

type bucketBatch []contract.Bucket

func (b bucketBatch) size() int             { return len(b) }
func (b bucketBatch) start(i int) time.Time { return b[i].Start }
func (b bucketBatch) rest(n int) obsBatch   { return b[n:] }
func (b bucketBatch) stripRaw() bool        { return stripRaw(&b[0]) }
func (b bucketBatch) encode(u *Uplink, seq uint64, n int, now time.Time) ([]byte, error) {
	return contract.Marshal(&contract.Obs{
		V: contract.Version, DeviceID: u.opts.DeviceID, Seq: seq,
		Sent: now.UTC().Truncate(time.Second), IntervalS: int(BucketWidth / time.Second),
		Buckets: b[:n],
	})
}

type recordBatch []contract.Record

func (b recordBatch) size() int             { return len(b) }
func (b recordBatch) start(i int) time.Time { return b[i].Start }
func (b recordBatch) rest(n int) obsBatch   { return b[n:] }
func (b recordBatch) stripRaw() bool {
	if b[0].Raw == nil {
		return false
	}
	b[0].Raw = nil
	return true
}
func (b recordBatch) encode(u *Uplink, seq uint64, n int, now time.Time) ([]byte, error) {
	return contract.Marshal(&contract.Obs2{
		V: contract.VersionV2, DeviceID: u.opts.DeviceID, Seq: seq,
		Sent: now.UTC().Truncate(time.Second), IntervalS: int(BucketWidth / time.Second),
		Buckets: b[:n],
	})
}

// batchFor picks the obs shape for this device: the combined v2 record when it
// holds a user id, else the v1 stations array. normal is false for a resync.
func (u *Uplink) batchFor(ctx context.Context, cfg config.Config, buckets []contract.Bucket, now time.Time, normal bool) (obsBatch, error) {
	if !u.scope().V2() || len(buckets) == 0 {
		return bucketBatch(buckets), nil
	}
	prior, err := priorBuckets(ctx, u.opts.Store, cfg, selectedKeys(cfg), buckets[0].Start)
	if err != nil {
		return nil, err
	}
	return recordBatch(combineBuckets(cfg, buckets, prior, now, normal, u.timeSynced(ctx))), nil
}

// emitObs packs buckets into messages and enqueues them, outbox first: the
// serialized message is stored before the cursor moves and before anything is
// published, so a crash loses nothing. With advance the cursor moves past each
// message's last bucket; a resync leaves it alone but still takes fresh seqs.
//
// Packing: up to NormalBuckets in one message when that is all there is, else
// up to MaxReplayBuckets per message (a backlog). A message that would exceed
// 64 KB is split at bucket boundaries; a single oversized bucket loses its raw
// passthrough before giving up.
func (u *Uplink) emitObs(ctx context.Context, st state, buckets []contract.Bucket, now time.Time, advance bool) (int, error) {
	cfg := u.opts.Config.Get()
	batch, err := u.batchFor(ctx, cfg, buckets, now, advance)
	if err != nil {
		return 0, err
	}
	per := NormalBuckets
	if batch.size() > NormalBuckets {
		per = MaxReplayBuckets
	}
	msgs := 0
	for batch.size() > 0 {
		n := min(per, batch.size())
		st.Seq++
		data, used, err := u.encodeFit(st.Seq, batch, n, now)
		if err != nil {
			return msgs, err
		}
		topic := u.scope().Topic(contract.KindObs)
		if err := u.enqueue(ctx, topic, data); err != nil {
			return msgs, err
		}
		if u.afterEnqueue != nil {
			if err := u.afterEnqueue(); err != nil {
				return msgs, err
			}
		}
		last := batch.start(used - 1).Add(BucketWidth)
		if advance && last.After(st.BuiltThrough) {
			st.BuiltThrough = last
		}
		if err := u.saveState(ctx, st); err != nil {
			return msgs, err
		}
		u.wake()
		msgs++
		batch = batch.rest(used)
	}
	return msgs, nil
}

// errBucketTooLarge reports a single bucket that cannot fit in a message.
var errBucketTooLarge = errors.New("uplink: one bucket exceeds the 64 KB message limit")

// encodeFit serializes the first n items, shrinking n until the message is
// within the limit, and returns the payload and how many items it holds.
func (u *Uplink) encodeFit(seq uint64, batch obsBatch, n int, now time.Time) ([]byte, int, error) {
	for {
		data, err := batch.encode(u, seq, n, now)
		switch {
		case err == nil:
			return data, n, nil
		case !errors.Is(err, contract.ErrTooLarge):
			return nil, 0, err
		case n > 1:
			n = (n + 1) / 2
		case batch.stripRaw():
			u.log.Warn("bucket too large, dropped raw passthrough", "start", batch.start(0))
		default:
			return nil, 0, errBucketTooLarge
		}
	}
}

// stripRaw clears the raw passthrough of every station in b and reports
// whether there was anything to clear.
func stripRaw(b *contract.Bucket) bool {
	cleared := false
	for i := range b.Stations {
		if b.Stations[i].Raw != nil {
			b.Stations[i].Raw = nil
			cleared = true
		}
	}
	return cleared
}

// StationFromRollup converts one stored rollup into the contract shape for a
// relay plugin, with the same field selection and site metadata the uplink
// uses, so a relay never sees a field the owner unticked.
func StationFromRollup(b *model.Bucket, ann config.Station) contract.Station {
	st, _ := stationFromBucket(b, ann, nil)
	return st
}
