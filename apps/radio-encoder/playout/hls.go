package playout

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HLS, for the stations and recordings that only give an .m3u8: the booth follows the playlist and gives FFmpeg its
// segments one after another (MPEG-TS, AAC, MP3 or fragmented MP4), whole or with AES-128. Of a playlist with several
// qualities it takes the sound alone when there is one.

const (
	hlsBehind  = 3        // segments from the live end where it begins
	hlsMaxList = 4 << 20  // bytes of a playlist
	hlsMaxPart = 64 << 20 // and of a segment
	hlsTries   = 3
	// hlsQuiet is how long a live playlist may bring nothing new before it is taken for dead.
	hlsQuiet = 30 * time.Second
)

var errHLS = errors.New("that .m3u8 address has no sound this program can take")

// hlsPart is a segment.
type hlsPart struct {
	seq        int64
	address    string
	off, size  int64 // a piece of a file; size 0 is all of it
	key, iv    string
	init       string // the header of fragmented MP4
	song       string // what sounds in it, when the playlist says
	ioff, isiz int64
}

// hlsList is a playlist of segments.
type hlsList struct {
	parts  []hlsPart
	target time.Duration
	ended  bool // it is a recording, or the broadcast ended
}

// hlsReader reads a stream's segments as one.
type hlsReader struct {
	ctx     context.Context
	address string // the playlist of segments
	list    hlsList
	next    int64 // the sequence number that comes
	begun   bool
	header  string // the last fragmented MP4 header given
	keys    map[string][]byte
	buf     bytes.Reader
	news    time.Time // when the playlist last had something new
	heard   relayHeard
}

// openHLS opens a playlist just read from address.
func openHLS(ctx context.Context, address string, raw []byte, heard relayHeard) (*hlsReader, error) {
	if best := hlsPick(raw); best != "" {
		at, err := hlsURL(address, best)
		if err != nil {
			return nil, err
		}
		if raw, err = hlsGet(ctx, at, 0, 0, hlsMaxList); err != nil {
			return nil, err
		}
		address = at
	}
	r := &hlsReader{ctx: ctx, address: address, keys: map[string][]byte{}, news: time.Now(), heard: heard}
	if r.list = parseHLS(address, raw); len(r.list.parts) == 0 {
		return nil, errHLS
	}
	return r, nil
}

func (r *hlsReader) Close() error { return nil }

// finite says it is a recording: at its end it is not opened again.
func (r *hlsReader) finite() bool { return r.list.ended }

func (r *hlsReader) Read(b []byte) (int, error) {
	for r.buf.Len() == 0 {
		if err := r.fill(); err != nil {
			return 0, err
		}
	}
	return r.buf.Read(b)
}

// fill gets the next segment, waiting for it when the broadcast has not made it yet.
func (r *hlsReader) fill() error {
	if !r.begun {
		r.begun = true
		r.next = r.list.parts[0].seq
		if n := len(r.list.parts); !r.list.ended && n > hlsBehind {
			r.next = r.list.parts[n-hlsBehind].seq
		}
	}
	for {
		for _, p := range r.list.parts {
			if p.seq < r.next {
				continue
			}
			raw, err := r.part(p)
			if err != nil {
				return err
			}
			r.next, r.news = p.seq+1, time.Now()
			r.heard.tellSong(p.song)
			r.buf.Reset(raw)
			return nil
		}
		if r.list.ended {
			return io.EOF
		}
		if time.Since(r.news) > max(hlsQuiet, 4*r.list.target) {
			return errors.New("the station stopped making its broadcast")
		}
		if err := r.wait(min(max(r.list.target/3, 300*time.Millisecond), 3*time.Second)); err != nil {
			return err
		}
		raw, err := r.tries(r.address, 0, 0, hlsMaxList)
		if err != nil {
			return err
		}
		if l := parseHLS(r.address, raw); len(l.parts) > 0 {
			// A broadcast that began again counts from the start.
			if last := l.parts[len(l.parts)-1].seq; last < r.next-1 {
				r.next = l.parts[0].seq
			}
			r.list = l
		} else if l.ended {
			return io.EOF
		}
	}
}

