package media

import (
	"math"
	"sort"
	"time"

	srt "github.com/datarhei/gosrt"
)

// Windowed SRT statistics. SRT's own counters are totals since the connection began, which hide a link that
// was fine for hours and went bad five minutes ago. Every second each peer is sampled into a ring of
// per-second deltas; the windows, the chart history and the diagnosis are all derived from that ring.
//
// Meaning of the counters (see the README):
//   - lost: packets the receiver noticed missing (a NAK is sent, the sender retransmits). Normal on a lossy link.
//   - retransmitted: packets sent again because of a NAK. This is the ARQ doing its job.
//   - dropped: packets SRT gave up on because they could not arrive within the latency. These are the real
//     damage: the stream has a hole (continuity errors downstream).

const (
	sampleEvery   = time.Second
	ringSeconds   = 300 // 5 minutes of per-second samples
	bucketSeconds = 5   // history resolution
	maxHistory    = ringSeconds / bucketSeconds
)

// linkSample holds the deltas of one second, for both directions (the peer set does not know which one it serves).
type linkSample struct {
	sendPkts, sendLost, sendRetrans, sendDropped uint32
	recvPkts, recvLost, recvRetrans, recvDropped uint32
	sendMbps, recvMbps, rttMs                    float32
}

// peerState is the sampling state of one live connection.
type peerState struct {
	have bool
	prev srt.StatisticsAccumulated

	ring [ringSeconds]linkSample
	n    int // samples stored, up to ringSeconds
	head int // next slot to write

	// Latest instantaneous values.
	inst srt.StatisticsInstantaneous
}

// delta returns cur-prev, or 0 after a counter reset (a reconnect inside the same state must not produce a spike).
func delta(cur, prev uint64) uint32 {
	if cur < prev {
		return 0
	}
	d := cur - prev
	if d > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(d)
}

// record stores one second of statistics. The first call only sets the baseline.
func (s *peerState) record(st *srt.Statistics) {
	cur := st.Accumulated
	s.inst = st.Instantaneous
	if !s.have {
		s.have, s.prev = true, cur
		return
	}
	p := s.prev
	smp := linkSample{
		sendPkts: delta(cur.PktSent, p.PktSent), sendLost: delta(cur.PktSendLoss, p.PktSendLoss),
		sendRetrans: delta(cur.PktRetrans, p.PktRetrans), sendDropped: delta(cur.PktSendDrop, p.PktSendDrop),
		recvPkts: delta(cur.PktRecv, p.PktRecv), recvLost: delta(cur.PktRecvLoss, p.PktRecvLoss),
		recvRetrans: delta(cur.PktRecvRetrans, p.PktRecvRetrans), recvDropped: delta(cur.PktRecvDrop, p.PktRecvDrop),
		sendMbps: float32(st.Instantaneous.MbpsSentRate), recvMbps: float32(st.Instantaneous.MbpsRecvRate),
		rttMs: float32(st.Instantaneous.MsRTT),
	}
	s.prev = cur
	if cur.PktRecv >= p.PktRecv {
		// The total goes down when a late packet comes. The highest one stays as the mark, so the few packets on
		// their way at each reading do not count again every second.
		s.prev.PktRecvLoss = max(cur.PktRecvLoss, p.PktRecvLoss)
	}
	s.push(smp)
}

func (s *peerState) push(smp linkSample) {
	s.ring[s.head] = smp
	s.head = (s.head + 1) % ringSeconds
	if s.n < ringSeconds {
		s.n++
	}
}

// last returns the newest n samples (fewer if not that many exist), newest first.
func (s *peerState) last(n int) []linkSample {
	if n > s.n {
		n = s.n
	}
	out := make([]linkSample, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, s.ring[(s.head-i+ringSeconds)%ringSeconds])
	}
	return out
}

