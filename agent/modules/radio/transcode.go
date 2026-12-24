package radio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Outputs are more versions of a station, each on its own mount point: AAC at 64 kbps for phones on mobile data, Opus
// for apps, MP3 for old players, whatever the booths send. FFmpeg, run as a separate program, reads what is on the air
// and encodes it; the output is served like a station (listeners, playlists, status, burst, titles). It runs while
// the station is on the air and starts again when the booths change format.

// Output is a transcoded version of a station.
type Output struct {
	// ID is the output's mount point, unique on the server, e.g. "radio-aac64".
	ID    string `json:"id"`
	Codec string `json:"codec"` // mp3, aac or opus
	Kbps  int    `json:"kbps"`
	Mono  bool   `json:"mono,omitempty"`
	// Disabled keeps the output configured without running it.
	Disabled bool `json:"disabled,omitempty"`
	// Key makes the listeners' address of the output, like the station's.
	Key string `json:"key,omitempty"`
}

const maxOutputs = 5

// codecs are the output codecs: FFmpeg's encoder and muxer, the content type, and the bitrate range.
var codecs = map[string]struct {
	encoder, muxer, ctype string
	min, max              int
}{
	"mp3":  {"libmp3lame", "mp3", "audio/mpeg", 32, 320},
	"aac":  {"aac", "adts", "audio/aac", 24, 320},
	"opus": {"libopus", "ogg", "audio/ogg", 16, 256},
}

func outputKey(station, out string) string { return station + "/out/" + out }

// outputArgs is FFmpeg's command line: what is on the air (in format) on stdin, the output on stdout, with as little
// buffering as FFmpeg allows.
func outputArgs(in Format, o Output) []string {
	c := codecs[o.Codec]
	demux := map[Format]string{FormatMP3: "mp3", FormatAAC: "aac", FormatOgg: "ogg"}[in]
	args := []string{"-hide_banner", "-loglevel", "error", "-fflags", "+nobuffer+discardcorrupt", "-probesize", "32768",
		"-analyzeduration", "0", "-f", demux, "-i", "pipe:0", "-vn", "-map", "0:a:0", "-c:a", c.encoder,
		"-b:a", fmt.Sprintf("%dk", o.Kbps)}
	if o.Mono {
		args = append(args, "-ac", "1")
	} else {
		args = append(args, "-ac", "2")
	}
	switch o.Codec {
	case "opus":
		args = append(args, "-application", "audio", "-frame_duration", "20", "-page_duration", "20000")
	case "mp3":
		args = append(args, "-write_xing", "0", "-id3v2_version", "0")
	}
	return append(args, "-flush_packets", "1", "-f", c.muxer, "pipe:1")
}

// syncOutputsLocked starts, restarts and stops the outputs of a station to match its settings.
func (m *Module) syncOutputsLocked(s Station, parent *mount) {
	want := map[string]Output{}
	if !s.Disabled && parent != nil {
		for _, o := range s.Outputs {
			if !o.Disabled {
				want[o.ID] = o
			}
		}
	}
	prefix := s.ID + "/out/"
	for k, l := range m.links {
		id, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		if o, keep := want[id]; keep && l.conf == outputConf(o) {
			continue
		}
		l.cancel()
		<-l.done // runners never take m.mu
		delete(m.links, k)
		if mt := m.mounts[id]; mt != nil {
			mt.close()
			delete(m.mounts, id)
		}
		delete(m.outputs, id)
	}
	for id, o := range want {
		key := outputKey(s.ID, id)
		if _, ok := m.links[key]; ok {
			continue
		}
		mt := newMount(id, m.log)
		mt.setDefaultTitle(holdTitle(s))
		m.mounts[id], m.outputs[id] = mt, s.ID
		ctx, cancel := context.WithCancel(m.ctx)
		l := &link{cancel: cancel, done: make(chan struct{}), conf: outputConf(o)}
		m.links[key] = l
		st, o := s, o
		go func() {
			defer close(l.done)
			m.retry(ctx, l, func(ctx context.Context, l *link) { m.transcode(ctx, l, st, o, parent, mt) })
		}()
	}
}

func outputConf(o Output) string { return fmt.Sprintf("%s/%d/%v", o.Codec, o.Kbps, o.Mono) }

// errFormatChanged ends a run when the booths change format: FFmpeg's demuxer cannot follow.
var errFormatChanged = errors.New("the booths changed format")

