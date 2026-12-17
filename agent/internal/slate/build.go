package slate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// encoderVersion goes into the cache key: raise it when the encoding changes, so old clips are not reused.
const encoderVersion = 3 // 3: the title and the text are drawn over an uploaded picture

const (
	videoSize     = "1280x720"
	buildTimeout  = 90 * time.Second
	detectTimeout = 10 * time.Second
	// minClip is the smallest output taken as a real clip.
	minClip = 188 * 50
)

type capabilities struct {
	err   error
	video string // "libx264"
	audio string // "mp2" or "aac"
	// initialDiscontinuity is true when the MPEG-TS muxer can mark the first packet of every PID as a
	// discontinuity, so a decoder follows each stream's jump where the loop restarts.
	initialDiscontinuity bool
}

// detect asks FFmpeg once what it can encode. Old builds (3.4 on Ubuntu 18.04) have libx264 and mp2. The card itself
// is drawn by the agent (render.go), so no FFmpeg filter or font is needed.
func (s *Store) detect() capabilities {
	s.capOnce.Do(func() {
		c := capabilities{}
		ctx, cancel := context.WithTimeout(context.Background(), detectTimeout)
		defer cancel()
		enc, err := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-encoders").Output()
		if err != nil {
			c.err = fmt.Errorf("FFmpeg is not available (%s): the waiting screen needs it", s.ffmpeg)
			s.caps = c
			return
		}
		has := func(out []byte, name string) bool {
			for _, l := range strings.Split(string(out), "\n") {
				f := strings.Fields(l)
				if len(f) >= 2 && f[1] == name {
					return true
				}
			}
			return false
		}
		switch {
		case has(enc, "libx264"):
			c.video = "libx264"
		default:
			c.err = errors.New("this FFmpeg has no libx264 encoder: the waiting screen cannot be built")
			s.caps = c
			return
		}
		switch {
		case has(enc, "mp2"):
			c.audio = "mp2"
		case has(enc, "aac"):
			c.audio = "aac"
		default:
			c.err = errors.New("this FFmpeg has neither the mp2 nor the aac encoder: the waiting screen cannot be built")
			s.caps = c
			return
		}
		if mux, err := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-h", "muxer=mpegts").Output(); err == nil {
			c.initialDiscontinuity = strings.Contains(string(mux), "initial_discontinuity")
		}
		s.caps = c
	})
	return s.caps
}

// Available says whether clips can be built here, and why not.
func (s *Store) Available() error { return s.detect().err }

// Result is a clip ready to play.
type Result struct {
	Path string
	// Note explains a degraded result (no text drawn, picture missing); empty when it is exactly what was asked for.
	Note string
}

type job struct {
	done chan struct{}
	res  Result
	err  error
}

// Ensure returns the clip for a spec, building it when it is not cached. Several callers asking for the same clip
// share one build, a failure is remembered for a while (a broken FFmpeg must not be started again every second) and
// ctx only abandons the wait: the build itself is bounded by its own timeout.
func (s *Store) Ensure(ctx context.Context, sp Spec) (Result, error) {
	var note string
	if sp.Image != "" {
		if _, err := s.ImagePath(sp.Image); err != nil {
			note = "the picture is missing: the card is used instead"
			sp.Image, sp.Background, sp.HideText = "", BgDark, false
		}
	}
	caps := s.detect()
	if caps.err != nil {
		return Result{}, caps.err
	}
	key := sp.Key()
	path := filepath.Join(s.dir, key+".ts")
	if validClip(path) {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
		return Result{Path: path, Note: note}, nil
	}

	s.jobsMu.Lock()
	if f, ok := s.failed[key]; ok && time.Since(f.at) < retryAfter {
		s.jobsMu.Unlock()
		return Result{}, f.err
	}
	j, running := s.jobs[key]
	if !running {
		j = &job{done: make(chan struct{})}
		s.jobs[key] = j
		go func() {
			j.res, j.err = s.encode(sp, path, caps)
			s.jobsMu.Lock()
			delete(s.jobs, key)
			if j.err != nil {
				s.failed[key] = failure{j.err, time.Now()}
			} else {
				delete(s.failed, key)
			}
			s.jobsMu.Unlock()
			close(j.done)
		}()
	}
	s.jobsMu.Unlock()

	select {
	case <-j.done:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	if j.err != nil {
		return Result{}, j.err
	}
	j.res.Note = note
	return j.res, nil
}

func validClip(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() < minClip || info.Size()%188 != 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 1)
	_, err = f.Read(b)
	return err == nil && b[0] == 0x47
}

