package main

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

type stats struct {
	mu                                 sync.Mutex
	devices, connected, peakConnected  int
	connects, reconnects, connectFails int
	disconnects, sent, failed, bytes   int
	acks                               []time.Duration
	perSecond                          map[int64]int
	lastError                          string
}

func newStats(devices int) *stats { return &stats{devices: devices, perSecond: map[int64]int{}} }

func (s *stats) up(first bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connected++
	s.peakConnected = max(s.peakConnected, s.connected)
	if first {
		s.connects++
	} else {
		s.reconnects++
	}
}

func (s *stats) down() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connected--
	s.disconnects++
}

func (s *stats) connectError() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connectFails++
}

func (s *stats) published(size int, ack time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.failed++
		s.lastError = err.Error()
		return
	}
	s.sent++
	s.bytes += size
	s.acks = append(s.acks, ack)
	s.perSecond[time.Now().Unix()]++
}

func (s *stats) line() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("connected %d/%d  reconnects %d  connect errors %d  acknowledged %d  failed %d",
		s.connected, s.devices, s.reconnects, s.connectFails, s.sent, s.failed)
}

// report is the result printed as JSON at the end of a run.
type report struct {
	Devices       int     `json:"devices"`
	PeakConnected int     `json:"peak_connected"`
	Connects      int     `json:"connects"`
	Reconnects    int     `json:"reconnects"`
	ConnectErrors int     `json:"connect_errors"`
	Disconnects   int     `json:"disconnects"`
	Acknowledged  int     `json:"acknowledged"`
	Failed        int     `json:"failed"`
	LastError     string  `json:"last_error,omitempty"`
	Bytes         int     `json:"bytes"`
	PeakPerSecond int     `json:"peak_per_second"`
	MeanPerSecond float64 `json:"mean_per_second"`
	AckP50MS      float64 `json:"ack_p50_ms"`
	AckP95MS      float64 `json:"ack_p95_ms"`
	AckP99MS      float64 `json:"ack_p99_ms"`
	AckMaxMS      float64 `json:"ack_max_ms"`
}

func (s *stats) report() report {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := report{
		Devices: s.devices, PeakConnected: s.peakConnected, Connects: s.connects, Reconnects: s.reconnects,
		ConnectErrors: s.connectFails, Disconnects: s.disconnects, Acknowledged: s.sent, Failed: s.failed,
		LastError: s.lastError, Bytes: s.bytes,
	}
	if len(s.acks) == 0 {
		return r
	}
	a := slices.Sorted(slices.Values(s.acks))
	q := func(p float64) float64 { return float64(a[int(p*float64(len(a)-1))]) / float64(time.Millisecond) }
	r.AckP50MS, r.AckP95MS, r.AckP99MS, r.AckMaxMS = q(0.5), q(0.95), q(0.99), q(1)
	var first, last int64
	for sec, n := range s.perSecond {
		r.PeakPerSecond = max(r.PeakPerSecond, n)
		if first == 0 || sec < first {
			first = sec
		}
		last = max(last, sec)
	}
	r.MeanPerSecond = float64(s.sent) / float64(last-first+1)
	return r
}
