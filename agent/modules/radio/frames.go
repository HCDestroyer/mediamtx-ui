package radio

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"
)

// Format is what a source sends, found from its frames (the Content-Type is only a hint).
type Format string

const (
	FormatUnknown Format = ""
	FormatMP3     Format = "mp3" // MPEG-1/2/2.5 audio, layer III (layer II is reported as mp3 too)
	FormatAAC     Format = "aac" // AAC in ADTS
	FormatOgg     Format = "ogg" // Ogg pages: Opus, Vorbis or FLAC
	FormatRaw     Format = "raw" // not recognised: passed through in chunks
)

// ContentType is the MIME type listeners get for f; hint is the source's own when f is raw.
func (f Format) ContentType(hint string) string {
	switch f {
	case FormatMP3:
		return "audio/mpeg"
	case FormatAAC:
		return "audio/aac"
	case FormatOgg:
		if strings.HasPrefix(hint, "audio/") || strings.HasPrefix(hint, "application/ogg") {
			return hint
		}
		return "audio/ogg"
	}
	if hint != "" {
		return hint
	}
	return "application/octet-stream"
}

// frame is a piece of the stream that a listener can start at when sync is true. data is only valid during the
// callback that receives it.
type frame struct {
	data []byte
	dur  time.Duration // play time; 0 when unknown
	sync bool          // a listener may start here
	// header marks Ogg header pages (OpusHead, OpusTags, Vorbis headers): a new listener needs them first. bos
	// starts a new set (a new logical stream).
	header, bos bool
	rate        int // sample rate, when known
	kbps        int // nominal bitrate of an MPEG frame, when known
}

const (
	framerMax    = 64 << 10 // bytes held while looking for sync before giving up and passing them on
	detectBudget = 32 << 10 // bytes looked at before deciding the stream is raw
	rawChunk     = 4 << 10
)

// framer cuts a byte stream into frames. It is not safe for concurrent use.
type framer struct {
	hint   string // Content-Type of the source
	format Format
	buf    []byte

	// Ogg state.
	inHeaders bool
	rate      int    // samples per second of the Ogg stream (Opus 48000, Vorbis from its header)
	codec     string // "opus", "vorbis", "flac"
	granule   int64
}

func newFramer(contentType string) *framer {
	return &framer{hint: strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))}
}

// push adds bytes and calls emit for every complete frame.
func (f *framer) push(p []byte, emit func(frame)) {
	f.buf = append(f.buf, p...)
	for {
		n := f.next(emit)
		if n == 0 {
			break
		}
		f.buf = f.buf[n:]
	}
	// Keep the leftover at the front so the buffer does not grow without bound.
	if cap(f.buf) > 4*framerMax && len(f.buf) < framerMax {
		f.buf = append(make([]byte, 0, 2*framerMax), f.buf...)
	}
}

// next consumes one unit from the front of buf (a frame, a skipped tag or garbage) and returns its size; 0 means
// more bytes are needed.
func (f *framer) next(emit func(frame)) int {
	b := f.buf
	if len(b) == 0 {
		return 0
	}
	if f.format == FormatUnknown {
		if n := id3Size(b); n > 0 { // a tag before the first frame: skip it
			if len(b) >= n {
				return n
			}
			if n > framerMax {
				return len(b)
			}
			return 0
		}
		if !f.detect() {
			return 0
		}
	}
	switch f.format {
	case FormatRaw:
		if len(b) < rawChunk {
			return 0
		}
		emit(frame{data: b[:rawChunk], sync: true})
		return rawChunk
	case FormatOgg:
		return f.nextOgg(emit)
	default:
		return f.nextMPEG(emit)
	}
}

// detect decides the format from the first bytes. It returns false while it needs more.
func (f *framer) detect() bool {
	b := f.buf
	if i := bytes.Index(b, []byte("OggS")); i >= 0 && i < 4096 {
		f.format = FormatOgg
		return true
	}
	for i := 0; i+8 < len(b); i++ {
		if h, ok := parseMPEG(b[i:]); ok && i+h.size+4 <= len(b) {
			if h2, ok2 := parseMPEG(b[i+h.size:]); ok2 && h2.aac == h.aac {
				if h.aac {
					f.format = FormatAAC
				} else {
					f.format = FormatMP3
				}
				return true
			}
		}
	}
	if len(b) >= detectBudget {
		f.format = FormatRaw
		return true
	}
	return false
}

// id3Size is the size of an ID3v2 tag at the start of b, 0 when there is none (or b is too short to tell).
func id3Size(b []byte) int {
	if len(b) < 10 || string(b[:3]) != "ID3" {
		return 0
	}
	n := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
	if b[5]&0x10 != 0 {
		n += 10 // footer
	}
	return 10 + n
}

func (f *framer) nextMPEG(emit func(frame)) int {
	b := f.buf
	if n := id3Size(b); n > 0 {
		if len(b) < n {
			if n > framerMax {
				return len(b) // a huge tag: drop what we have, the rest is dropped as garbage
			}
			return 0
		}
		return n
	}
	h, ok := parseMPEG(b)
	if !ok {
		if len(b) < 8 {
			return 0
		}
		// Lost sync: skip to the next byte that could start a frame.
		if i := bytes.IndexByte(b[1:], 0xff); i >= 0 {
			return i + 1
		}
		return len(b)
	}
	if len(b) < h.size {
		return 0
	}
	emit(frame{data: b[:h.size], dur: h.dur, sync: true, rate: h.rate, kbps: h.kbps})
	return h.size
}