// encode runs FFmpeg once, off the streaming path, into a temporary file that replaces the clip only when complete.
func (s *Store) encode(sp Spec, path string, caps capabilities) (Result, error) {
	s.build.Lock()
	defer s.build.Unlock()
	if validClip(path) { // another job produced it while this one waited
		return Result{Path: path}, nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Result{}, err
	}
	work, err := os.MkdirTemp(s.dir, ".tmp-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(work)

	if IsVideoID(sp.Image) {
		return s.encodeVideo(sp, path, caps, work)
	}
	imgPath := ""
	if sp.Image != "" && sp.HideText {
		imgPath = filepath.Join(s.dir, sp.Image) // the picture alone: FFmpeg scales it
	} else {
		// The card, or the picture with the title and the text over it, is drawn here and handed to FFmpeg as a
		// still picture.
		imgPath = filepath.Join(work, "card.png")
		img, err := s.Frame(sp)
		if err != nil {
			return Result{}, fmt.Errorf("the waiting screen card could not be drawn: %w", err)
		}
		f, err := os.Create(imgPath)
		if err != nil {
			return Result{}, err
		}
		err = writePNG(f, img)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return Result{}, fmt.Errorf("the waiting screen card could not be drawn: %w", err)
		}
	}
	return s.run(buildArgs(caps, imgPath), work, path, buildTimeout)
}

// encodeVideo builds the clip of a video, with the title and the text drawn here and laid over it by FFmpeg.
func (s *Store) encodeVideo(sp Spec, path string, caps capabilities, work string) (Result, error) {
	src := filepath.Join(s.dir, sp.Image)
	vi := s.probe(sp.Image, src)
	if !vi.video {
		return Result{}, fmt.Errorf("FFmpeg finds no video in the waiting screen's video %s", sp.Image)
	}
	overlay := ""
	if !sp.HideText {
		overlay = filepath.Join(work, "text.png")
		img, err := RenderTextLayer(sp)
		if err != nil {
			return Result{}, fmt.Errorf("the waiting screen text could not be drawn: %w", err)
		}
		f, err := os.Create(overlay)
		if err != nil {
			return Result{}, err
		}
		err = writePNG(f, img)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return Result{}, fmt.Errorf("the waiting screen text could not be drawn: %w", err)
		}
	}
	return s.run(videoArgs(caps, sp.Image, src, overlay, vi), work, path, videoBuildTimeout)
}

// run runs FFmpeg in work, where it writes out.ts, and moves the result to path when it is a usable clip.
func (s *Store) run(args []string, work, path string, timeout time.Duration) (Result, error) {
	out := filepath.Join(work, "out.ts")
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
	cmd.Dir = work
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr == nil && validClip(out) {
		if err := os.Rename(out, path); err != nil {
			return Result{}, err
		}
		return Result{Path: path}, nil
	}
	msg := strings.TrimSpace(tail(stderr.String(), 300))
	if runErr != nil {
		return Result{}, fmt.Errorf("FFmpeg could not build the waiting screen: %v: %s", runErr, msg)
	}
	return Result{}, fmt.Errorf("FFmpeg produced an unusable waiting screen: %s", msg)
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// buildArgs is the FFmpeg command line: a still picture (the drawn card or an uploaded one) looped for Duration, with
// silent audio, written to out.ts in the working directory.
func buildArgs(caps capabilities, imagePath string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-loop", "1", "-framerate", "25", "-i", imagePath,
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo",
		"-vf", "scale=w=1280:h=720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,format=yuv420p",
		"-t", fmt.Sprintf("%d", int(Duration.Seconds())), "-r", "25",
		"-c:v", caps.video, "-preset", "veryfast", "-profile:v", "main", "-b:v", "500k", "-maxrate", "500k", "-bufsize", "1000k",
		"-g", "25", "-keyint_min", "25", "-sc_threshold", "0", "-threads", "2",
		"-c:a", caps.audio, "-b:a", "96k", "-ar", "48000", "-ac", "2",
		"-map", "0:v:0", "-map", "1:a:0", "-shortest",
		"-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0"}
	if caps.initialDiscontinuity {
		args = append(args, "-mpegts_flags", "+initial_discontinuity")
	}
	return append(args, "out.ts")
}
