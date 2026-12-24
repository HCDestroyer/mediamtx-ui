package radio

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// HLS: the same audio as a list of short files, which phones follow from one network to another and web caches can
// serve. /<name>-<key>.m3u8 lists the station and its other qualities, and the player picks by its connection. A
// segment is a stretch of the ring between two frames, so cutting costs nothing and nothing is encoded again; it goes
// out as "packed audio": the MP3 or AAC frames after an ID3 tag with their time. Ogg has no place in HLS.
//
// Nobody stays connected, so a listener is whoever asked for a playlist lately: the main one gives each player its own
// address, and it counts like the rest (limits, license, audience).

const (
	hlsTarget = 6 * time.Second // play time of a segment
	hlsList   = 6               // segments in a playlist
	hlsKept   = hlsList + 4     // segments served: slow players still ask for the ones that left the list
	hlsIdle   = 25 * time.Second
	// hlsPerAddr is the players of one address: phone companies put many behind the same one.
	hlsPerAddr = 500
)

var hlsSessionRe = regexp.MustCompile(`^[a-z0-9]{8,32}$`)

// segment is a stretch of the ring.
type segment struct {
	seq    uint64
	off    uint64
	n      int
	at     time.Time // when it was on the air; its place in the stream's time too, so every quality shares it
	t, dur time.Duration
	format Format
	rate   int
	title  string
	// fresh: what is before does not continue into it (another format or sample rate, or a stop).
	fresh bool
	data  atomic.Pointer[[]byte] // what is served, made the first time someone asks
}

// segmenter cuts a mount's audio; the mount's lock guards it.
type segmenter struct {
	next  uint64 // sequence number of the next segment
	open  *segment
	segs  []*segment
	drops uint64           // fresh segments that left the list
	now   func() time.Time // tests write faster than the clock; nil is time.Now
}

func hlsFormat(f Format) bool { return f == FormatMP3 || f == FormatAAC }

// cutLocked is called before a frame is written at a point where players may start.
func (m *mount) cutLocked() {
	s := &m.hls
	if o := s.open; o != nil {
		same := o.format == m.format && o.rate == m.rate
		if same && m.t-o.t < hlsTarget {
			return
		}
		m.closeSegmentLocked()
	}
	if !hlsFormat(m.format) {
		return
	}
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	if s.next == 0 {
		// The numbers go on after a restart: players and caches would take a repeated one for the old audio.
		s.next = uint64(now().Unix())
	}
	o := &segment{seq: s.next, off: m.head, at: now(), t: m.t, format: m.format, rate: m.rate, title: m.title}
	if len(s.segs) > 0 {
		last := s.segs[len(s.segs)-1]
		o.fresh = last.format != o.format || last.rate != o.rate
		// The booths' audio comes in bursts: the clock follows the play time unless it really stopped.
		if want := last.at.Add(last.dur); o.at.Sub(want).Abs() < 2*time.Second {
			o.at = want
		} else {
			o.fresh = true
		}
	}
	s.next++
	s.open = o
}

func (m *mount) closeSegmentLocked() {
	s := &m.hls
	o := s.open
	s.open = nil
	if o == nil {
		return
	}
	if o.dur, o.n = m.t-o.t, int(m.head-o.off); o.n == 0 || o.n >= ringSize {
		return
	}
	s.segs = append(s.segs, o)
	if len(s.segs) > hlsKept {
		s.segs = append([]*segment(nil), s.segs[len(s.segs)-hlsKept:]...)
	}
	// The one that just left the list; it is still served for a while.
	if i := len(s.segs) - hlsList - 1; i >= 0 && s.segs[i].fresh {
		s.drops++
	}
}

// hlsView is what the playlists need: the segments listed and how many fresh ones went before.
func (m *mount) hlsView() (segs []*segment, drops uint64, onAir bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	// Off the air for good, the players are told so instead of waiting on a list that does not move.
	onAir = !m.closed && (m.active != nil || time.Since(m.onAirAt) < offAirGrace)
	return m.hls.segs[max(0, len(m.hls.segs)-hlsList):], m.hls.drops, onAir
}

// segmentData is a segment as it is served; nil when it is gone.
func (m *mount) segmentData(seq uint64) (*segment, []byte) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.hls.segs {
		if s.seq != seq {
			continue
		}
		if d := s.data.Load(); d != nil {
			return s, *d
		}
		if s.off < m.oldestLocked() {
			return s, nil
		}
		b := append(make([]byte, 0, s.n+256), id3Tag(s.at, s.title)...)
		i := int(s.off % ringSize)
		first := min(s.n, ringSize-i)
		b = append(append(b, m.data[i:i+first]...), m.data[:s.n-first]...)
		s.data.Store(&b)
		return s, b
	}
	return nil, nil
}

