package main

import (
	"hash/fnv"
	"math"
	"time"

	"github.com/wxalerts/pws-gateway/internal/aggregate"
	"github.com/wxalerts/pws-gateway/internal/contract"
	"github.com/wxalerts/pws-gateway/internal/uplink"
)

func statusPayload(s contract.Status) []byte {
	b, err := contract.Marshal(&s)
	if err != nil {
		panic(err)
	}
	return b
}

func ptr[T any](v T) *T { return &v }

func gauge(avg, spread float64) *contract.Gauge {
	r := func(v float64) *float64 { return ptr(math.Round(v*10) / 10) }
	return &contract.Gauge{Avg: r(avg), Min: r(avg - spread), Max: r(avg + spread)}
}

// fields is a plausible reading for a device: the same for a given device and
// time, so a run can be repeated.
func fields(id string, at time.Time) contract.Fields {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	bias := float64(h.Sum32()%100) / 10
	day := 2 * math.Pi * float64(at.Unix()%86400) / 86400
	return contract.Fields{
		TempC:              gauge(12+bias-6*math.Cos(day), 0.3),
		HumidityPct:        gauge(60+bias+10*math.Cos(day), 1),
		PressureStationHPa: gauge(1008+bias, 0.2),
		WindSpeedMS:        gauge(1+bias/3, 0.8),
		WindGustMS:         gauge(3+bias/2, 1),
		WindDirDeg:         &contract.Direction{Vec: math.Mod(bias*36, 360)},
		RainMM:             &contract.Counter{Sum: 0},
		BatteryOK:          &contract.Flag{Last: 1},
	}
}

func obsPayload(id string, v2 bool, seq uint64, at time.Time) contract.Message {
	const key = "Fineoffset-WH65B:77:"
	end := aggregate.Align(at, uplink.BucketWidth)
	meta := &contract.StationMeta{AltM: ptr(31.0), WindHeightM: ptr(4.5)}
	sig := &contract.Signal{RSSIdB: ptr(-10.4), SNRdB: ptr(8.9)}
	starts := make([]time.Time, uplink.NormalBuckets)
	for i := range starts {
		starts[i] = end.Add(-time.Duration(uplink.NormalBuckets-i) * uplink.BucketWidth)
	}
	sent, width := at.Truncate(time.Second), int(uplink.BucketWidth/time.Second)
	if !v2 {
		m := &contract.Obs{V: contract.Version, DeviceID: id, Seq: seq, Sent: sent, IntervalS: width}
		for _, s := range starts {
			m.Buckets = append(m.Buckets, contract.Bucket{Start: s, Stations: []contract.Station{
				{Key: key, N: 19, Meta: meta, F: fields(id, s), Sig: sig},
			}})
		}
		return m
	}
	m := &contract.Obs2{V: contract.VersionV2, DeviceID: id, Seq: seq, Sent: sent, IntervalS: width}
	for _, s := range starts {
		m.Buckets = append(m.Buckets, contract.Record{Start: s, Live: true, Synced: true, N: 19, Meta: meta, F: fields(id, s), Sig: sig})
	}
	return m
}

func telPayload(id string, at time.Time, up time.Duration) contract.Message {
	return &contract.Tel{
		V: contract.Version, DeviceID: id, TS: at.Truncate(time.Second), FW: "0.0.0-fleetsim",
		UptimeS: int64(max(up, 0) / time.Second),
		Time:    contract.TimeSync{Src: "ntp", OffsetMS: 1.5, Synced: true},
		Sys:     contract.Sys{CPUTempC: ptr(48.0), MemFreeMB: ptr(410.0)},
		Net:     contract.Net{Link: "eth"},
	}
}
