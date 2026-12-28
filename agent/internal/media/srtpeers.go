package media

import (
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/datarhei/gosrt"

	"nodo/agent/internal/bond"
)

// peerSet tracks the live SRT connections of one input or output.
type peerSet struct {
	mu    sync.Mutex
	conns map[srt.Conn]time.Time
	state map[srt.Conn]*peerState // per-second samples of each live connection
	rej   map[string]*Rejection   // keyed by host+reason; bounded so a scan cannot grow it
	stop  chan struct{}           // closes the sampler; nil while no connection is live
	// filled counts the null packets put in for packets SRT dropped (input).
	filled atomic.Uint64
	// behind is the receiver that gathers the links of a bonded input: SRT only sees that receiver's own address.
	behind func() *bond.Receiver
}

// remote is the address a peer really has.
func (p *peerSet) remote(a net.Addr) string {
	if a == nil {
		return ""
	}
	if p.behind != nil {
		if r := p.behind(); r != nil {
			if s := r.Remote(a); s != "" {
				return s
			}
		}
	}
	return a.String()
}

// reject records a refused attempt. Only the address and a fixed reason are kept: never the stream id.
func (p *peerSet) reject(remote net.Addr, reason string) {
	host := ""
	if remote != nil {
		host = p.remote(remote)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rej == nil {
		p.rej = map[string]*Rejection{}
	}
	key := host + "\x00" + reason
	if r, ok := p.rej[key]; ok {
		r.Count++
		r.Last = now.Unix()
		return
	}
	if len(p.rej) >= maxRejections {
		var oldest string
		for k, r := range p.rej {
			if oldest == "" || r.Last < p.rej[oldest].Last {
				oldest = k
			}
		}
		delete(p.rej, oldest)
	}
	p.rej[key] = &Rejection{Host: host, Reason: reason, Count: 1, Last: now.Unix()}
}

func (p *peerSet) add(c srt.Conn) {
	p.mu.Lock()
	if p.conns == nil {
		p.conns = map[srt.Conn]time.Time{}
	}
	p.conns[c] = time.Now()
	if p.state == nil {
		p.state = map[srt.Conn]*peerState{}
	}
	p.state[c] = &peerState{}
	if p.stop == nil {
		p.stop = make(chan struct{})
		go p.sampler(p.stop)
	}
	p.mu.Unlock()
}

func (p *peerSet) remove(c srt.Conn) {
	p.mu.Lock()
	delete(p.conns, c)
	delete(p.state, c)
	if len(p.conns) == 0 && p.stop != nil {
		close(p.stop) // nothing left to sample: the goroutine ends with the last connection
		p.stop = nil
	}
	p.mu.Unlock()
}

// sampler records one second of statistics for every live connection until stop is closed.
func (p *peerSet) sampler(stop <-chan struct{}) {
	t := time.NewTicker(sampleEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			p.sampleAll()
		}
	}
}

func (p *peerSet) sampleAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	var st srt.Statistics
	for c, ps := range p.state {
		c.Stats(&st)
		ps.record(&st)
	}
}

