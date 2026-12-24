package iptv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HLS radios. Many stations (and the big broadcasters) give an .m3u8 instead of an Icecast stream. This Nodo follows
// the live playlist and sends the audio of each new segment, one after the other, as one continuous stream: the TV
// plays it exactly as an Icecast station, so no player needs to know about HLS. Segments may be packed audio (AAC
// in ADTS, MP3, with or without an ID3 tag in front) or MPEG-TS, whose first audio track is taken out. Encrypted
// streams and fMP4 segments are not taken: the probe says which.

var (
	errRadioHLSKey  = errors.New("hls: encrypted")
	errRadioHLSFMP4 = errors.New("hls: fmp4 segments")
	errRadioStalled = errors.New("hls: the playlist stopped moving")
)

// hlsPlaylist is what openStream found when an address gave an HLS playlist: where it is and what it said.
type hlsPlaylist struct {
	url  *url.URL
	body []byte
}

func (h *hlsPlaylist) Error() string { return "hls playlist" }

// hlsList is a playlist read: a master one (variants) or a media one (segments).
type hlsList struct {
	variants []hlsVariant
	audio    map[string]string // audio group → the URI of its rendition (the default one first)
	target   time.Duration
	seq      int64
	segs     []string
	ended    bool
	key      bool
	fmp4     bool
}

type hlsVariant struct {
	uri       string
	bandwidth int
	audio     string // its audio group
	video     bool   // its codecs name a video one
}

// hlsAttrs reads an attribute list: KEY=value,KEY="a, quoted value".
func hlsAttrs(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		eq := strings.IndexByte(s, '=')
		if eq < 0 {
			break
		}
		k := strings.ToUpper(strings.TrimSpace(s[:eq]))
		s = s[eq+1:]
		var v string
		if strings.HasPrefix(s, `"`) {
			end := strings.IndexByte(s[1:], '"')
			if end < 0 {
				v, s = s[1:], ""
			} else {
				v, s = s[1:1+end], s[2+end:]
			}
			s = strings.TrimPrefix(s, ",")
		} else if c := strings.IndexByte(s, ','); c >= 0 {
			v, s = s[:c], s[c+1:]
		} else {
			v, s = s, ""
		}
		out[k] = v
	}
	return out
}

func parseHLS(base *url.URL, body []byte) hlsList {
	l := hlsList{audio: map[string]string{}, target: 6 * time.Second}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	var pending *hlsVariant
	resolve := func(ref string) string {
		u, err := url.Parse(strings.TrimSpace(ref))
		if err != nil {
			return ""
		}
		return base.ResolveReference(u).String()
	}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		tag, val, _ := strings.Cut(line, ":")
		switch {
		case line == "":
		case tag == "#EXT-X-STREAM-INF":
			a := hlsAttrs(val)
			bw, _ := strconv.Atoi(a["BANDWIDTH"])
			c := strings.ToLower(a["CODECS"])
			pending = &hlsVariant{bandwidth: bw, audio: a["AUDIO"],
				video: strings.Contains(c, "avc") || strings.Contains(c, "hvc") || strings.Contains(c, "hev") || strings.Contains(c, "vp0") || strings.Contains(c, "av01")}
		case tag == "#EXT-X-MEDIA":
			a := hlsAttrs(val)
			if strings.EqualFold(a["TYPE"], "AUDIO") && a["URI"] != "" {
				if _, have := l.audio[a["GROUP-ID"]]; !have || strings.EqualFold(a["DEFAULT"], "YES") {
					l.audio[a["GROUP-ID"]] = resolve(a["URI"])
				}
			}
		case tag == "#EXT-X-TARGETDURATION":
			if n, err := strconv.ParseFloat(val, 64); err == nil && n > 0 && n < 120 {
				l.target = time.Duration(n * float64(time.Second))
			}
		case tag == "#EXT-X-MEDIA-SEQUENCE":
			l.seq, _ = strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		case tag == "#EXT-X-ENDLIST":
			l.ended = true
		case tag == "#EXT-X-KEY":
			if m := strings.ToUpper(hlsAttrs(val)["METHOD"]); m != "" && m != "NONE" {
				l.key = true
			}
		case tag == "#EXT-X-MAP":
			l.fmp4 = true
		case strings.HasPrefix(line, "#"):
		case pending != nil:
			pending.uri = resolve(line)
			l.variants = append(l.variants, *pending)
			pending = nil
		default:
			l.segs = append(l.segs, resolve(line))
		}
	}
	return l
}

// pick chooses what a radio plays of a master playlist: the audio rendition of a video variant, else the best
// variant up to 320 kbit/s (the lightest when all are heavier).
func (l hlsList) pick() string {
	best, light := -1, -1
	for i, v := range l.variants {
		if v.bandwidth <= 320000 && (best < 0 || v.bandwidth > l.variants[best].bandwidth) {
			best = i
		}
		if light < 0 || v.bandwidth < l.variants[light].bandwidth {
			light = i
		}
	}
	if best < 0 {
		best = light
	}
	if best < 0 {
		return ""
	}
	if v := l.variants[best]; v.video && l.audio[v.audio] != "" {
		return l.audio[v.audio]
	}
	return l.variants[best].uri
}