// part is a segment's bytes, with its header before it when it is a new one.
func (r *hlsReader) part(p hlsPart) ([]byte, error) {
	raw, err := r.tries(p.address, p.off, p.size, hlsMaxPart)
	if err != nil {
		return nil, err
	}
	if p.key != "" {
		if raw, err = r.open(raw, p); err != nil {
			return nil, err
		}
	}
	if p.init != "" && p.init != r.header {
		head, err := r.tries(p.init, p.ioff, p.isiz, hlsMaxPart)
		if err != nil {
			return nil, err
		}
		r.header = p.init
		raw = append(head, raw...)
	}
	return raw, nil
}

// open decrypts a segment (AES-128, CBC).
func (r *hlsReader) open(raw []byte, p hlsPart) ([]byte, error) {
	key := r.keys[p.key]
	if key == nil {
		var err error
		if key, err = r.tries(p.key, 0, 0, 1024); err != nil {
			return nil, err
		}
		if len(key) != 16 {
			return nil, errHLS
		}
		r.keys = map[string][]byte{p.key: key}
	}
	iv := make([]byte, 16)
	binary.BigEndian.PutUint64(iv[8:], uint64(p.seq))
	if p.iv != "" {
		h := strings.TrimPrefix(strings.ToLower(p.iv), "0x")
		given, err := hex.DecodeString(strings.Repeat("0", max(0, 32-len(h))) + h)
		if err != nil || len(given) != 16 {
			return nil, errHLS
		}
		iv = given
	}
	block, err := aes.NewCipher(key)
	if err != nil || len(raw) == 0 || len(raw)%16 != 0 {
		return nil, errHLS
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(raw, raw)
	if pad := int(raw[len(raw)-1]); pad >= 1 && pad <= 16 {
		raw = raw[:len(raw)-pad]
	}
	return raw, nil
}

func (r *hlsReader) wait(d time.Duration) error {
	select {
	case <-r.ctx.Done():
		return r.ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// tries asks a few times before giving up.
func (r *hlsReader) tries(address string, off, size, most int64) (raw []byte, err error) {
	for i := range hlsTries {
		if i > 0 {
			if werr := r.wait(500 * time.Millisecond); werr != nil {
				return nil, werr
			}
		}
		if raw, err = hlsGet(r.ctx, address, off, size, most); err == nil {
			return raw, nil
		}
	}
	return nil, err
}

// hlsGet reads an address, or size bytes of it from off.
func hlsGet(ctx context.Context, address string, off, size, most int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", relayAgent)
	if size > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(off+size-1, 10))
	}
	res, err := hlsClient.Do(req)
	if err != nil {
		return nil, plainErr(err)
	}
	defer res.Body.Close()
	var body io.Reader = res.Body
	switch {
	case res.StatusCode == http.StatusOK && size > 0: // it gives all of it
		if _, err := io.CopyN(io.Discard, body, off); err != nil {
			return nil, err
		}
		body = io.LimitReader(body, size)
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent:
		return nil, errors.New("the station answered " + res.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(body, most+1))
	if err == nil && int64(len(raw)) > most {
		err = errHLS
	}
	return raw, err
}

// hlsClient keeps its connections: a stream is many small answers from the same server.
var hlsClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: relayTimeout,
	ResponseHeaderTimeout: relayTimeout, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: 2, ForceAttemptHTTP2: true}}

// hlsURL is an address inside a playlist.
func hlsURL(base, ref string) (string, error) {
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	u, err := b.Parse(ref)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "", errHLS
	}
	return u.String(), nil
}