// transcode runs FFmpeg for one output while the station is on the air.
func (m *Module) transcode(ctx context.Context, l *link, st Station, o Output, parent, mt *mount) {
	key := outputKey(st.ID, o.ID)
	for !parent.onAir() || !readable(parent) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	_, _, in := parent.formatNow()
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(rctx, m.ffmpeg, outputArgs(in, o)...)
	stdin, err1 := cmd.StdinPipe()
	stdout, err2 := cmd.StdoutPipe()
	tail := &tailWriter{max: 2048}
	cmd.Stderr = tail
	if err := errors.Join(err1, err2); err != nil {
		m.linkDown(l, "output", key, err)
		return
	}
	if err := cmd.Start(); err != nil {
		m.linkDown(l, "output", key, fmt.Errorf("FFmpeg: %w", err))
		return
	}
	l.up()
	m.log.Info("output started", "link", key, "from", in, "codec", o.Codec, "kbps", o.Kbps)

	var feedErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // what is on the air into FFmpeg
		defer wg.Done()
		defer stdin.Close()
		defer cancel()
		feedErr = m.feedTranscoder(rctx, parent, mt, in, stdin)
	}()
	out := Station{ID: o.ID, Name: st.Name}
	buf := make([]byte, readSize)
	m.feedFrom(out, Input{ID: "ffmpeg", Name: "FFmpeg"}, mt, "", "FFmpeg", codecs[o.Codec].ctype, nil, cancel,
		func() ([]byte, error) {
			n, err := stdout.Read(buf)
			l.bytes.Add(uint64(n))
			return buf[:n], err
		})
	cancel()
	wg.Wait()
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return
	}
	switch {
	case errors.Is(feedErr, errFormatChanged), errors.Is(feedErr, errOffAir):
		m.log.Info("output stopped", "link", key, "why", feedErr)
		l.down(feedErr)
	default:
		err := werr
		if t := strings.TrimSpace(tail.String()); t != "" {
			err = fmt.Errorf("FFmpeg: %s", lastLine(t))
		} else if err == nil {
			err = errors.New("FFmpeg stopped")
		}
		m.linkDown(l, "output", key, err)
	}
}

var errOffAir = errors.New("the station is off the air")

// readable says whether FFmpeg can read what is on the air.
func readable(mt *mount) bool {
	_, _, f := mt.formatNow()
	return f == FormatMP3 || f == FormatAAC || f == FormatOgg
}

// feedTranscoder copies what is on the air into FFmpeg, and the titles to the output, until the station goes off the
// air or changes format.
func (m *Module) feedTranscoder(ctx context.Context, parent, out *mount, format Format, w io.Writer) error {
	lst := &listener{done: make(chan struct{})}
	parent.attach(lst)
	buf := make([]byte, readSize)
	sentVer, offSince := ^uint64(0), time.Time{}
	for {
		n, rs := parent.read(lst, buf)
		if rs.closed || ctx.Err() != nil {
			return ctx.Err()
		}
		if rs.titleVer != sentVer {
			sentVer = rs.titleVer
			out.setDefaultTitle(rs.title)
		}
		if _, _, f := parent.formatNow(); f != format && f != FormatUnknown {
			return errFormatChanged
		}
		if n == 0 {
			if !rs.onAir {
				if offSince.IsZero() {
					offSince = time.Now()
				} else if time.Since(offSince) > offAirGrace {
					return errOffAir
				}
			} else {
				offSince = time.Time{}
			}
			select {
			case <-rs.wake:
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		if _, err := w.Write(buf[:n]); err != nil {
			return err
		}
	}
}

// tailWriter keeps the end of what is written to it (FFmpeg's complaints).
type tailWriter struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := bytes.LastIndexByte([]byte(s), '\n'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

// cleanOutputsLocked checks a station's outputs: their mount points are unique on the server.
func (m *Module) cleanOutputsLocked(s *Station) error {
	if len(s.Outputs) > maxOutputs {
		return fmt.Errorf("%w: a station has up to %d outputs", ErrInvalid, maxOutputs)
	}
	taken := map[string]bool{}
	for _, o := range m.st.Stations {
		if o.ID == s.ID {
			continue
		}
		taken[strings.ToLower(o.ID)] = true
		for _, out := range o.Outputs {
			taken[strings.ToLower(out.ID)] = true
		}
	}
	if taken[strings.ToLower(s.ID)] {
		return fmt.Errorf("%w: that mount point is already in use", ErrInvalid)
	}
	taken[strings.ToLower(s.ID)] = true
	for i := range s.Outputs {
		o := &s.Outputs[i]
		o.ID, o.Codec = strings.TrimSpace(o.ID), strings.ToLower(strings.TrimSpace(o.Codec))
		c, ok := codecs[o.Codec]
		if !ok {
			return fmt.Errorf("%w: an output is mp3, aac or opus", ErrInvalid)
		}
		if o.Kbps == 0 {
			o.Kbps = 64
		}
		if o.Kbps < c.min || o.Kbps > c.max {
			return fmt.Errorf("%w: %s goes from %d to %d kbps", ErrInvalid, o.Codec, c.min, c.max)
		}
		if o.ID == "" {
			o.ID = fmt.Sprintf("%s-%s%d", s.ID, o.Codec, o.Kbps)
		}
		low := strings.ToLower(o.ID)
		if !mountRe.MatchString(o.ID) || reserved[low] || strings.HasSuffix(low, ".m3u") || strings.HasSuffix(low, ".pls") || strings.HasSuffix(low, ".m3u8") {
			return fmt.Errorf("%w: an output's mount point is letters, digits, '.', '_' or '-' (up to 64)", ErrInvalid)
		}
		if taken[low] {
			return fmt.Errorf("%w: the mount point %s is already in use", ErrInvalid, o.ID)
		}
		taken[low] = true
	}
	return nil
}
