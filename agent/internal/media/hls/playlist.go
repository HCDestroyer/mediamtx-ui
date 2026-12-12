package hls

import (
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Limits that keep a hostile or broken playlist from costing memory or time.
const (
	maxPlaylistBytes = 4 << 20
	maxSegments      = 20000
	maxURILen        = 4096
)

// Segment is one media segment of a playlist.
type Segment struct {
	Seq      int64
	URI      string // absolute
	Duration float64
	// Discontinuity is set by #EXT-X-DISCONTINUITY before the segment.
	Discontinuity bool
	// Length and Offset come from #EXT-X-BYTERANGE; Length 0 means the whole resource.
	Length, Offset int64
}

// Playlist is a parsed media playlist.
type Playlist struct {
	TargetDuration float64
	MediaSequence  int64
	DiscSequence   int64
	Segments       []Segment
	// Ended is set by #EXT-X-ENDLIST or #EXT-X-PLAYLIST-TYPE:VOD: nothing will be added.
	Ended bool
}

// Last returns the sequence number of the last segment, or MediaSequence-1 when there is none.
func (p *Playlist) Last() int64 {
	if len(p.Segments) == 0 {
		return p.MediaSequence - 1
	}
	return p.Segments[len(p.Segments)-1].Seq
}

// IsMaster reports whether the text is a master playlist (it lists renditions, not segments).
func IsMaster(text string) bool { return strings.Contains(text, "#EXT-X-STREAM-INF") }

// fmp4Ext are segment extensions of fragmented MP4 / CMAF, which this reader does not remux.
var fmp4Ext = map[string]bool{".m4s": true, ".mp4": true, ".m4v": true, ".m4a": true, ".cmfv": true, ".cmfa": true, ".fmp4": true}

// ParseMedia parses a media playlist. Features the reader cannot handle come back as an unsupported error, so the
// caller can hand the URL to FFmpeg; text that is not a usable playlist comes back as bad-playlist.
func ParseMedia(text string, base *url.URL) (*Playlist, error) {
	if len(text) > maxPlaylistBytes {
		return nil, newErr(KindBadPlaylist, "playlist larger than %d MiB", maxPlaylistBytes>>20)
	}
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "#EXTM3U") {
		return nil, newErr(KindBadPlaylist, "the answer is not an HLS playlist")
	}
	if IsMaster(text) {
		return nil, newErr(KindBadPlaylist, "a master playlist where a media playlist was expected")
	}
	p := &Playlist{}
	var (
		dur        float64
		haveInf    bool
		disc       bool
		length     int64
		offset     int64 = -1
		nextOffset int64 // implicit offset: the end of the previous byte range
		lastURI    string
		seqSet     bool
	)
	for _, raw := range lines[1:] {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		if !strings.HasPrefix(l, "#") {
			if !haveInf {
				continue // a URI without #EXTINF is not a segment of a valid playlist; ignore it
			}
			if len(l) > maxURILen {
				return nil, newErr(KindBadPlaylist, "segment address longer than %d characters", maxURILen)
			}
			ref, err := url.Parse(l)
			if err != nil {
				return nil, newErr(KindBadPlaylist, "a segment address cannot be read")
			}
			abs := base.ResolveReference(ref)
			if abs.Scheme != "http" && abs.Scheme != "https" {
				return nil, newErr(KindBadPlaylist, "segment address is not http or https")
			}
			if fmp4Ext[strings.ToLower(path.Ext(abs.Path))] {
				return nil, Unsupported("segments are fragmented MP4 (CMAF), read through FFmpeg")
			}
			if len(p.Segments) >= maxSegments {
				return nil, newErr(KindBadPlaylist, "more than %d segments", maxSegments)
			}
			s := Segment{Seq: p.MediaSequence + int64(len(p.Segments)), URI: abs.String(), Duration: dur, Discontinuity: disc}
			if length > 0 {
				if offset < 0 { // no explicit offset: continues the previous range of the same resource
					if s.URI != lastURI {
						return nil, newErr(KindBadPlaylist, "byte range without offset on a new resource")
					}
					offset = nextOffset
				}
				s.Length, s.Offset = length, offset
				nextOffset = offset + length
			}
			lastURI = s.URI
			p.Segments = append(p.Segments, s)
			dur, haveInf, disc, length, offset = 0, false, false, 0, -1
			continue
		}
		tag, value, _ := strings.Cut(l, ":")
		switch tag {
		case "#EXTINF":
			d, _, _ := strings.Cut(value, ",")
			f, err := strconv.ParseFloat(strings.TrimSpace(d), 64)
			if err != nil || f < 0 || f > 3600 {
				return nil, newErr(KindBadPlaylist, "bad segment duration")
			}
			dur, haveInf = f, true
		case "#EXT-X-TARGETDURATION":
			f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || f <= 0 || f > 3600 {
				return nil, newErr(KindBadPlaylist, "bad target duration")
			}
			p.TargetDuration = f
		case "#EXT-X-MEDIA-SEQUENCE":
			if len(p.Segments) > 0 || seqSet {
				continue // only the first one counts, and only before the segments
			}
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil || n < 0 {
				return nil, newErr(KindBadPlaylist, "bad media sequence")
			}
			p.MediaSequence, seqSet = n, true
		case "#EXT-X-DISCONTINUITY-SEQUENCE":
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil || n < 0 {
				return nil, newErr(KindBadPlaylist, "bad discontinuity sequence")
			}
			p.DiscSequence = n
		case "#EXT-X-DISCONTINUITY":
			disc = true
		case "#EXT-X-ENDLIST":
			p.Ended = true
		case "#EXT-X-PLAYLIST-TYPE":
			if strings.EqualFold(strings.TrimSpace(value), "VOD") {
				p.Ended = true
			}
		case "#EXT-X-BYTERANGE":
			ls, os, hasOff := strings.Cut(strings.TrimSpace(value), "@")
			n, err := strconv.ParseInt(ls, 10, 64)
			if err != nil || n <= 0 {
				return nil, newErr(KindBadPlaylist, "bad byte range")
			}
			length, offset = n, -1
			if hasOff {
				o, err := strconv.ParseInt(os, 10, 64)
				if err != nil || o < 0 {
					return nil, newErr(KindBadPlaylist, "bad byte range")
				}
				offset = o
			}
		case "#EXT-X-MAP":
			return nil, Unsupported("segments are fragmented MP4 (EXT-X-MAP), read through FFmpeg")
		case "#EXT-X-KEY", "#EXT-X-SESSION-KEY":
			method := attrValue(value, "METHOD")
			if method != "" && !strings.EqualFold(method, "NONE") {
				return nil, Unsupported("encrypted segments (" + safeToken(method) + "), read through FFmpeg")
			}
		case "#EXT-X-PART", "#EXT-X-PART-INF", "#EXT-X-PRELOAD-HINT":
			return nil, Unsupported("low-latency HLS, read through FFmpeg")
		}
	}
	if len(p.Segments) == 0 && p.Ended {
		return nil, newErr(KindBadPlaylist, "the playlist has ended and holds no segment")
	}
	if p.TargetDuration == 0 {
		// Required by the spec but missing on some servers: take the longest segment.
		for _, s := range p.Segments {
			p.TargetDuration = max(p.TargetDuration, s.Duration)
		}
		if p.TargetDuration == 0 {
			p.TargetDuration = 6
		}
	}
	return p, nil
}

// attrValue reads one attribute of a tag's attribute list, quoted or not.
func attrValue(list, name string) string {
	for len(list) > 0 {
		var item string
		// Split on commas that are not inside quotes.
		inQ := false
		i := 0
		for ; i < len(list); i++ {
			if list[i] == '"' {
				inQ = !inQ
			} else if list[i] == ',' && !inQ {
				break
			}
		}
		item, list = list[:i], list[min(i+1, len(list)):]
		k, v, ok := strings.Cut(strings.TrimSpace(item), "=")
		if ok && strings.EqualFold(k, name) {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// safeToken keeps a short, printable form of a playlist value for messages.
func safeToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 24 {
			break
		}
		if r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