// hlsPick is, of a playlist of qualities, the address of the one to take, or "" when it is a playlist of segments: the
// sound alone, the best up to about 320 kbps; else the smallest one with picture, whose sound is the same.
func hlsPick(raw []byte) string {
	sounds := map[string]string{} // by group
	var info map[string]string
	audio, audioRate, video, videoRate, group := "", 0, "", 0, ""
	for _, line := range hlsLines(raw) {
		if v, ok := strings.CutPrefix(line, "#EXT-X-MEDIA:"); ok {
			a := hlsAttrs(v)
			if a["TYPE"] == "AUDIO" && a["URI"] != "" && (sounds[a["GROUP-ID"]] == "" || a["DEFAULT"] == "YES") {
				sounds[a["GROUP-ID"]] = a["URI"]
			}
			continue
		}
		if v, ok := strings.CutPrefix(line, "#EXT-X-STREAM-INF:"); ok {
			info = hlsAttrs(v)
			continue
		}
		if strings.HasPrefix(line, "#") || info == nil {
			continue
		}
		rate, _ := strconv.Atoi(info["BANDWIDTH"])
		codecs := strings.ToLower(info["CODECS"])
		picture := info["RESOLUTION"] != "" || info["VIDEO"] != ""
		for _, c := range []string{"avc", "hvc", "hev", "av01", "vp0", "mp4v"} {
			picture = picture || strings.Contains(codecs, c)
		}
		const enough = 400_000
		if picture {
			if video == "" || rate < videoRate {
				video, videoRate, group = line, rate, info["AUDIO"]
			}
		} else if audio == "" || rate <= enough && (rate > audioRate || audioRate > enough) || rate < audioRate && audioRate > enough {
			audio, audioRate = line, rate
		}
		info = nil
	}
	switch {
	case audio != "":
		return audio
	case sounds[group] != "":
		return sounds[group]
	}
	return video
}

// parseHLS reads a playlist of segments.
func parseHLS(base string, raw []byte) hlsList {
	l := hlsList{target: 6 * time.Second}
	var p hlsPart // what the next segment has
	var seq, rangeEnd int64
	segment := false
	for _, line := range hlsLines(raw) {
		tag, v, _ := strings.Cut(line, ":")
		switch {
		case tag == "#EXT-X-TARGETDURATION":
			if n, _ := strconv.Atoi(v); n > 0 && n < 3600 {
				l.target = time.Duration(n) * time.Second
			}
		case tag == "#EXT-X-MEDIA-SEQUENCE":
			seq, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		case tag == "#EXT-X-ENDLIST":
			l.ended = true
		case tag == "#EXTINF":
			segment, p.song = true, hlsSong(v)
		case tag == "#EXT-X-BYTERANGE":
			p.off, p.size = hlsRange(v, rangeEnd)
		case tag == "#EXT-X-KEY":
			a := hlsAttrs(v)
			p.key, p.iv = "", a["IV"]
			switch a["METHOD"] {
			case "NONE":
			case "AES-128":
				at, err := hlsURL(base, a["URI"])
				if err != nil {
					return hlsList{}
				}
				p.key = at
			default: // the ones with a licence
				return hlsList{}
			}
		case tag == "#EXT-X-MAP":
			a := hlsAttrs(v)
			at, err := hlsURL(base, a["URI"])
			if err != nil {
				return hlsList{}
			}
			p.init = at
			p.ioff, p.isiz = hlsRange(a["BYTERANGE"], 0)
		case strings.HasPrefix(line, "#") || !segment:
		default:
			at, err := hlsURL(base, line)
			if err != nil {
				return hlsList{}
			}
			p.address, p.seq = at, seq
			l.parts = append(l.parts, p)
			seq++
			rangeEnd = p.off + p.size
			p.off, p.size, segment = 0, 0, false
		}
	}
	return l
}

// hlsRange reads LENGTH[@OFFSET]; with no offset it follows the one before.
func hlsRange(v string, after int64) (off, size int64) {
	n, at, ok := strings.Cut(strings.TrimSpace(v), "@")
	size, _ = strconv.ParseInt(n, 10, 64)
	if off = after; ok {
		off, _ = strconv.ParseInt(at, 10, 64)
	}
	return max(off, 0), min(max(size, 0), hlsMaxPart)
}

func hlsLines(raw []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff")); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// hlsAttrs reads NAME=value,NAME="value, with commas".
func hlsAttrs(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		var v string
		if strings.HasPrefix(rest, `"`) {
			v, rest, _ = strings.Cut(rest[1:], `"`)
			_, rest, _ = strings.Cut(rest, ",")
		} else {
			v, rest, _ = strings.Cut(rest, ",")
		}
		out[strings.TrimSpace(name)] = strings.TrimSpace(v)
		s = rest
	}
	return out
}
