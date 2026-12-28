package ts

// Clocks puts in the clocks (PCR) that a stream lacks. An old FFmpeg (4.2, that of Ubuntu 20.04) that copies a video
// writes them only with its keyframes, one a second or less, when the standard asks for one every 0.1 s: whoever paces
// the stream by its clock, a television or another Nodo, would then let it out in bursts.
type Clocks struct {
	known  bool // there has been a clock, on the PID pid
	pid    uint16
	last   uint64
	lead   int64 // of the clock over the time of its picture, in 27 MHz ticks
	paired bool
	cc     byte
	seen   bool
}

// clocksEvery is how long it goes without a clock before one is put with the next picture, in seconds.
const clocksEvery = 0.06

// Add gives the packets back, with the clocks they lack. The slice is the same when there are none to put.
func (c *Clocks) Add(b []byte) []byte {
	var out []byte
	from := 0
	for i := 0; i+PacketSize <= len(b); i += PacketSize {
		p := b[i : i+PacketSize]
		pid := PID(p)
		v, has := PCR(p)
		if has && !c.known {
			c.known, c.pid = true, pid
		}
		if !c.known || pid != c.pid {
			continue
		}
		t, timed := PESTime(p)
		switch {
		case has:
			c.last = v
			if timed {
				c.lead, c.paired = int64(v)-int64(t), true
			}
		case timed && c.paired && c.seen:
			v := uint64((int64(t) + c.lead + 2*pcrWrap) % pcrWrap)
			// Backwards or far ahead the time has jumped, and the stream says so with a clock of its own.
			if step := PCRStep(c.last, v); step >= clocksEvery && step < 5 {
				out = append(append(out, b[from:i]...), PCRPacket(pid, c.cc, v)...)
				from, c.last = i, v
			}
		}
		c.cc, c.seen = p[3]&0x0F, true
	}
	if out == nil {
		return b
	}
	return append(out, b[from:]...)
}
