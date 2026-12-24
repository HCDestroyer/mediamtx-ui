package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
	"sync"

	"nodo/radioenc/capture"
)

// encoderArgs are FFmpeg's arguments to turn the booth's PCM (stdin) into an output's stream (stdout), with no
// buffering on either side: what comes in goes out at the next frame.
func encoderArgs(in capture.Format, o Output, muxer string) []string {
	c := codecs[o.Codec]
	rate := "48000"
	if o.Codec == "aac" && o.Kbps < 64 {
		rate = "44100" // the native AAC encoder sounds better at 44.1 kHz with few bits
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "f32le", "-ar", fmt.Sprint(in.Rate), "-ac", fmt.Sprint(in.Channels), "-i", "pipe:0",
		"-c:a", c.encoder, "-b:a", fmt.Sprintf("%dk", o.Kbps), "-ar", rate}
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
	if muxer == "mpegts" {
		args = append(args, "-mpegts_flags", "+resend_headers", "-muxdelay", "0", "-muxpreload", "0")
	}
	return append(args, "-flush_packets", "1", "-f", muxer, "pipe:1")
}

// encoder is a running FFmpeg for one output.
type encoder struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.ReadCloser
	stderr *tail
	pcm    chan []float32
	wg     sync.WaitGroup
	drops  int
}

func startEncoder(ctx context.Context, ffmpeg string, args []string) (*encoder, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	hideWindow(cmd)
	e := &encoder{cmd: cmd, stderr: &tail{}, pcm: make(chan []float32, 50)}
	cmd.Stderr = e.stderr
	var err error
	if e.in, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if e.out, err = cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("FFmpeg did not start: %w", err)
	}
	e.wg.Add(1)
	go e.feed()
	return e, nil
}

// feed writes the PCM handed to the encoder into FFmpeg's stdin.
func (e *encoder) feed() {
	defer e.wg.Done()
	defer e.in.Close()
	var raw []byte
	for b := range e.pcm {
		raw = f32le(raw[:0], b)
		if _, err := e.in.Write(raw); err != nil {
			for range e.pcm {
			}
			return
		}
	}
}

// give hands a block of PCM to the encoder; an encoder that cannot keep up loses blocks rather than hold back
// the others.
func (e *encoder) give(b []float32) {
	select {
	case e.pcm <- b:
	default:
		e.drops++
	}
}

// stop ends FFmpeg and says what it last complained about.
func (e *encoder) stop() string {
	if e.cmd.Process != nil { // first: nobody reads what it writes any more, so it may be stuck with feed behind it
		_ = e.cmd.Process.Kill()
	}
	close(e.pcm)
	e.wg.Wait()
	_ = e.cmd.Wait()
	return e.stderr.last()
}

func f32le(dst []byte, s []float32) []byte {
	for _, v := range s {
		u := math.Float32bits(v)
		dst = append(dst, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	}
	return dst
}

// tail keeps the end of what a process writes on stderr.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(bytes.ToValidUTF8(t.buf, nil))), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
