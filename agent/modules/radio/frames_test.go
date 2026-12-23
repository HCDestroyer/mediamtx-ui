package radio

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// mp3Frame is an MPEG-1 layer III frame, 128 kbps, 44.1 kHz (417 bytes, 26.12 ms) filled with fill.
func mp3Frame(fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, 417)
	copy(b, []byte{0xff, 0xfb, 0x90, 0x00})
	return b
}

func mp3Frames(fill byte, n int) []byte {
	var out []byte
	for range n {
		out = append(out, mp3Frame(fill)...)
	}
	return out
}

// adtsFrame is an AAC-LC ADTS frame, 44.1 kHz stereo, of size bytes.
func adtsFrame(size int, fill byte) []byte {
	b := bytes.Repeat([]byte{fill}, size)
	b[0], b[1], b[2] = 0xff, 0xf1, 0x50
	b[3] = 2<<6 | byte(size>>11)&3
	b[4] = byte(size >> 3)
	b[5] = byte(size&7)<<5 | 0x1f
	b[6] = 0xfc
	return b
}

// oggPage builds an Ogg page (the CRC is not checked by the framer).
func oggPage(typ byte, granule int64, body []byte) []byte {
	var segs []byte
	n := len(body)
	for n >= 255 {
		segs = append(segs, 255)
		n -= 255
	}
	segs = append(segs, byte(n))
	h := make([]byte, 27)
	copy(h, "OggS")
	h[5] = typ
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], 1234)
	h[26] = byte(len(segs))
	return append(append(h, segs...), body...)
}

// opusStream is an Ogg Opus stream: OpusHead, OpusTags and n audio pages of 20 ms filled with fill.
func opusHeaders() []byte {
	head := append([]byte("OpusHead"), 1, 2, 0x38, 0x01, 0x80, 0xbb, 0, 0, 0, 0, 0)
	return append(oggPage(0x02, 0, head), oggPage(0, 0, append([]byte("OpusTags"), make([]byte, 8)...))...)
}

func opusAudio(from, n int, fill byte) []byte {
	var out []byte
	for i := range n {
		out = append(out, oggPage(0, int64(960*(from+i+1)), bytes.Repeat([]byte{fill}, 60))...)
	}
	return out
}

func collect(t *testing.T, contentType string, data []byte, step int) (*framer, []frame) {
	t.Helper()
	f := newFramer(contentType)
	var out []frame
	for len(data) > 0 {
		k := min(step, len(data))
		f.push(data[:k], func(fr frame) {
			c := fr
			c.data = append([]byte(nil), fr.data...)
			out = append(out, c)
		})
		data = data[k:]
	}
	return f, out
}

func TestFramerMP3(t *testing.T) {
	id3 := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x0a"), make([]byte, 10)...)
	data := append(append(id3, mp3Frames(1, 3)...), 0x00, 0x12) // garbage between frames
	data = append(data, mp3Frames(2, 5)...)
	for _, step := range []int{1, 7, 100, 1 << 20} {
		f, frames := collect(t, "audio/mpeg", data, step)
		if f.format != FormatMP3 {
			t.Fatalf("step %d: format %q", step, f.format)
		}
		// The last frame stays pending until the next header proves where it ends... no: a whole frame is emitted.
		if len(frames) != 8 {
			t.Fatalf("step %d: %d frames, want 8", step, len(frames))
		}
		for _, fr := range frames {
			if len(fr.data) != 417 || !fr.sync || fr.kbps != 128 || fr.rate != 44100 {
				t.Fatalf("step %d: frame %+v", step, fr)
			}
			if fr.dur < 26*time.Millisecond || fr.dur > 27*time.Millisecond {
				t.Fatalf("duration %v", fr.dur)
			}
		}
	}
}

func TestFramerAAC(t *testing.T) {
	var data []byte
	for i := range 10 {
		data = append(data, adtsFrame(200+i, 3)...)
	}
	f, frames := collect(t, "audio/aacp", data, 33)
	if f.format != FormatAAC || len(frames) != 10 {
		t.Fatalf("format %q, %d frames", f.format, len(frames))
	}
	if d := frames[0].dur; d < 23*time.Millisecond || d > 24*time.Millisecond {
		t.Fatalf("duration %v", d)
	}
	if frames[0].rate != 44100 {
		t.Fatalf("rate %d", frames[0].rate)
	}
}

func TestFramerOgg(t *testing.T) {
	data := append(opusHeaders(), opusAudio(0, 5, 9)...)
	f, frames := collect(t, "application/ogg", data, 50)
	if f.format != FormatOgg || len(frames) != 7 {
		t.Fatalf("format %q, %d frames", f.format, len(frames))
	}
	if !frames[0].header || !frames[0].bos || !frames[1].header || frames[1].bos || frames[2].header {
		t.Fatalf("headers: %+v %+v %+v", frames[0].header, frames[1].header, frames[2].header)
	}
	if frames[3].dur != 20*time.Millisecond || frames[3].rate != 48000 {
		t.Fatalf("audio page: dur %v rate %d", frames[3].dur, frames[3].rate)
	}
}

func TestFramerRaw(t *testing.T) {
	data := bytes.Repeat([]byte{0x11, 0x22, 0x33}, 20000)
	f, frames := collect(t, "audio/flac", data, 1000)
	if f.format != FormatRaw || len(frames) == 0 {
		t.Fatalf("format %q, %d frames", f.format, len(frames))
	}
	if got := FormatRaw.ContentType("audio/flac"); got != "audio/flac" {
		t.Fatalf("content type %q", got)
	}
}

func TestParseTrack(t *testing.T) {
	if _, err := parseTrack(mp3Frames(1, 10)); err == nil {
		t.Fatal("a quarter second is too short")
	}
	tr, err := parseTrack(mp3Frames(1, 80))
	if err != nil || tr.b.format != FormatMP3 || tr.total < 2*time.Second {
		t.Fatalf("track %v %v", tr, err)
	}
	if _, err := parseTrack(bytes.Repeat([]byte("not audio"), 10000)); err == nil {
		t.Fatal("raw bytes are not a waiting audio")
	}
}

func TestMetaBlock(t *testing.T) {
	b := metaBlock("Artist - Song")
	if int(b[0])*16+1 != len(b) || !bytes.HasPrefix(b[1:], []byte("StreamTitle='Artist - Song';")) {
		t.Fatalf("block %q", b)
	}
	if long := metaBlock(string(bytes.Repeat([]byte("x"), 5000))); len(long) > 1+255*16 {
		t.Fatalf("block of %d bytes", len(long))
	}
}

func TestToUTF8(t *testing.T) {
	if got := toUTF8("Canci\xf3n", ""); got != "Canción" {
		t.Fatalf("latin1: %q", got)
	}
	if got := toUTF8("Canción", "UTF-8"); got != "Canción" {
		t.Fatalf("utf8: %q", got)
	}
}