// id3Tag is what a packed audio segment starts with: its time on the 90 kHz clock, and the title.
func id3Tag(at time.Time, title string) []byte {
	size := func(n int) []byte {
		return []byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
	}
	frame := func(id string, data []byte) []byte {
		return append(append(append([]byte(id), size(len(data))...), 0, 0), data...)
	}
	ticks := uint64(at.UnixMicro()) * 9 / 100 & (1<<33 - 1)
	body := frame("PRIV", binary.BigEndian.AppendUint64([]byte("com.apple.streaming.transportStreamTimestamp\x00"), ticks))
	if title != "" {
		body = append(body, frame("TIT2", append([]byte{3}, title...))...) // 3: UTF-8
	}
	return append(append([]byte{'I', 'D', '3', 4, 0, 0}, size(len(body))...), body...)
}

// ---- playlists ----

// hlsPlaylist lists a mount's segments; empty when there is none yet.
func (m *mount) hlsPlaylist() (string, bool) {
	segs, drops, onAir := m.hlsView()
	if !onAir {
		return "", false
	}
	if len(segs) == 0 {
		return "", true
	}
	target := hlsTarget
	for _, s := range segs {
		target = max(target, s.dur.Round(time.Second))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n",
		int(target.Seconds()), segs[0].seq)
	if drops > 0 {
		fmt.Fprintf(&b, "#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", drops)
	}
	for _, s := range segs {
		if s.fresh {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n#EXTINF:%.5f,%s\n%d.%s\n",
			s.at.UTC().Format("2006-01-02T15:04:05.000Z"), s.dur.Seconds(), oneLine(s.title), s.seq, s.format)
	}
	return b.String(), true
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
}

// hlsRates is what a mount's segments take, in bits per second: the most and the average.
func (m *mount) hlsRates() (peak, average int, format Format) {
	segs, _, onAir := m.hlsView()
	if !onAir || len(segs) == 0 {
		return 0, 0, FormatUnknown
	}
	bits, secs := 0.0, 0.0
	for _, s := range segs {
		n, d := float64(s.n+100)*8, s.dur.Seconds()
		if d >= 1 {
			peak = max(peak, int(math.Ceil(n/d)))
		}
		bits, secs = bits+n, secs+d
	}
	average = int(math.Ceil(bits / max(secs, 0.1)))
	return max(peak, average), average, segs[len(segs)-1].format
}

// hlsReady says whether a station can be heard with HLS now, itself or in another quality.
func (m *Module) hlsReady(s Station) bool {
	ids := []string{s.ID}
	for _, o := range s.Outputs {
		ids = append(ids, o.ID)
	}
	for _, id := range ids {
		if _, mt, ok := m.lookup(id); ok {
			if _, _, f := mt.hlsRates(); f != FormatUnknown {
				return true
			}
		}
	}
	return false
}

// hlsMaster answers <address>.m3u8: the qualities, with an address of its own for whoever asks. A player that comes
// back may say who it was (?s=), so that it does not count twice.
func (s *server) hlsMaster(c net.Conn, req *http.Request, st Station, id string) {
	type variant struct{ id, path string }
	list := []variant{{id, s.m.listenPathOf(id)}}
	for _, o := range st.Outputs {
		if o.ID == id { // the address of one quality: only that one
			list = list[:1]
			break
		}
		if !o.Disabled {
			list = append(list, variant{o.ID, outputPath(st, o)})
		}
	}
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	session, n, starting := req.URL.Query().Get("s"), 0, false
	if !hlsSessionRe.MatchString(session) {
		session = newKey()
	}
	for _, v := range list {
		_, mt, ok := s.m.lookup(v.id)
		if !ok {
			continue
		}
		peak, average, format := mt.hlsRates()
		codec := map[Format]string{FormatMP3: "mp4a.40.34", FormatAAC: "mp4a.40.2"}[format]
		if codec == "" {
			if v := mt.view(); v.OnAir && (v.Format == FormatMP3 || v.Format == FormatAAC || v.Format == FormatUnknown) {
				starting = true
			}
			continue
		}
		n++
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,AVERAGE-BANDWIDTH=%d,CODECS=\"%s\"\n%s/hls.m3u8?s=%s\n",
			peak, average, codec, strings.TrimPrefix(v.path, "/"), session)
	}
	if n == 0 && starting { // on the air, and its first segments not cut yet
		respond(c, http.StatusServiceUnavailable, "text/plain", http.Header{"Retry-After": {"3"}}, "starting\n")
		return
	}
	if n == 0 {
		respond(c, http.StatusNotFound, "text/plain", nil, "nothing to play with HLS now\n")
		return
	}
	respond(c, http.StatusOK, "application/vnd.apple.mpegurl", http.Header{"Cache-Control": {"no-store"}}, b.String())
}