// hlsRadio reads a live HLS playlist as one audio stream.
type hlsRadio struct {
	ctx      context.Context
	playlist *url.URL
	next     int64 // the media sequence of the next segment to send
	queue    []string
	target   time.Duration
	ended    bool
	loaded   time.Time // when the playlist last brought something new
	buf      []byte
	ts       *tsAudio
	ctype    string
}

func hlsGet(ctx context.Context, raw string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "NodoTV/1 (radio)")
	resp, err := radioClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, errors.New("the station answered " + strconv.Itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return b, resp.Request.URL, err
}

// openHLS starts an HLS radio at its live edge and reads its first segment, to know the audio's type.
func openHLS(ctx context.Context, found *hlsPlaylist) (*hlsRadio, error) {
	where, body := found.url, found.body
	l := parseHLS(where, body)
	for range 2 {
		if len(l.variants) == 0 {
			break
		}
		next := l.pick()
		b, u, err := hlsGet(ctx, next, 256<<10)
		if err != nil {
			return nil, err
		}
		where, l = u, parseHLS(u, b)
	}
	h := &hlsRadio{ctx: ctx, playlist: where}
	if err := h.take(l, true); err != nil {
		return nil, err
	}
	for len(h.buf) == 0 {
		if err := h.fill(); err != nil {
			return nil, err
		}
	}
	return h, nil
}

// take adds a playlist's new segments to the queue; the first time, only the last three (the live edge).
func (h *hlsRadio) take(l hlsList, first bool) error {
	switch {
	case l.key:
		return errRadioHLSKey
	case l.fmp4:
		return errRadioHLSFMP4
	case len(l.segs) == 0 && first:
		return errRadioPlaylist
	}
	h.target, h.ended = l.target, l.ended
	start := 0
	if first {
		if !l.ended && len(l.segs) > 3 {
			start = len(l.segs) - 3
		}
		h.next = l.seq + int64(start)
	} else if skip := h.next - l.seq; skip > 0 {
		start = int(min(skip, int64(len(l.segs))))
	} else if skip < 0 {
		h.next = l.seq // we fell behind the playlist's window: go on from what it still has
	}
	if start < len(l.segs) {
		h.queue = append(h.queue, l.segs[start:]...)
		h.next += int64(len(l.segs) - start)
		h.loaded = time.Now()
	}
	return nil
}

// fill reads the next segment's audio into buf, waiting for the playlist to bring one when none is queued.
func (h *hlsRadio) fill() error {
	for len(h.queue) == 0 {
		if h.ended {
			return io.EOF
		}
		if time.Since(h.loaded) > 3*h.target+10*time.Second {
			return errRadioStalled
		}
		wait := max(h.target/2, time.Second)
		select {
		case <-h.ctx.Done():
			return h.ctx.Err()
		case <-time.After(wait):
		}
		b, u, err := hlsGet(h.ctx, h.playlist.String(), 256<<10)
		if err != nil {
			return err
		}
		if err := h.take(parseHLS(u, b), false); err != nil {
			return err
		}
	}
	seg := h.queue[0]
	h.queue = h.queue[1:]
	b, _, err := hlsGet(h.ctx, seg, 16<<20)
	if err != nil {
		return err
	}
	audio, err := h.audio(b)
	if err != nil {
		return err
	}
	h.buf = append(h.buf[:0], audio...)
	return nil
}

// audio is a segment's audio: a transport stream's first audio track, or packed audio without its ID3 tag.
func (h *hlsRadio) audio(b []byte) ([]byte, error) {
	if len(b) >= 8 && (string(b[4:8]) == "ftyp" || string(b[4:8]) == "styp" || string(b[4:8]) == "moof") {
		return nil, errRadioHLSFMP4
	}
	if len(b) >= 188 && b[0] == 0x47 {
		if h.ts == nil {
			h.ts = &tsAudio{}
		}
		b = h.ts.write(b)
	} else {
		b = skipID3(b)
	}
	if h.ctype == "" && len(b) >= 2 {
		switch {
		case b[0] == 0xff && b[1]&0xf6 == 0xf0:
			h.ctype = "audio/aac"
		case b[0] == 0xff && b[1]&0xe0 == 0xe0:
			h.ctype = "audio/mpeg"
		default:
			return nil, errors.New("the segments carry no audio this Nodo reads")
		}
	}
	return b, nil
}

// skipID3 drops the ID3v2 tags packed audio segments start with (they carry the segment's time).
func skipID3(b []byte) []byte {
	for len(b) >= 10 && string(b[:3]) == "ID3" {
		size := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
		n := 10 + size
		if b[5]&0x10 != 0 {
			n += 10 // a footer
		}
		if n > len(b) {
			return nil
		}
		b = b[n:]
	}
	return b
}

func (h *hlsRadio) Read(p []byte) (int, error) {
	for len(h.buf) == 0 {
		if err := h.fill(); err != nil {
			return 0, err
		}
	}
	n := copy(p, h.buf)
	h.buf = h.buf[n:]
	return n, nil
}
