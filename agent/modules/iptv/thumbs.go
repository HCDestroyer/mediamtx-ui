package iptv

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"nodo/agent/internal/ts"
)

// Photos of what the kids channels are showing, for the tiles of kids mode: a child picks by the picture, not by
// the name.
//
// Nodo cuts them with its own transport stream code, without decoding any video: from a few seconds of the channel
// it keeps the PAT, the PMT and the first whole keyframe of the video (a sequence header or an IDR picture), a small
// MPEG-TS clip of one picture. The Android app decodes that clip itself, with the device's own decoder. FFmpeg is only
// the fallback for the screens that cannot decode a lone picture (the web TV of LG and Samsung sets): when the host
// has it, the same clip becomes a JPEG too. Without FFmpeg those screens show the channel's logo and what is on.
//
// A clip per kids channel is cut every thumbEvery, one channel at a time, and only while some TV in kids mode was
// seen lately: nothing runs on a node nobody uses it on.

const (
	thumbEvery   = 90 * time.Second
	thumbTimeout = 12 * time.Second
	thumbMaxClip = 2 << 20 // a keyframe larger than this is not a picture worth sending
	thumbWidth   = 480
	thumbUser    = "nodo:fotos" // how the cut shows among the viewers
	thumbsDir    = "thumbs"
)

// thumbs keeps which photos exist.
type thumbs struct {
	mu     sync.Mutex
	frames map[string]bool // service id -> a keyframe clip exists
	jpegs  map[string]bool // service id -> a JPEG exists
}

func (m *Module) thumbPath(serviceID, ext string) string {
	return filepath.Join(m.dir, thumbsDir, serviceID+ext)
}

// thumbOf reports the photos of a channel: its keyframe clip and its JPEG.
func (m *Module) thumbOf(serviceID string) (frame, jpeg bool) {
	m.thumbs.mu.Lock()
	defer m.thumbs.mu.Unlock()
	return m.thumbs.frames[serviceID], m.thumbs.jpegs[serviceID]
}

// kidsChannels lists the service ids of the channels in the categories marked for kids.
func (m *Module) kidsChannels() []string {
	cats, err := m.store.Categories()
	if err != nil {
		return nil
	}
	kids := map[int64]bool{}
	for _, c := range cats {
		if c.Kids {
			kids[c.ID] = true
		}
	}
	if len(kids) == 0 || m.streams == nil {
		return nil
	}
	var ids []string
	for _, ch := range m.streams.Channels() {
		ids = append(ids, ch.ID)
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		return nil
	}
	var out []string
	for _, id := range ids {
		if kids[metas[id].CategoryID] {
			out = append(out, id)
		}
	}
	return out
}

