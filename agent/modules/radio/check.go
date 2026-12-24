package radio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	srt "github.com/datarhei/gosrt"
)

const (
	// checkMax is the most a speed test may send, and checkTime the longest it may take.
	checkMax  = 64 << 20
	checkTime = 20 * time.Second
)

// checkAnswer is what /nodo/check says: whose password it was, and how fast the body came.
type checkAnswer struct {
	OK      bool     `json:"ok"`
	Station string   `json:"station"`
	Input   string   `json:"input"`
	Bytes   int64    `json:"bytes"`
	Millis  int64    `json:"ms"`
	Air     checkAir `json:"air"`
}

// checkAir is how the station is now, for a booth that wants to sound like it, to know whether it is the one on the
// air, and to hear it.
type checkAir struct {
	Mine      bool   `json:"mine"`            // this input is the one on the air
	Name      string `json:"name,omitempty"`  // who is on the air, "" nobody
	Codec     string `json:"codec,omitempty"` // mp3, aac or opus
	Kbps      int    `json:"kbps,omitempty"`
	Rate      int    `json:"rate,omitempty"`
	Listeners int    `json:"listeners"`
	Listen    string `json:"listen"` // the listeners' path
}

func (m *Module) checkAir(st Station, in Input) checkAir {
	a := checkAir{Listen: m.listenPathOf(st.ID)}
	_, mt, ok := m.lookup(st.ID)
	if !ok {
		return a
	}
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	a.Listeners = len(mt.listeners)
	if f := mt.active; f != nil {
		a.Name, a.Mine = f.name, !f.hold && f.input == in.ID
	}
	switch mt.format { // what was last on the air, even when nobody is now
	case FormatMP3, FormatAAC:
		a.Codec = string(mt.format)
	case FormatOgg:
		if bytes.Contains(mt.hdr, []byte("OpusHead")) {
			a.Codec = "opus"
		}
	}
	if a.Codec == "" {
		return a
	}
	a.Rate = mt.rate
	if a.Codec == "mp3" {
		a.Kbps = mt.kbps
	} else if mt.active != nil { // these change at every frame: what the source says it sends
		a.Kbps, _ = strconv.Atoi(mt.active.icy["bitrate"])
	}
	return a
}

// check lets a booth test its way here without going on the air: POST /nodo/check?mount=<station> with the
// input's password (Basic auth, like a source) checks the password; a body, read and thrown away, measures the
// booth's upload. Wrong passwords count like a source's.
func (s *server) check(c net.Conn, req *http.Request) {
	st, in, ok := s.boothInput(c, req)
	if !ok {
		return
	}
	if strings.EqualFold(req.Header.Get("Expect"), "100-continue") {
		_, _ = io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\n")
	}
	ans := checkAnswer{OK: true, Station: st.Name, Input: in.Name, Air: s.m.checkAir(st, in)}
	if req.ContentLength != 0 {
		_ = c.SetReadDeadline(time.Now().Add(checkTime))
		body := io.LimitReader(req.Body, checkMax) // req.Body reads br, chunked or not
		buf := make([]byte, 32<<10)
		var first time.Time
		for {
			n, err := body.Read(buf)
			if n > 0 && first.IsZero() {
				first = time.Now()
			}
			ans.Bytes += int64(n)
			if err != nil {
				break
			}
		}
		if !first.IsZero() {
			ans.Millis = time.Since(first).Milliseconds()
		}
	}
	b, _ := json.Marshal(ans)
	respond(c, http.StatusOK, "application/json", nil, string(b)+"\n")
}

// checkPrefix starts the stream id of an SRT test: "check:<station>:<password>" checks the password the way a
// source's is checked, and then, without going on the air, reads what the booth sends and answers every quarter
// of a second with the bytes it got so far, so the booth sees its upload over the very same path.
const checkPrefix = "check:"

func (s *server) checkSRT(c srt.Conn) {
	if !s.trackSRT(c, true) {
		c.Close()
		return
	}
	defer s.trackSRT(c, false)
	defer c.Close()
	end := time.AfterFunc(checkTime, func() { c.Close() }) // gosrt has no read deadlines
	defer end.Stop()
	var got atomic.Int64
	done := make(chan struct{})
	defer close(done)
	// The counts go on a clock, not on each read: a fast booth may send all of it in a fraction of a second.
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			if _, err := fmt.Fprintf(c, "%d\n", got.Load()); err != nil {
				return
			}
			select {
			case <-done:
				return
			case <-t.C:
			}
		}
	}()
	buf := make([]byte, 1500)
	for got.Load() < checkMax {
		n, err := c.Read(buf)
		got.Add(int64(n))
		if err != nil {
			return
		}
	}
}