// mpegHeader is a parsed MPEG audio or ADTS frame header.
type mpegHeader struct {
	aac  bool
	size int
	dur  time.Duration
	rate int
	kbps int
}

var (
	mpegRates = [3][3]int{{44100, 48000, 32000}, {22050, 24000, 16000}, {11025, 12000, 8000}}
	// kbps by [mpeg1?0:1][layer 1..3][index]
	mpegKbps = [2][3][15]int{
		{
			{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
			{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
			{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
		},
		{
			{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
			{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
			{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
		},
	}
	adtsRates = [13]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
)

// parseMPEG reads an MPEG audio or an ADTS header at the start of b.
func parseMPEG(b []byte) (mpegHeader, bool) {
	if len(b) < 7 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return mpegHeader{}, false
	}
	layer := (b[1] >> 1) & 3
	if layer == 0 { // ADTS
		if b[1]&0xf0 != 0xf0 {
			return mpegHeader{}, false
		}
		sfi := (b[2] >> 2) & 0x0f
		if int(sfi) >= len(adtsRates) {
			return mpegHeader{}, false
		}
		size := int(b[3]&0x03)<<11 | int(b[4])<<3 | int(b[5])>>5
		hdr := 7
		if b[1]&1 == 0 {
			hdr = 9
		}
		if size <= hdr {
			return mpegHeader{}, false
		}
		rate := adtsRates[sfi]
		samples := 1024 * (int(b[6]&3) + 1)
		return mpegHeader{aac: true, size: size, rate: rate, dur: time.Duration(samples) * time.Second / time.Duration(rate),
			kbps: size * 8 * rate / samples / 1000}, true
	}
	ver := (b[1] >> 3) & 3 // 0: 2.5, 2: 2, 3: 1
	if ver == 1 {
		return mpegHeader{}, false
	}
	bi := b[2] >> 4
	si := (b[2] >> 2) & 3
	if bi == 0 || bi == 15 || si == 3 {
		return mpegHeader{}, false
	}
	pad := int(b[2]>>1) & 1
	vi := 2 // MPEG 2.5
	switch ver {
	case 3:
		vi = 0
	case 2:
		vi = 1
	}
	rate := mpegRates[vi][si]
	l := 4 - int(layer) // 1..3
	t := 0
	if ver != 3 {
		t = 1
	}
	kbps := mpegKbps[t][l-1][bi]
	var size, samples int
	switch {
	case l == 1:
		size, samples = (12*kbps*1000/rate+pad)*4, 384
	case l == 3 && ver != 3:
		size, samples = 72*kbps*1000/rate+pad, 576
	default:
		size, samples = 144*kbps*1000/rate+pad, 1152
	}
	if size < 8 {
		return mpegHeader{}, false
	}
	return mpegHeader{size: size, rate: rate, kbps: kbps, dur: time.Duration(samples) * time.Second / time.Duration(rate)}, true
}

func (f *framer) nextOgg(emit func(frame)) int {
	b := f.buf
	if len(b) < 27 {
		return 0
	}
	if string(b[:4]) != "OggS" || b[4] != 0 {
		if i := bytes.Index(b[1:], []byte("OggS")); i >= 0 {
			return i + 1
		}
		if len(b) > 3 {
			return len(b) - 3
		}
		return 0
	}
	nseg := int(b[26])
	if len(b) < 27+nseg {
		return 0
	}
	size := 27 + nseg
	for _, s := range b[27 : 27+nseg] {
		size += int(s)
	}
	if len(b) < size {
		return 0
	}
	page := b[:size]
	typ := b[5]
	granule := int64(binary.LittleEndian.Uint64(b[6:14]))
	body := page[27+nseg:]
	fr := frame{data: page, sync: typ&0x01 == 0}
	if typ&0x02 != 0 { // beginning of a logical stream: its headers follow
		f.inHeaders, f.granule = true, 0
		fr.bos = true
		switch {
		case bytes.HasPrefix(body, []byte("OpusHead")):
			f.codec, f.rate = "opus", 48000
		case len(body) >= 16 && bytes.HasPrefix(body, []byte("\x01vorbis")):
			f.codec, f.rate = "vorbis", int(binary.LittleEndian.Uint32(body[12:16]))
		case bytes.HasPrefix(body, []byte("\x7fFLAC")) && len(body) >= 30:
			// STREAMINFO starts at 13+4; the sample rate is its first 20 bits after 10 bytes.
			si := body[17:]
			f.codec, f.rate = "flac", int(si[10])<<12|int(si[11])<<4|int(si[12])>>4
		default:
			f.codec, f.rate = "", 0
		}
	}
	if f.inHeaders && (granule == 0 || fr.bos) {
		fr.header = true
	} else {
		f.inHeaders = false
		if granule > 0 && f.rate > 0 {
			if f.granule > 0 && granule > f.granule {
				fr.dur = time.Duration(granule-f.granule) * time.Second / time.Duration(f.rate)
			}
			f.granule = granule
		}
	}
	fr.rate = f.rate
	emit(fr)
	return size
}
