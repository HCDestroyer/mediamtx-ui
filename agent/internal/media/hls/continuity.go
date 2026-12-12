package hls

// continuity keeps the continuity counters of the output steady across the reader's own discontinuities (a
// skipped segment, a restarted playlist, #EXT-X-DISCONTINUITY). Segments are cut by the origin, so their counters
// rarely line up after a jump, and the input analyzer would count every jump as lost packets, which can trip the
// quality failover for nothing. At each discontinuity the counters of every PID are shifted to follow the last one
// sent; within a segment nothing changes, so a real loss inside a segment still shows. The first packet of each
// PID that has an adaptation field also gets the discontinuity indicator, so the jump of the clock is legal.
type continuity struct {
	last  [8192]int8  // last counter sent per PID, -1 when none
	off   [8192]uint8 // shift added to the counters of the PID
	fresh [8192]bool  // the next payload packet of the PID is the first after a discontinuity
	flag  [8192]bool  // the indicator is still to be set on the PID
}

func newContinuity() *continuity {
	c := &continuity{}
	for i := range c.last {
		c.last[i] = -1
	}
	return c
}

// apply rewrites a segment of whole packets in place. disc marks a discontinuity before it.
func (c *continuity) apply(b []byte, disc bool) {
	if disc {
		for pid := range c.fresh {
			if c.last[pid] >= 0 {
				c.fresh[pid], c.flag[pid] = true, true
			}
		}
	}
	for i := 0; i+packetSize <= len(b); i += packetSize {
		p := b[i : i+packetSize]
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		if pid == 0x1fff {
			continue
		}
		hasPayload := p[3]&0x10 != 0
		cc := p[3] & 0x0f
		if c.fresh[pid] && hasPayload {
			c.off[pid] = (uint8(c.last[pid]) + 1 - cc) & 0x0f
			c.fresh[pid] = false
		}
		if c.flag[pid] && p[3]&0x20 != 0 && p[4] >= 1 {
			p[5] |= 0x80
			c.flag[pid] = false
		}
		if c.off[pid] != 0 {
			cc = (cc + c.off[pid]) & 0x0f
			p[3] = p[3]&0xf0 | cc
		}
		if hasPayload {
			c.last[pid] = int8(cc)
		}
	}
}