// Window is the recent health of a link over a fixed span.
type Window struct {
	// LossPct is the share of packets detected missing; RetransPct the share sent again; DroppedPct the share
	// that could not be recovered in time. All are percentages of the packets of the window.
	LossPct     float64 `json:"lossPct"`
	RetransPct  float64 `json:"retransPct"`
	DroppedPkts uint64  `json:"droppedPkts"`
	DroppedPct  float64 `json:"droppedPct"`
	Pkts        uint64  `json:"pkts"`
}

// counts accumulates window numbers so peers can be summed before the percentages are taken.
type counts struct{ pkts, lost, retrans, dropped uint64 }

func (c *counts) add(o counts) {
	c.pkts += o.pkts
	c.lost += o.lost
	c.retrans += o.retrans
	c.dropped += o.dropped
}

func (c counts) window() *Window {
	if c.pkts == 0 && c.dropped == 0 {
		return &Window{}
	}
	den := float64(c.pkts + c.dropped)
	return &Window{
		LossPct:     pct(c.lost, c.pkts),
		RetransPct:  pct(c.retrans, c.pkts),
		DroppedPkts: c.dropped,
		DroppedPct:  100 * float64(c.dropped) / den,
		Pkts:        c.pkts,
	}
}

func pct(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	v := 100 * float64(a) / float64(b)
	if v > 100 {
		return 100
	}
	return v
}

// smpCounts picks the counters of one direction out of a linkSample.
func smpCounts(m linkSample, send bool) counts {
	if send {
		return counts{uint64(m.sendPkts), uint64(m.sendLost), uint64(m.sendRetrans), uint64(m.sendDropped)}
	}
	return counts{uint64(m.recvPkts), uint64(m.recvLost), uint64(m.recvRetrans), uint64(m.recvDropped)}
}

func (s *peerState) counts(seconds int, send bool) counts {
	var c counts
	for _, m := range s.last(seconds) {
		c.add(smpCounts(m, send))
	}
	return c
}

// HistPoint is one 5-second bucket for charting.
type HistPoint struct {
	LossPct float64 `json:"lossPct"`
	Dropped uint64  `json:"dropped"`
	Mbps    float64 `json:"mbps"`
	RTTMs   float64 `json:"rttMs"`
}