// hlsFile answers what is under a mount's address: hls.m3u8 and the segments.
func (s *server) hlsFile(c net.Conn, req *http.Request, st Station, mt *mount, file string) {
	if file == "hls.m3u8" {
		list, onAir := mt.hlsPlaylist()
		switch {
		case !onAir:
			respond(c, http.StatusNotFound, "text/plain", nil, "the station is off the air\n")
		case list == "":
			respond(c, http.StatusServiceUnavailable, "text/plain", http.Header{"Retry-After": {"3"}}, "starting\n")
		case !s.hlsListener(c, req, st, mt):
			respond(c, http.StatusServiceUnavailable, "text/plain", nil, "the server is full\n")
		default:
			respond(c, http.StatusOK, "application/vnd.apple.mpegurl", http.Header{"Cache-Control": {"no-store"}}, list)
		}
		return
	}
	name, ext, _ := strings.Cut(file, ".")
	seq, err := strconv.ParseUint(name, 10, 64)
	if err == nil {
		if sg, data := mt.segmentData(seq); data != nil && string(sg.format) == ext {
			respondBytes(c, http.StatusOK, sg.format.ContentType(""), http.Header{"Cache-Control": {"public, max-age=120, immutable"}}, data)
			mt.bytesOut.Add(uint64(len(data)))
			return
		}
	}
	respond(c, http.StatusNotFound, "text/plain", nil, "not found\n")
}

// ---- listeners ----

// hlsSession is a player that follows a playlist. It is a listener from its second request on: asking for the
// playlist once and leaving takes no place.
type hlsSession struct {
	l    *listener
	in   bool // counted as a listener of mt
	mt   *mount
	seen time.Time
	seq  uint64 // the last segment listed to it
}

// hlsSessions are the server's.
type hlsSessions struct {
	mu   sync.Mutex
	all  map[string]*hlsSession
	addr map[string]int
}

// hlsListener notes that a player asked for a playlist; false when there is no room for one more.
func (s *server) hlsListener(c net.Conn, req *http.Request, st Station, mt *mount) bool {
	id := req.URL.Query().Get("s")
	ip, agent := clientIP(c, req.Header), req.Header.Get("User-Agent")
	if !hlsSessionRe.MatchString(id) {
		id = ip + " " + agent // whoever opened the playlist itself
	}
	h := &s.hls
	h.mu.Lock()
	defer h.mu.Unlock()
	x := h.all[id]
	if x == nil {
		if h.addr[ip] >= hlsPerAddr || s.full() {
			return false
		}
		if !mt.room(st.MaxListeners) || len(h.all) >= connMax {
			return false
		}
		x = &hlsSession{l: &listener{addr: ip, agent: agent, since: time.Now(), kick: func() {}}, mt: mt}
		h.all[id] = x
		h.addr[ip]++
	} else if !x.in {
		if s.full() || !mt.follow(x.l, true, st.MaxListeners) {
			return false
		}
		x.in, x.mt = true, mt
		s.m.lic.listened(s.live.Add(1))
	} else if x.mt != mt { // the player changed quality
		if !mt.follow(x.l, false, 0) {
			return false
		}
		x.mt.leave(x.l)
		x.mt, x.seq = mt, 0
	}
	x.seen = time.Now()
	segs, _, _ := mt.hlsView()
	if x.seq == 0 && len(segs) > 3 {
		segs = segs[len(segs)-3:] // where players start
	}
	for _, sg := range segs {
		if sg.seq > x.seq {
			x.l.bytes.Add(uint64(sg.n))
			x.seq = sg.seq
		}
	}
	return true
}

// room says whether one more listener fits.
func (m *mount) room(limit int) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return !m.closed && (limit <= 0 || len(m.listeners) < limit)
}

// follow adds a listener that asks for files instead of reading the ring.
func (m *mount) follow(l *listener, first bool, limit int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || (limit > 0 && len(m.listeners) >= limit) {
		return false
	}
	m.listeners[l] = struct{}{}
	if first {
		m.sessions++
	}
	m.peak = max(m.peak, len(m.listeners))
	return true
}

// runHLS lets go of the players that stopped asking.
func (s *server) runHLS(ctx context.Context) {
	defer s.wg.Done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.dropHLS(time.Time{})
			return
		case now := <-t.C:
			s.dropHLS(now.Add(-hlsIdle))
		}
	}
}

// dropHLS ends the sessions not seen since then; all of them with the zero time.
func (s *server) dropHLS(since time.Time) {
	h := &s.hls
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, x := range h.all {
		if !since.IsZero() && x.seen.After(since) {
			continue
		}
		if x.in {
			x.mt.leave(x.l)
			s.live.Add(-1)
		}
		delete(h.all, id)
		if h.addr[x.l.addr]--; h.addr[x.l.addr] <= 0 {
			delete(h.addr, x.l.addr)
		}
	}
}

// full says whether the server's or the license's listeners are all taken.
func (s *server) full() bool {
	live, cfg := s.live.Load(), s.m.settings()
	limits, _ := s.m.lic.limits()
	return (cfg.MaxListeners > 0 && live >= int64(cfg.MaxListeners)) || (limits.Listeners > 0 && live >= int64(limits.Listeners))
}
