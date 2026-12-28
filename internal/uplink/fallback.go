package uplink

import (
	"math"
	"time"

	"github.com/wxalerts/pws-gateway/internal/config"
	"github.com/wxalerts/pws-gateway/internal/contract"
)

// staleAfter is how long the sensor chosen for a group may go unheard before
// another sensor stands in for it. Three buckets, so a missed frame or two
// leaves a gap instead of swapping instruments.
const staleAfter = 3 * BucketWidth

// heard records, per group and sensor key, the bucket starts in which the
// sensor reported the group.
type heard map[string]map[string][]time.Time

func heardIn(buckets []contract.Bucket) heard {
	h := heard{}
	for i := range buckets {
		for j := range buckets[i].Stations {
			st := &buckets[i].Stations[j]
			for _, g := range config.GroupNames {
				if !groupHas(&st.F, g) {
					continue
				}
				if h[g] == nil {
					h[g] = map[string][]time.Time{}
				}
				h[g][st.Key] = append(h[g][st.Key], buckets[i].Start)
			}
		}
	}
	return h
}

// near reports whether the sensor reported the group in a bucket less than
// staleAfter from at, before or after. Looking both ways keeps a short gap a
// gap on either side of an outage.
func (h heard) near(group, key string, at time.Time) bool {
	for _, t := range h[group][key] {
		d := at.Sub(t)
		if d < 0 {
			d = -d
		}
		if d < staleAfter {
			return true
		}
	}
	return false
}

// bucketSources decides which sensor supplies each group in one bucket. The
// chosen sensor (see groupSources) keeps the group while it is heard within
// staleAfter of the bucket. Once it is stale the group goes to the stand-in
// for that bucket, and returns to the chosen sensor when it is heard again.
func bucketSources(chosen map[string]string, h heard, b *contract.Bucket) map[string]string {
	out := make(map[string]string, len(chosen))
	for _, g := range config.GroupNames {
		key := chosen[g]
		if key == "" {
			continue
		}
		if h.near(g, key, b.Start) {
			out[g] = key
			continue
		}
		if alt := standIn(b, g, key); alt != "" {
			out[g] = alt
		}
	}
	return out
}

// standIn picks the sensor in the bucket that replaces a stale one for the
// group: the one carrying the most fields of the group, then the strongest
// radio signal, then the lowest key so the choice is stable. It returns "" when
// no other sensor reports the group.
func standIn(b *contract.Bucket, group, stale string) string {
	best, bestFields, bestRSSI := "", 0, math.Inf(-1)
	for i := range b.Stations {
		st := &b.Stations[i]
		if st.Key == stale {
			continue
		}
		n := len(groupFieldNames(&st.F, group))
		if n == 0 {
			continue
		}
		rssi := math.Inf(-1)
		if st.Sig != nil && st.Sig.RSSIdB != nil {
			rssi = *st.Sig.RSSIdB
		}
		better := n > bestFields ||
			(n == bestFields && rssi > bestRSSI) ||
			(n == bestFields && rssi == bestRSSI && st.Key < best)
		if best == "" || better {
			best, bestFields, bestRSSI = st.Key, n, rssi
		}
	}
	return best
}
