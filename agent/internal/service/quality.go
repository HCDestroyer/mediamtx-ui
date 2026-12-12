package service

import (
	"fmt"
	"time"

	"nodo/agent/internal/ts"
)

// A qualityMonitor judges whether an input that still delivers data delivers a usable stream. "Data arrives" is not
// enough: a source can keep sending while it loses packets, loses its clock, or sends only nulls and tables.
//
// Thresholds are deliberately conservative; every one of them means the stream is broken for a viewer, not merely
// imperfect, and a degraded input is only abandoned for a backup that is clean.
const (
	qualityWindow = 10 // seconds the error counts are taken over
	// qualityCCErrors is the number of continuity errors in qualityWindow that marks an input as degraded. An SRT link
	// that recovers its losses shows none; a few isolated ones (a single UDP loss) stay below it.
	qualityCCErrors = 30
	// qualityPCRStall is how long data may flow without a single PCR on the PCR PID.
	qualityPCRStall = 5 * time.Second
	// qualityPCRJumps is the number of PCR jumps (backwards, or more than a second forward, without the discontinuity
	// flag) in qualityWindow that marks an input as degraded.
	qualityPCRJumps = 3
	// qualityNoMedia is how long data may flow with nothing on the video and audio PIDs of the program.
	qualityNoMedia = 5 * time.Second
	// qualityMinPackets is how many packets must have arrived in that time for "data flows" to hold (a trickle of PSI
	// is not a stream).
	qualityMinPackets = 50
	// qualityRecover is how long an input must be free of every problem before it counts as healthy again.
	qualityRecover = 10 * time.Second
)

type qualityMonitor struct {
	media   [8192]bool // PIDs of the program's video and audio streams
	pcrPID  uint16
	hasProg bool
	since   time.Time // when the current program was first seen

	// per-second counters, newest by second number
	sec     [qualityWindow]int64
	ccErrs  [qualityWindow]uint64
	jumps   [qualityWindow]uint64
	lastCC  uint64
	curSec  int64
	packets [qualityWindow]uint64
	mediaP  [qualityWindow]uint64

	lastPCR     uint64
	lastPCRAt   time.Time
	havePCR     bool
	lastMediaAt time.Time

	degraded bool
	reason   string
	badSince time.Time
	okSince  time.Time
	score    int
}

func (q *qualityMonitor) reset(now time.Time) {
	*q = qualityMonitor{since: now}
}

// setProgram tells the monitor which PIDs carry media and the clock.
func (q *qualityMonitor) setProgram(p *ts.Program, now time.Time) {
	for i := range q.media {
		q.media[i] = false
	}
	q.hasProg = false
	if p == nil {
		return
	}
	for _, s := range p.Streams {
		if s.Kind == ts.KindVideo || s.Kind == ts.KindAudio {
			q.media[s.PID&0x1FFF] = true
			q.hasProg = true
		}
	}
	if q.pcrPID != p.PCRPID {
		q.havePCR = false
	}
	q.pcrPID = p.PCRPID
	if q.since.IsZero() {
		q.since = now
	}
}

func (q *qualityMonitor) slot(now time.Time) int {
	s := now.Unix()
	i := int(s % qualityWindow)
	if q.sec[i] != s {
		q.sec[i], q.ccErrs[i], q.jumps[i], q.packets[i], q.mediaP[i] = s, 0, 0, 0, 0
	}
	return i
}

// feed looks at one packet of the input.
func (q *qualityMonitor) feed(p []byte, at time.Time) {
	i := q.slot(at)
	q.packets[i]++
	pid := ts.PID(p)
	if q.media[pid] {
		q.mediaP[i]++
		q.lastMediaAt = at
	}
	if q.pcrPID != 0 && pid == q.pcrPID {
		if v, ok := ts.PCR(p); ok {
			if q.havePCR && !(ts.HasAdaptation(p) && p[5]&0x80 != 0) {
				const sec = 27_000_000
				if v < q.lastPCR || v-q.lastPCR > sec {
					q.jumps[i]++
				}
			}
			q.lastPCR, q.lastPCRAt, q.havePCR = v, at, true
		}
	}
}

// evaluate updates the verdict. ccErrors is the analyzer's running count of continuity errors.
func (q *qualityMonitor) evaluate(now time.Time, ccErrors uint64) {
	i := q.slot(now)
	if ccErrors > q.lastCC {
		q.ccErrs[i] += ccErrors - q.lastCC
	}
	q.lastCC = ccErrors

	var cc, jumps, pk, mp uint64
	var pk5, mp5 uint64
	for j := range q.sec {
		age := now.Unix() - q.sec[j]
		if q.sec[j] == 0 || age < 0 || age >= qualityWindow {
			continue
		}
		cc += q.ccErrs[j]
		jumps += q.jumps[j]
		pk += q.packets[j]
		mp += q.mediaP[j]
		if age < int64(qualityNoMedia/time.Second) {
			pk5 += q.packets[j]
			mp5 += q.mediaP[j]
		}
	}

	reason, score := "", 0
	switch {
	case cc >= qualityCCErrors:
		reason, score = fmt.Sprintf("%d errores de continuidad en %d s", cc, qualityWindow), int(cc)
	case q.pcrPID != 0 && q.havePCR && pk5 >= qualityMinPackets && now.Sub(q.lastPCRAt) >= qualityPCRStall:
		reason, score = fmt.Sprintf("sin reloj (PCR) desde hace %d s", int(now.Sub(q.lastPCRAt).Seconds())), 1000
	case jumps >= qualityPCRJumps:
		reason, score = fmt.Sprintf("%d saltos del reloj (PCR) en %d s", jumps, qualityWindow), 500+int(jumps)
	case q.hasProg && pk5 >= qualityMinPackets && mp5 == 0 && now.Sub(q.since) >= qualityNoMedia:
		reason, score = fmt.Sprintf("llegan datos pero ni vídeo ni audio desde hace %d s", int(qualityNoMedia.Seconds())), 1000
	}
	q.score = score + int(cc)
	switch {
	case reason != "":
		q.okSince = time.Time{}
		if !q.degraded {
			q.degraded, q.badSince = true, now
		}
		q.reason = reason
	case q.degraded:
		if q.okSince.IsZero() {
			q.okSince = now
		}
		if now.Sub(q.okSince) >= qualityRecover {
			q.degraded, q.reason = false, ""
		}
	}
}