// runThumbs cuts the photos until ctx ends.
func (m *Module) runThumbs(ctx context.Context) {
	_ = os.MkdirAll(filepath.Join(m.dir, thumbsDir), 0o750)
	ffmpeg := ""
	if m.ffmpeg != "" {
		if p, err := exec.LookPath(m.ffmpeg); err == nil {
			ffmpeg = p
		}
	}
	t := time.NewTicker(thumbEvery)
	defer t.Stop()
	for {
		if n, err := m.store.KidsDevicesSeen(time.Now().Add(-10 * time.Minute)); err == nil && n > 0 {
			for _, id := range m.kidsChannels() {
				if ctx.Err() != nil {
					return
				}
				if err := m.takeThumb(ctx, id, ffmpeg); err != nil {
					m.log.Debug("photo of a kids channel", "service", id, "err", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// takeThumb cuts the channel's keyframe clip and, with FFmpeg, its JPEG.
func (m *Module) takeThumb(ctx context.Context, serviceID, ffmpeg string) error {
	ctx, cancel := context.WithTimeout(ctx, thumbTimeout)
	defer cancel()
	cut := &frameCutter{an: ts.NewAnalyzer(0)}
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:0"
	m.streams.ServeTS(&cutWriter{c: cut, h: http.Header{}, cancel: cancel}, r, serviceID, thumbUser)
	clip := cut.Clip()
	if clip == nil {
		return errors.New("no whole keyframe in time")
	}
	if err := writeAtomic(m.thumbPath(serviceID, ".ts"), clip); err != nil {
		return err
	}
	jpeg := false
	if ffmpeg != "" {
		jctx, jcancel := context.WithTimeout(context.Background(), thumbTimeout)
		defer jcancel()
		tmp := m.thumbPath(serviceID, ".tmp.jpg")
		cmd := exec.CommandContext(jctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "mpegts", "-i", "pipe:0",
			"-frames:v", "1", "-vf", "scale="+strconv.Itoa(thumbWidth)+":-2", "-q:v", "6", "-y", tmp)
		cmd.Stdin = bytes.NewReader(clip)
		if err := cmd.Run(); err == nil {
			jpeg = os.Rename(tmp, m.thumbPath(serviceID, ".jpg")) == nil
		} else {
			_ = os.Remove(tmp)
		}
	}
	m.thumbs.mu.Lock()
	if m.thumbs.frames == nil {
		m.thumbs.frames, m.thumbs.jpegs = map[string]bool{}, map[string]bool{}
	}
	m.thumbs.frames[serviceID] = true
	if jpeg {
		m.thumbs.jpegs[serviceID] = true
	}
	m.thumbs.mu.Unlock()
	return nil
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// frameCutter reads a transport stream and keeps the PAT, the PMT and the packets of the video's first whole
// keyframe: from the PES that starts with it to the next PES of the video.
type frameCutter struct {
	an       *ts.Analyzer
	carry    []byte
	pat, pmt []byte
	vpid     uint16
	vtype    byte
	clip     []byte
	started  bool
	done     bool
}

var errCutDone = errors.New("keyframe cut")

// Write takes stream bytes in any chunking; it fails with errCutDone once the keyframe is whole.
func (c *frameCutter) Write(b []byte) (int, error) {
	if c.done {
		return 0, errCutDone
	}
	n := len(b)
	c.carry = append(c.carry, b...)
	for len(c.carry) >= ts.PacketSize {
		if c.carry[0] != 0x47 { // lost the packet boundary: look for the next sync byte
			i := bytes.IndexByte(c.carry[1:], 0x47)
			if i < 0 {
				c.carry = c.carry[:0]
				break
			}
			c.carry = c.carry[i+1:]
			continue
		}
		c.packet(c.carry[:ts.PacketSize])
		c.carry = c.carry[ts.PacketSize:]
		if c.done {
			return n, errCutDone
		}
	}
	return n, nil
}

func (c *frameCutter) packet(p []byte) {
	c.an.Feed(p)
	pid := ts.PID(p)
	prog := c.an.Current()
	switch {
	case pid == ts.PIDPAT && ts.PUSI(p):
		c.pat = append(c.pat[:0], p...)
	case prog != nil && pid == prog.PMTPID && ts.PUSI(p):
		c.pmt = append(c.pmt[:0], p...)
	}
	if prog != nil && c.vpid == 0 {
		for _, s := range prog.Streams {
			if s.Kind == ts.KindVideo && (s.Type == 0x01 || s.Type == 0x02 || s.Type == 0x1B || s.Type == 0x24) {
				c.vpid, c.vtype = s.PID, s.Type
				break
			}
		}
	}
	if c.vpid == 0 || pid != c.vpid {
		return
	}
	if !c.started {
		if c.pat != nil && c.pmt != nil && ts.StartsKeyframe(p, c.vtype) {
			c.started = true
			c.clip = append(append(append(c.clip[:0], c.pat...), c.pmt...), p...)
		}
		return
	}
	if ts.PUSI(p) { // the next picture begins: the keyframe is whole
		c.done = true
		return
	}
	c.clip = append(c.clip, p...)
	if len(c.clip) > thumbMaxClip {
		c.started, c.clip = false, nil
	}
}

// Clip is the keyframe clip, or nil when no whole keyframe went by.
func (c *frameCutter) Clip() []byte {
	if !c.done {
		return nil
	}
	return c.clip
}

// cutWriter is the response the cut gets: the stream goes into the cutter, and the stream ends once it is done.
type cutWriter struct {
	c      *frameCutter
	h      http.Header
	cancel context.CancelFunc
}

func (w *cutWriter) Header() http.Header { return w.h }
func (w *cutWriter) WriteHeader(int)     {}
func (w *cutWriter) Flush()              {}
func (w *cutWriter) Write(b []byte) (int, error) {
	n, err := w.c.Write(b)
	if err != nil {
		w.cancel() // ends ServeTS, which waits on the request's context too
	}
	return n, err
}

// deviceThumb serves the photo of a kids channel: GET /nodo/v1/foto/{token}/{id}.ts (the keyframe clip, for apps
// that decode it) or {id}.jpg (when the host has FFmpeg), the token being the stream ticket of the lineup's URLs.
func (m *Module) deviceThumb(w http.ResponseWriter, r *http.Request) {
	sub, _, ok := m.deviceSubscriber(w, r)
	if !ok {
		return
	}
	file := r.PathValue("file")
	ext := filepath.Ext(file)
	if ext != ".ts" && ext != ".jpg" {
		http.NotFound(w, r)
		return
	}
	serviceID, ok, allowed := m.watchable(sub, file[:len(file)-len(ext)])
	if !allowed || !ok {
		http.NotFound(w, r)
		return
	}
	frame, jpeg := m.thumbOf(serviceID)
	if (ext == ".ts" && !frame) || (ext == ".jpg" && !jpeg) {
		http.NotFound(w, r)
		return
	}
	if ext == ".ts" {
		w.Header().Set("Content-Type", "video/mp2t")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	http.ServeFile(w, r, m.thumbPath(serviceID, ext))
}