func (p *peerSet) stats(send bool) *LinkStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	var rejected []Rejection
	for k, r := range p.rej {
		if time.Since(time.Unix(r.Last, 0)) > rejectionTTL {
			delete(p.rej, k)
			continue
		}
		rejected = append(rejected, *r)
	}
	sort.Slice(rejected, func(i, j int) bool { return rejected[i].Last > rejected[j].Last })
	if len(p.conns) == 0 {
		if len(rejected) == 0 {
			return nil
		}
		return &LinkStats{Rejected: rejected}
	}
	out := &LinkStats{Peers: len(p.conns), Rejected: rejected, Filled: p.filled.Load()}
	var rtt, sent, resent float64
	var w10, w60 counts
	var latency uint64
	merged := map[string]Finding{}
	for c, since := range p.conns {
		var st srt.Statistics
		c.Stats(&st)
		rtt += st.Instantaneous.MsRTT
		pi := PeerInfo{Remote: p.remote(c.RemoteAddr()), Since: since.Unix(), RTTMs: st.Instantaneous.MsRTT}
		if send {
			out.Mbps += st.Instantaneous.MbpsSentRate
			out.Lost += st.Accumulated.PktSendLoss
			out.Retransmitted += st.Accumulated.PktRetrans
			out.Dropped += st.Accumulated.PktSendDrop
			sent += float64(st.Accumulated.PktSent)
			resent += float64(st.Accumulated.PktRetrans)
			pi.Mbps = st.Instantaneous.MbpsSentRate
			if st.Accumulated.PktSent > 0 {
				pi.LossPct = 100 * float64(st.Accumulated.PktRetrans) / float64(st.Accumulated.PktSent)
			}
		} else {
			out.Mbps += st.Instantaneous.MbpsRecvRate
			out.Lost += st.Accumulated.PktRecvLoss
			out.Retransmitted += st.Accumulated.PktRecvRetrans
			out.Dropped += st.Accumulated.PktRecvDrop
			sent += float64(st.Accumulated.PktRecv)
			resent += float64(st.Accumulated.PktRecvLoss)
			pi.Mbps = st.Instantaneous.MbpsRecvRate
			if st.Accumulated.PktRecv > 0 {
				pi.LossPct = 100 * float64(st.Accumulated.PktRecvLoss) / float64(st.Accumulated.PktRecv)
			}
		}
		if p.behind != nil {
			if r := p.behind(); r != nil {
				pi.Links = r.Links(c.RemoteAddr())
			}
		}
		if ps := p.state[c]; ps != nil && ps.n > 0 {
			ps.inst = st.Instantaneous // fresher than the last tick
			c10, c60 := ps.counts(10, send), ps.counts(60, send)
			pi.Win10, pi.Win60 = c10.window(), c60.window()
			if c60.pkts > 0 {
				pi.LossPct = pi.Win60.LossPct // what the link does now, see LinkStats.LossPct
			}
			w10.add(c10)
			w60.add(c60)
			pi.LatencyMs = ps.latencyMs(send)
			pi.BufferMs = ps.bufferMs(send)
			pi.Flight = st.Instantaneous.PktFlightSize
			pi.CapacityMbps = st.Instantaneous.MbpsLinkCapacity
			pi.RTTJitterMs = round2(ps.rttJitter())
			pi.History = ps.history(send)
			pi.Findings = Diagnose(pi)
			if pi.LatencyMs > 0 && (latency == 0 || pi.LatencyMs < latency) {
				latency = pi.LatencyMs
			}
			for _, f := range pi.Findings {
				if old, ok := merged[f.Code]; !ok || sevRank(f.Severity) > sevRank(old.Severity) {
					merged[f.Code] = f
				}
			}
		}
		out.Conns = append(out.Conns, pi)
		out.CapacityMb += st.Instantaneous.MbpsLinkCapacity
	}
	sort.Slice(out.Conns, func(i, j int) bool {
		if out.Conns[i].Since != out.Conns[j].Since {
			return out.Conns[i].Since < out.Conns[j].Since
		}
		return out.Conns[i].Remote < out.Conns[j].Remote
	})
	out.RTTMs = rtt / float64(len(p.conns))
	if w60.pkts > 0 || w10.pkts > 0 {
		out.Win10, out.Win60, out.LatencyMs = w10.window(), w60.window(), latency
	}
	for _, f := range merged {
		if f.Code != "healthy" || len(merged) == 1 {
			out.Findings = append(out.Findings, f)
		}
	}
	sort.Slice(out.Findings, func(i, j int) bool {
		if a, b := sevRank(out.Findings[i].Severity), sevRank(out.Findings[j].Severity); a != b {
			return a > b
		}
		return out.Findings[i].Code < out.Findings[j].Code
	})
	if w60.pkts > 0 {
		out.LossPct = out.Win60.LossPct
	} else if sent > 0 {
		out.LossPct = 100 * resent / sent // first second of the connection: no window yet
	}
	return out
}

func (in *srtInput) LinkStats() *LinkStats { return in.peers.stats(false) }
func (o *srtOutput) LinkStats() *LinkStats { return o.peers.stats(true) }
