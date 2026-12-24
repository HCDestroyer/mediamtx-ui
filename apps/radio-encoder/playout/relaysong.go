package playout

import (
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"nodo/radioenc/engine"
)

// What sounds on the other station: its server says it between the sound (ICY, as Icecast, SHOUTcast and Nodo Radio do)
// or in the playlist (HLS). The booth reads it ahead of the sound, so each song waits for its place in what the deck
// gives: the title changes with the music.

const (
	maxSong  = 200 // characters of a title
	maxHeard = 64  // songs waiting for their sound
)

// relayHeard gets what a station says of itself. Nil hears nothing.
type relayHeard = *heardOf

type heardOf struct {
	decoded atomic.Int64 // frames the deck decoded so far
	whole   atomic.Bool  // it was a recording, and it got to its end

	mu      sync.Mutex
	station string // its name
	named   bool   // the operator gave it one: what it calls itself does not count
	last    string // the last song told
	waiting []heardSong
	song    string // the one that sounds
}

type heardSong struct {
	at   int64 // the frame it begins at
	song string
}

func (h *heardOf) tellStation(name string) {
	if h == nil {
		return
	}
	if name = cleanSong([]byte(name)); name != "" {
		h.mu.Lock()
		if !h.named {
			h.station = name
		}
		h.mu.Unlock()
	}
}

func (h *heardOf) tellSong(song string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if song == h.last {
		return
	}
	h.last = song
	if len(h.waiting) == maxHeard {
		h.waiting = h.waiting[1:]
	}
	h.waiting = append(h.waiting, heardSong{at: h.decoded.Load(), song: song})
}

// due is the song that sounds once the deck has given so many frames, and whether it is a new one.
func (h *heardOf) due(given int64) (song string, news bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	was := h.song
	for len(h.waiting) > 0 && h.waiting[0].at <= given {
		h.song, h.waiting = h.waiting[0].song, h.waiting[1:]
	}
	return h.song, h.song != was
}

// logName is the station as the log writes it when it begins: its name, and what sounds.
func (h *heardOf) logName(host string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	name := h.station
	if name == "" {
		name = host
	}
	if h.song != "" {
		name += ": " + h.song
	}
	return name
}

// shown is the deck's track as the page shows it: of another station, the song that sounds there and its name.
func (d *deck) shown() Track {
	t := d.t
	if !strings.HasPrefix(t.Path, relayPath) {
		return t
	}
	d.heard.mu.Lock()
	defer d.heard.mu.Unlock()
	if d.heard.station != "" {
		t.Title = d.heard.station
	}
	if d.heard.song != "" {
		t.Artist, t.Title = t.Title, d.heard.song
	}
	return t
}

// cleanSong is a title as text: one line, no control characters, not endless. A lone «-» is what some servers send
// when they have none.
func cleanSong(raw []byte) string {
	s := strings.Join(strings.FieldsFunc(engine.Text(raw), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxSong {
		s = strings.TrimSpace(string(r[:maxSong]))
	}
	if strings.Trim(s, "- ") == "" {
		return ""
	}
	return s
}

// icyBody takes the title blocks out of a stream: one every so many bytes of sound, with its length in 16-byte units.
type icyBody struct {
	io.ReadCloser
	every, left int
	song        func(string)
}

func (b *icyBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.left == 0 {
		var size [1]byte
		if _, err := io.ReadFull(b.ReadCloser, size[:]); err != nil {
			return 0, err
		}
		if size[0] > 0 {
			block := make([]byte, int(size[0])*16)
			if _, err := io.ReadFull(b.ReadCloser, block); err != nil {
				return 0, err
			}
			if song, ok := icySong(string(block)); ok {
				b.song(song)
			}
		}
		b.left = b.every
	}
	n, err := b.ReadCloser.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

// icySong is the title in a block: StreamTitle='…'; and maybe more fields.
func icySong(block string) (string, bool) {
	_, rest, ok := strings.Cut(strings.TrimRight(block, "\x00"), "StreamTitle='")
	if !ok {
		return "", false
	}
	end := strings.Index(rest, "';")
	if end < 0 {
		end = strings.LastIndex(rest, "'")
	}
	if end < 0 {
		return "", false
	}
	return cleanSong([]byte(rest[:end])), true
}

// hlsSong is the song in what follows #EXTINF: «10.0,Artist - Title», or the fields title="…",artist="…". Any other
// text there is a segment's name, not a song's.
func hlsSong(v string) string {
	_, text, _ := strings.Cut(v, ",")
	if a := hlsAttrs(text); strings.Contains(text, `title="`) && a["title"] != "" {
		if a["artist"] != "" {
			return cleanSong([]byte(a["artist"] + " - " + a["title"]))
		}
		return cleanSong([]byte(a["title"]))
	}
	if strings.Contains(text, " - ") {
		return cleanSong([]byte(text))
	}
	return ""
}
