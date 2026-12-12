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
const encoderVersion = 1

const (
	videoSize     = "1280x720"
	buildTimeout  = 90 * time.Second
	detectTimeout = 10 * time.Second
	// minClip is the smallest output taken as a real clip.
	minClip = 188 * 50
)

type capabilities struct {
	err      error
	video    string // "libx264"
	audio    string // "mp2" or "aac"
	drawtext bool
	font     string
}

var fontCandidates = []string{
	"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
	"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
	"/usr/share/fonts/dejavu/DejaVuSans.ttf",
	"/usr/share/fonts/TTF/DejaVuSans.ttf",
	"/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
	"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
	"/usr/share/fonts/liberation/LiberationSans-Regular.ttf",
	"/usr/share/fonts/truetype/freefont/FreeSansBold.ttf",
	"/usr/share/fonts/truetype/freefont/FreeSans.ttf",
	"/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf",
	"/usr/share/fonts/noto/NotoSans-Regular.ttf",
	"/usr/share/fonts/TTF/Arial.ttf",
}

// detect asks FFmpeg once what it can encode. Old builds (3.4 on Ubuntu 18.04) have libx264 and mp2; drawtext needs
// libfreetype and a font on disk, and the card falls back to a plain colour without them.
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
		ctx2, cancel2 := context.WithTimeout(context.Background(), detectTimeout)
		defer cancel2()
		if flt, err := exec.CommandContext(ctx2, s.ffmpeg, "-hide_banner", "-filters").Output(); err == nil && bytes.Contains(flt, []byte(" drawtext ")) {
			for _, f := range fontCandidates {
				if _, err := os.Stat(f); err == nil {
					c.drawtext, c.font = true, f
					break
				}
			}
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
			sp.Image = ""
		}
	}
	caps := s.detect()
	if caps.err != nil {
		return Result{}, caps.err
	}
	if sp.Image == "" && !caps.drawtext {
		if note != "" {
			note += "; "
		}
		note += "this FFmpeg cannot draw text: the card is a plain colour"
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

	imgPath := ""
	if sp.Image != "" {
		imgPath = filepath.Join(s.dir, sp.Image)
	}
	for attempt := 0; attempt < 2; attempt++ {
		text := attempt == 0 && imgPath == "" && caps.drawtext
		args, err := buildArgs(sp, caps, imgPath, work, text)
		if err != nil {
			return Result{}, err
		}
		out := filepath.Join(work, "out.ts")
		ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
		cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
		cmd.Dir = work // relative file names keep the filter free of escaping
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		cancel()
		if runErr == nil && validClip(out) {
			if err := os.Rename(out, path); err != nil {
				return Result{}, err
			}
			note := ""
			if attempt == 1 && caps.drawtext && imgPath == "" {
				note = "the text could not be drawn: the card is a plain colour"
			}
			return Result{Path: path, Note: note}, nil
		}
		if attempt == 1 || !text {
			msg := strings.TrimSpace(tail(stderr.String(), 300))
			if runErr != nil {
				return Result{}, fmt.Errorf("FFmpeg could not build the waiting screen: %v: %s", runErr, msg)
			}
			return Result{}, fmt.Errorf("FFmpeg produced an unusable waiting screen: %s", msg)
		}
		// The text filter failed (font or build quirk): retry once with a plain card.
	}
	return Result{}, errors.New("unreachable")
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// buildArgs is the FFmpeg command line for a spec. Files are named relative to dir (the working directory) so the
// filter graph needs no escaping; the card's text goes through text files, never through the command line.
func buildArgs(sp Spec, caps capabilities, imagePath, dir string, withText bool) ([]string, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	secs := fmt.Sprintf("%d", int(Duration.Seconds()))
	var vf string
	if imagePath != "" {
		args = append(args, "-loop", "1", "-framerate", "25", "-i", imagePath)
		vf = "scale=w=1280:h=720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1,format=yuv420p"
	} else {
		args = append(args, "-f", "lavfi", "-i", "color=c=0x0f172a:s="+videoSize+":r=25")
		vf = "format=yuv420p"
		if withText {
			if err := os.WriteFile(filepath.Join(dir, "name.txt"), []byte(sp.Name), 0o600); err != nil {
				return nil, err
			}
			if err := os.WriteFile(filepath.Join(dir, "text.txt"), []byte(sp.Text), 0o600); err != nil {
				return nil, err
			}
			font := caps.font
			vf = fmt.Sprintf("drawtext=fontfile=%s:textfile=name.txt:fontsize=64:fontcolor=white:x=(w-text_w)/2:y=(h/2)-90,"+
				"drawtext=fontfile=%s:textfile=text.txt:fontsize=40:fontcolor=0x94a3b8:x=(w-text_w)/2:y=(h/2)+10,format=yuv420p", font, font)
		}
	}
	args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
	args = append(args,
		"-vf", vf, "-t", secs, "-r", "25",
		"-c:v", caps.video, "-preset", "veryfast", "-profile:v", "main", "-b:v", "500k", "-maxrate", "500k", "-bufsize", "1000k",
		"-g", "25", "-keyint_min", "25", "-sc_threshold", "0", "-threads", "2",
		"-c:a", caps.audio, "-b:a", "96k", "-ar", "48000", "-ac", "2",
		"-map", "0:v:0", "-map", "1:a:0", "-shortest",
		"-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0", "out.ts")
	return args, nil
}