// history returns the buckets oldest first, newest last, aligned to the newest linkSample.
func (s *peerState) history(send bool) []HistPoint {
	if s.n == 0 {
		return nil
	}
	nb := (s.n + bucketSeconds - 1) / bucketSeconds
	if nb > maxHistory {
		nb = maxHistory
	}
	out := make([]HistPoint, nb)
	all := s.last(nb * bucketSeconds) // newest first
	for b := 0; b < nb; b++ {
		var c counts
		var mbps, rtt float64
		lo, hi := b*bucketSeconds, (b+1)*bucketSeconds
		if hi > len(all) {
			hi = len(all)
		}
		for _, m := range all[lo:hi] {
			c.add(smpCounts(m, send))
			if send {
				mbps += float64(m.sendMbps)
			} else {
				mbps += float64(m.recvMbps)
			}
			rtt += float64(m.rttMs)
		}
		k := float64(hi - lo)
		out[nb-1-b] = HistPoint{LossPct: pct(c.lost, c.pkts), Dropped: c.dropped, Mbps: round2(mbps / k), RTTMs: round2(rtt / k)}
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// rttJitter is the standard deviation of the RTT over the last minute, in ms.
func (s *peerState) rttJitter() float64 {
	ms := s.last(60)
	if len(ms) < 10 {
		return 0
	}
	var sum float64
	for _, m := range ms {
		sum += float64(m.rttMs)
	}
	mean := sum / float64(len(ms))
	var v float64
	for _, m := range ms {
		d := float64(m.rttMs) - mean
		v += d * d
	}
	return math.Sqrt(v / float64(len(ms)))
}

// latencyMs is the negotiated delivery delay that applies to this direction.
func (s *peerState) latencyMs(send bool) uint64 {
	if send {
		return s.inst.MsSendTsbPdDelay
	}
	return s.inst.MsRecvTsbPdDelay
}

func (s *peerState) bufferMs(send bool) uint64 {
	if send {
		return s.inst.MsSendBuf
	}
	return s.inst.MsRecvBuf
}

// ---- diagnosis ----

// Finding is one conclusion about a link. The panel translates Code; Params carry the numbers.
type Finding struct {
	Code     string             `json:"code"`
	Severity string             `json:"severity"` // info, warn or bad
	Params   map[string]float64 `json:"params,omitempty"`
}

const (
	SevInfo = "info"
	SevWarn = "warn"
	SevBad  = "bad"

	// Rules of thumb. SRT recommends a latency of at least 4 times the RTT so a lost packet can be asked for
	// and resent a few times before its delivery time; below that, drops follow as soon as loss appears.
	latencyRTTFactor  = 4.0
	bandwidthTightPct = 0.8
	bandwidthBadPct   = 0.95
	diagBuckets       = 12 // the last minute of 5-second buckets
	dropBucketsMin    = 3
	lossBurstPct      = 1.0
)

// Diagnose reads the metrics of one peer and returns what is wrong with it, or `healthy`. It is pure: the
// same input gives the same findings, so thresholds are table-testable.
func Diagnose(p PeerInfo) []Finding {
	var out []Finding
	if p.LatencyMs > 0 && p.RTTMs > 0 && float64(p.LatencyMs) < latencyRTTFactor*p.RTTMs {
		out = append(out, Finding{Code: "latency-low", Severity: SevWarn, Params: map[string]float64{
			"latencyMs": float64(p.LatencyMs), "rttMs": round2(p.RTTMs), "minMs": math.Ceil(latencyRTTFactor * p.RTTMs),
		}})
	}
	if p.CapacityMbps > 0 && p.Mbps > bandwidthTightPct*p.CapacityMbps {
		sev := SevWarn
		if p.Mbps > bandwidthBadPct*p.CapacityMbps {
			sev = SevBad
		}
		out = append(out, Finding{Code: "bandwidth-tight", Severity: sev, Params: map[string]float64{
			"mbps": round2(p.Mbps), "capacityMbps": round2(p.CapacityMbps), "usedPct": round2(100 * p.Mbps / p.CapacityMbps),
		}})
	}
	recent := p.History
	if len(recent) > diagBuckets {
		recent = recent[len(recent)-diagBuckets:]
	}
	var dropBuckets int
	var drops uint64
	var peakLoss float64
	for _, h := range recent {
		if h.Dropped > 0 {
			dropBuckets++
			drops += h.Dropped
		}
		if h.LossPct > peakLoss {
			peakLoss = h.LossPct
		}
	}
	switch {
	case dropBuckets >= dropBucketsMin:
		out = append(out, Finding{Code: "drops-continuous", Severity: SevBad, Params: map[string]float64{
			"buckets": float64(dropBuckets), "of": float64(len(recent)), "dropped": float64(drops),
		}})
	case dropBuckets == 0 && peakLoss >= lossBurstPct:
		out = append(out, Finding{Code: "loss-burst", Severity: SevInfo, Params: map[string]float64{"peakLossPct": round2(peakLoss)}})
	}
	if p.RTTMs > 0 && p.RTTJitterMs > math.Max(10, 0.5*p.RTTMs) {
		out = append(out, Finding{Code: "rtt-unstable", Severity: SevWarn, Params: map[string]float64{
			"rttMs": round2(p.RTTMs), "jitterMs": round2(p.RTTJitterMs),
		}})
	}
	if len(out) == 0 {
		return []Finding{{Code: "healthy", Severity: SevInfo}}
	}
	sort.SliceStable(out, func(i, j int) bool { return sevRank(out[i].Severity) > sevRank(out[j].Severity) })
	return out
}

func sevRank(s string) int {
	switch s {
	case SevBad:
		return 2
	case SevWarn:
		return 1
	}
	return 0
}
