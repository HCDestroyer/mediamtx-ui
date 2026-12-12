package service

import "time"

// autoCBR chooses the constant bitrate of a service that asked for it. Modulators have no per-channel rate to set,
// so the agent measures the stream and keeps the padding a little above its peak: the output rate is then constant
// and the modulator never has to guess.
//
// The rate only moves when it must. It goes up as soon as the stream needs it and comes down only after the stream
// has stayed clearly lower for a long time, because every change is a change of rate for the device downstream.
type autoCBR struct {
	rates      [autoWindow]float64 // kbps of each of the last seconds
	stamp      [autoWindow]int64
	curSec     int64
	secPackets uint64
	lastTotal  uint64
	started    bool

	cur        int // assigned kbps, 0 until the first measurement is trusted
	lastChange time.Time
}

const (
	autoWindow  = 60              // seconds of history the peak is taken over
	autoWarmup  = 10              // seconds with data before the first assignment
	autoHeadway = 1.15            // assigned rate = peak * autoHeadway
	autoStep    = 50              // kbps; assigned rates are multiples of it
	autoRaise   = 5 * time.Second // minimum time between raises, unless the stream is about to exceed the rate
	autoLower   = 5 * time.Minute // how long the stream must stay clearly lower before the rate comes down
	autoSlack   = 0.85            // lower only when the wanted rate is below this share of the assigned one
	autoMinKbps = 100
)

// observe is called about once per second with the number of payload packets (everything but padding) emitted so
// far. It returns the rate to assign when it changes.
func (a *autoCBR) observe(now time.Time, payload uint64) (kbps int, changed bool) {
	sec := now.Unix()
	if !a.started {
		a.started, a.curSec, a.lastTotal = true, sec, payload
		return 0, false
	}
	if sec == a.curSec {
		a.secPackets = payload - a.lastTotal
		return 0, false
	}
	// A second just ended: store its rate (skipping the partial first one and seconds without data).
	rate := float64(payload-a.lastTotal) * 188 * 8 / 1000 / float64(sec-a.curSec)
	a.lastTotal, a.curSec = payload, sec
	if rate <= 0 {
		return 0, false
	}
	i := sec % autoWindow
	a.rates[i], a.stamp[i] = rate, sec

	peak, valid := 0.0, 0
	for j := range a.rates {
		if sec-a.stamp[j] < autoWindow && a.stamp[j] != 0 {
			valid++
			if a.rates[j] > peak {
				peak = a.rates[j]
			}
		}
	}
	if valid < autoWarmup {
		return 0, false
	}
	want := int(peak*autoHeadway/autoStep+0.999) * autoStep
	if want < autoMinKbps {
		want = autoMinKbps
	}
	switch {
	case a.cur == 0:
	case want > a.cur && (rate > float64(a.cur)*0.97 || now.Sub(a.lastChange) >= autoRaise) && float64(want) > float64(a.cur)*1.02:
	case float64(want) < float64(a.cur)*autoSlack && now.Sub(a.lastChange) >= autoLower:
	default:
		return 0, false
	}
	a.cur, a.lastChange = want, now
	return want, true
}
