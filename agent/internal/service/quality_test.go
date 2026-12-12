package service

import (
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

const (
	pidVideo = 256
	pidAudio = 257
)

func program() *ts.Program {
	return &ts.Program{Number: 1, PMTPID: 4096, PCRPID: pidVideo, Streams: []ts.Stream{
		{PID: pidVideo, Kind: ts.KindVideo}, {PID: pidAudio, Kind: ts.KindAudio},
	}}
}

// pkt builds a packet of a PID; pcr > 0 adds a PCR (in 27 MHz ticks), disc sets the discontinuity flag.
func pkt(pid uint16, cc byte, pcr uint64, disc bool) []byte {
	p := make([]byte, ts.PacketSize)
	p[0] = 0x47
	p[1], p[2] = byte(pid>>8)&0x1F, byte(pid)
	p[3] = 0x10 | cc&0x0F
	if pcr > 0 || disc {
		p[3] |= 0x20
		p[4] = 7
		if pcr > 0 {
			p[5] |= 0x10
			base, ext := pcr/300, pcr%300
			p[6], p[7], p[8], p[9] = byte(base>>25), byte(base>>17), byte(base>>9), byte(base>>1)
			p[10] = byte(base&1)<<7 | 0x7E | byte(ext>>8)&1
			p[11] = byte(ext)
		}
		if disc {
			p[5] |= 0x80
		}
	}
	return p
}

type driver struct {
	q   *qualityMonitor
	now time.Time
	cc  uint64 // continuity errors reported by the analyzer
	vcc byte
	pcr uint64
}

func newDriver() *driver {
	d := &driver{q: &qualityMonitor{}, now: time.Unix(1_700_000_000, 0), pcr: 27_000_000}
	d.q.reset(d.now)
	d.q.setProgram(program(), d.now)
	return d
}

// second feeds one second of a healthy stream: video with a PCR every 100 ms and audio, 200 packets.
func (d *driver) second(opts struct{ noPCR, noMedia, ccErrors, pcrJump bool }) {
	for i := 0; i < 10; i++ {
		d.now = d.now.Add(100 * time.Millisecond)
		d.pcr += 2_700_000
		if opts.pcrJump && i == 5 {
			d.pcr -= 100_000_000 // backwards, no flag
		}
		for k := 0; k < 20; k++ {
			switch {
			case opts.noMedia:
				d.q.feed(ts.NullPacket(), d.now)
			case k == 0 && !opts.noPCR:
				d.q.feed(pkt(pidVideo, d.vcc, d.pcr, false), d.now)
				d.vcc++
			case k%2 == 0:
				d.q.feed(pkt(pidVideo, d.vcc, 0, false), d.now)
				d.vcc++
			default:
				d.q.feed(pkt(pidAudio, 0, 0, false), d.now)
			}
		}
		if opts.ccErrors && i%2 == 0 {
			d.cc += 2
		}
		d.q.evaluate(d.now, d.cc)
	}
}

type opts = struct{ noPCR, noMedia, ccErrors, pcrJump bool }

func TestQualityHealthyStreamStaysOK(t *testing.T) {
	d := newDriver()
	for i := 0; i < 40; i++ {
		d.second(opts{})
	}
	if d.q.degraded {
		t.Fatalf("a clean stream was marked degraded: %s", d.q.reason)
	}
}

func TestQualityFewContinuityErrorsAreTolerated(t *testing.T) {
	d := newDriver()
	for i := 0; i < 20; i++ {
		d.second(opts{})
	}
	d.cc += 5 // an isolated UDP loss or two
	for i := 0; i < 20; i++ {
		d.second(opts{})
	}
	if d.q.degraded {
		t.Fatalf("5 errors must not degrade an input: %s", d.q.reason)
	}
}

func TestQualityDetectsEachProblemAndRecoversWithHysteresis(t *testing.T) {
	cases := []struct {
		want string
		o    opts
	}{
		{"errores de continuidad", opts{ccErrors: true}},
		{"sin reloj", opts{noPCR: true}},
		{"saltos del reloj", opts{pcrJump: true}},
		// with nothing but nulls the clock is lost as well; whichever is noticed first is reported
		{"sin reloj", opts{noMedia: true}},
	}
	for _, c := range cases {
		want, o := c.want, c.o
		d := newDriver()
		for i := 0; i < 12; i++ {
			d.second(opts{})
		}
		for i := 0; i < 14 && !d.q.degraded; i++ {
			d.second(o)
		}
		if !d.q.degraded || !contains(d.q.reason, want) {
			t.Fatalf("%s: degraded=%v reason=%q", want, d.q.degraded, d.q.reason)
		}
		// the problem stops: still degraded for a while, then healthy again
		for i := 0; i < 5; i++ {
			d.second(opts{})
		}
		if !d.q.degraded {
			t.Fatalf("%s: recovered after only a few clean seconds", want)
		}
		for i := 0; i < 30 && d.q.degraded; i++ {
			d.second(opts{})
		}
		if d.q.degraded {
			t.Fatalf("%s: never recovered", want)
		}
	}
}

func TestQualityNoMediaWhileTheClockKeepsRunning(t *testing.T) {
	d := newDriver()
	p := program()
	p.PCRPID = 300 // a clock on its own PID, as some encoders do
	d.q.setProgram(p, d.now)
	for i := 0; i < 12; i++ {
		d.second(opts{})
		d.q.feed(pkt(300, 0, d.pcr, false), d.now)
	}
	for i := 0; i < 8 && !d.q.degraded; i++ {
		for k := 0; k < 10; k++ {
			d.now = d.now.Add(100 * time.Millisecond)
			d.pcr += 2_700_000
			d.q.feed(pkt(300, byte(k), d.pcr, false), d.now)
			for n := 0; n < 20; n++ {
				d.q.feed(ts.NullPacket(), d.now)
			}
			d.q.evaluate(d.now, d.cc)
		}
	}
	if !d.q.degraded || !contains(d.q.reason, "ni vídeo ni audio") {
		t.Fatalf("degraded=%v reason=%q", d.q.degraded, d.q.reason)
	}
}

func TestQualityPCRDiscontinuityFlagIsRespected(t *testing.T) {
	d := newDriver()
	for i := 0; i < 12; i++ {
		d.second(opts{})
	}
	for j := 0; j < 5; j++ { // five flagged jumps are legal (a splice)
		d.now = d.now.Add(100 * time.Millisecond)
		d.pcr += 900_000_000
		d.q.feed(pkt(pidVideo, d.vcc, d.pcr, true), d.now)
		d.vcc++
		d.q.evaluate(d.now, d.cc)
	}
	if d.q.degraded {
		t.Fatalf("flagged PCR discontinuities degraded the input: %s", d.q.reason)
	}
}

func TestQualityIdleInputIsNotJudged(t *testing.T) {
	d := newDriver()
	for i := 0; i < 12; i++ {
		d.second(opts{})
	}
	for i := 0; i < 30; i++ { // data stops entirely: that is "down", handled elsewhere
		d.now = d.now.Add(time.Second)
		d.q.evaluate(d.now, d.cc)
	}
	if d.q.degraded {
		t.Fatalf("silence is not a quality problem: %s", d.q.reason)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
