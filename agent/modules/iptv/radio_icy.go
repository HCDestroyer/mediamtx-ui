package iptv

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Now playing. A station that sends ICY metadata (Icecast, SHOUTcast, Nodo Radio) puts the song's title into the
// stream every icy-metaint bytes. The relay asks for it, takes those blocks out of the audio (a TV's player would
// hear them as clicks) and keeps the last title while someone listens; GET /nodo/v1/radios/now gives it to the TVs.

// icyReader passes a stream's audio and takes out the metadata block that follows every metaint bytes of it.
type icyReader struct {
	r       io.Reader
	metaint int
	left    int                // audio bytes before the next block
	title   func(string, bool) // called on each block: the title, and whether the block carried one
}

func newICYReader(r io.Reader, metaint int, title func(string, bool)) *icyReader {
	return &icyReader{r: r, metaint: metaint, left: metaint, title: title}
}

func (c *icyReader) Read(p []byte) (int, error) {
	for c.left == 0 {
		var l [1]byte
		if _, err := io.ReadFull(c.r, l[:]); err != nil {
			return 0, err
		}
		meta := []byte(nil)
		if n := int(l[0]) * 16; n > 0 {
			meta = make([]byte, n)
			if _, err := io.ReadFull(c.r, meta); err != nil {
				return 0, err
			}
		}
		t, ok := streamTitle(meta)
		if c.title != nil {
			c.title(t, ok)
		}
		c.left = c.metaint
	}
	if len(p) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= n
	return n, err
}

// streamTitle reads StreamTitle='…'; out of a metadata block. A title may hold an apostrophe, so it ends at "';".
func streamTitle(meta []byte) (string, bool) {
	meta = bytes.TrimRight(meta, "\x00")
	i := bytes.Index(meta, []byte("StreamTitle='"))
	if i < 0 {
		return "", false
	}
	rest := meta[i+len("StreamTitle='"):]
	if j := bytes.Index(rest, []byte("';")); j >= 0 {
		rest = rest[:j]
	} else {
		rest = bytes.TrimSuffix(rest, []byte("'"))
	}
	s := string(rest)
	if !utf8.ValidString(s) {
		// Old servers send Latin-1: every byte is the code point of the same number.
		r := make([]rune, len(rest))
		for k, b := range rest {
			r[k] = rune(b)
		}
		s = string(r)
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == " - " || s == "-" {
		s = ""
	}
	if utf8.RuneCountInString(s) > 160 {
		s = string([]rune(s)[:160]) + "…"
	}
	return s, true
}

// icyMetaint is the station's icy-metaint, 0 when it sends no titles.
func icyMetaint(h http.Header) int {
	n, err := strconv.Atoi(strings.TrimSpace(h.Get("Icy-Metaint")))
	if err != nil || n <= 0 || n > 1<<20 {
		return 0
	}
	return n
}

// ---- what plays now, per station ----

type radioPlaying struct {
	title     string
	listeners int
}

// listen counts a listener of a station; the returned function ends it. The title goes with the last listener.
func (s *radioState) listen(id int64) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.playing == nil {
		s.playing = map[int64]*radioPlaying{}
	}
	p := s.playing[id]
	if p == nil {
		p = &radioPlaying{}
		s.playing[id] = p
	}
	p.listeners++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.listeners--; p.listeners <= 0 && s.playing[id] == p {
			delete(s.playing, id)
		}
	}
}

// heard records the title a station's stream carried.
func (s *radioState) heard(id int64, title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.playing[id]; p != nil {
		p.title = title
	}
}

// title is what a station plays now, "" when nobody listens or it says nothing.
func (s *radioState) title(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.playing[id]; p != nil {
		return p.title
	}
	return ""
}

// deviceRadiosNow answers GET /nodo/v1/radios/now: the titles the stations the device hears are playing, by key.
// Only stations someone listens to through this Nodo have one, which is the station the TV asking is playing.
func (m *Module) deviceRadiosNow(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	out := struct {
		Now map[string]string `json:"now"`
	}{Now: map[string]string{}}
	if d.State == DevEnabled {
		if sub, err := m.store.Subscriber(d.SubscriberID); err == nil && m.store.CanWatch(sub) {
			list, err := m.store.Radios()
			if err != nil {
				problem(w, http.StatusInternalServerError, "error", "server error")
				return
			}
			for _, st := range list {
				if t := m.radio.title(st.ID); t != "" && st.For(sub) {
					out.Now["radio:"+strconv.FormatInt(st.ID, 10)] = t
				}
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}
