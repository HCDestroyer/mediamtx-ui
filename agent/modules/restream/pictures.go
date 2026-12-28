package restream

import "nodo/agent/internal/ts"

// pictures lets what an encoder makes go picture by picture. One that is killed leaves its last picture halfway, and the
// platform would show it broken: what has no end yet waits here for it, the time of one picture.
type pictures struct {
	rest []byte
}

const (
	// madePID is the PID that FFmpeg gives the first stream, the video.
	madePID = 0x100
	// picturesMax is more than any picture has: a stream without them is not held.
	picturesMax = 4 << 20
)

// write takes whole packets and gives those before the start of the last picture.
func (p *pictures) write(b []byte, emit func([]byte)) {
	n := len(p.rest)
	p.rest = append(p.rest, b...)
	last := 0
	for i := n; i+ts.PacketSize <= len(p.rest); i += ts.PacketSize {
		if q := p.rest[i:]; ts.PID(q) == madePID && ts.PUSI(q) {
			last = i
		}
	}
	if len(p.rest) > picturesMax {
		last = len(p.rest)
	}
	if last > 0 {
		emit(p.rest[:last:last])
		p.rest = append([]byte(nil), p.rest[last:]...)
	}
}

// flush gives the last picture, of an encoder that ended by itself.
func (p *pictures) flush(emit func([]byte)) {
	if len(p.rest) > 0 {
		emit(p.rest)
	}
	p.rest = nil
}
