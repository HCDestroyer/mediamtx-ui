package restream

import (
	"bytes"
	"fmt"
	"strings"

	"nodo/agent/internal/ts"
)

// watch notices that the channel's streams are no longer those the encoder was started for: a channel that jumps to
// its backup source, or to its waiting screen, may come with another codec or picture size.
type watch struct {
	an    *ts.Analyzer
	rest  []byte
	video uint16
	h264  bool
	have  string // the streams the encoder knows
	sps   []byte // the picture's parameters it knows
	next  []byte // others, seen once
}

func newWatch() *watch { return &watch{an: ts.NewAnalyzer(0)} }

// feed reads a chunk of the channel. layout says its streams changed; picture, that an H.264 picture did (size,
// profile): only a copied one minds.
func (w *watch) feed(b []byte) (layout, picture bool) {
	w.rest = append(w.rest, b...)
	i := 0
	for ; i+ts.PacketSize <= len(w.rest); i += ts.PacketSize {
		p := w.rest[i : i+ts.PacketSize]
		if p[0] != 0x47 {
			continue
		}
		if w.an.Feed(p) {
			layout = w.program() || layout
		}
		if w.h264 && ts.PID(p) == w.video && ts.PUSI(p) {
			picture = w.parameters(p) || picture
		}
	}
	w.rest = append(w.rest[:0], w.rest[i:]...)
	return layout, picture
}

func (w *watch) program() bool {
	var id strings.Builder
	w.video, w.h264 = 0, false
	for _, s := range w.an.Current().Streams {
		if s.Kind != ts.KindVideo && s.Kind != ts.KindAudio {
			continue
		}
		if s.Kind == ts.KindVideo && w.video == 0 {
			w.video, w.h264 = s.PID, s.Codec == "h264"
		}
		fmt.Fprintf(&id, "%d:%s ", s.PID, s.Codec)
	}
	changed := w.have != "" && w.have != id.String()
	w.have = id.String()
	return changed
}

// parameters looks at the sequence parameters a picture starts with. Two in a row must agree: one may be damaged.
func (w *watch) parameters(p []byte) bool {
	off := ts.PayloadOffset(p)
	if off < 0 || off >= len(p) {
		return false
	}
	sps := findSPS(p[off:])
	switch {
	case sps == nil || bytes.Equal(sps, w.sps):
		w.next = nil
		return false
	case w.sps == nil:
		w.sps = bytes.Clone(sps)
		return false
	case !bytes.Equal(sps, w.next):
		w.next = bytes.Clone(sps)
		return false
	}
	w.sps, w.next = w.next, nil
	return true
}

// findSPS is the H.264 sequence parameter set of a piece of video, when it is there whole.
func findSPS(b []byte) []byte {
	mark := []byte{0, 0, 1}
	for {
		i := bytes.Index(b, mark)
		if i < 0 || i+4 > len(b) {
			return nil
		}
		b = b[i+3:]
		if b[0]&0x1F != 7 {
			continue
		}
		end := bytes.Index(b, mark)
		if end < 0 {
			return nil
		}
		return bytes.TrimRight(b[:end], "\x00")
	}
}
