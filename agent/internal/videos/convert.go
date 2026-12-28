package videos

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// quality is what a video becomes: the box it is fitted in (never made larger) and its rates.
type quality struct {
	width, height int
	video, audio  int // kb/s
	fps           float64
}

var qualities = map[string]quality{
	"light":  {854, 480, 1000, 96, 30},
	"normal": {1280, 720, 2000, 128, 60},
	"high":   {1920, 1080, 4500, 192, 60},
}

const (
	minVideo      = 300 // kb/s, however small the original is
	minClip       = 188 * 50
	detectTimeout = 10 * time.Second
	probeTimeout  = 60 * time.Second
	unknown       = "?"
	unlikely      = 800 // kb/s: a transport stream with less says a length that is not true, or is small to read
	// headBytes is how much of a file says what it is.
	headBytes = 512
)

type codecs struct {
	err           error
	audio         string
	discontinuity bool // the muxer can say that a loop starts again
}

func (s *Store) detect() codecs {
	s.capOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), detectTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-encoders").Output()
		if err != nil {
			s.caps.err = fmt.Errorf("FFmpeg is not available (%s): the videos need it", s.ffmpeg)
			return
		}
		has := func(name string) bool {
			for l := range strings.Lines(string(out)) {
				if f := strings.Fields(l); len(f) >= 2 && f[1] == name {
					return true
				}
			}
			return false
		}
		switch {
		case !has("libx264"):
			s.caps.err = errors.New("this FFmpeg has no libx264 encoder: videos cannot be converted")
		case has("aac"): // browsers do not play MP2
			s.caps.audio = "aac"
		case has("mp2"):
			s.caps.audio = "mp2"
		default:
			s.caps.err = errors.New("this FFmpeg has neither the aac nor the mp2 encoder: videos cannot be converted")
		}
		if mux, err := exec.CommandContext(ctx, s.ffmpeg, "-hide_banner", "-h", "muxer=mpegts").Output(); err == nil {
			s.caps.discontinuity = strings.Contains(string(mux), "initial_discontinuity")
		}
	})
	return s.caps
}

var errStalled = errors.New("FFmpeg stopped advancing")

// Available says whether videos can be converted here, and why not.
func (s *Store) Available() error { return s.detect().err }

// sniff names the FFmpeg demuxer of a file by its first bytes, never by its name; unknown when it is none of these.
func sniff(b []byte) string {
	at := func(i int, magic string) bool { return len(b) >= i+len(magic) && string(b[i:i+len(magic)]) == magic }
	switch {
	case at(4, "ftyp"), at(4, "moov"), at(4, "mdat"), at(4, "wide"), at(4, "free"), at(4, "skip"):
		return "mov" // MP4, MOV and the like
	case at(0, "\x1a\x45\xdf\xa3"):
		return "matroska" // MKV and WebM
	case at(0, "RIFF") && at(8, "AVI "):
		return "avi"
	case at(0, "\x30\x26\xb2\x75\x8e\x66\xcf\x11"):
		return "asf" // WMV
	case at(0, "FLV"):
		return "flv"
	case at(0, "\x00\x00\x01\xba"):
		return "mpeg"
	case at(0, "G") && at(188, "G") && at(376, "G"), at(4, "G") && at(196, "G") && at(388, "G"):
		return "mpegts" // the second one is the .m2ts of the cameras
	}
	return unknown
}

// input opens a file with its format fixed and only local files allowed, so what somebody uploads cannot make FFmpeg
// go anywhere else.
func input(format, path string) []string {
	return []string{"-protocol_whitelist", "file", "-f", format, "-i", path}
}

type info struct {
	video, audio  bool
	plain         bool // converted without a silence at the end of its sound
	codec         string
	width, height int
	fps, duration float64
}

var (
	durationRe = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)
	streamRe   = regexp.MustCompile(`(?m)^\s*Stream #\d+:\d+.*?: (Video|Audio): (\w+)(.*)$`)
	sizeRe     = regexp.MustCompile(`, (\d{2,5})x(\d{2,5})`)
	fpsRe      = regexp.MustCompile(`, ([\d.]+)(k?) fps`)
)

func clock(h, m, s string) float64 {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.ParseFloat(s, 64)
	return float64(hh*3600+mm*60) + ss
}

func parseProbe(out string) info {
	var i info
	if m := durationRe.FindStringSubmatch(out); m != nil {
		i.duration = clock(m[1], m[2], m[3])
	}
	for _, m := range streamRe.FindAllStringSubmatch(out, -1) {
		if m[1] == "Audio" {
			i.audio = true
			continue
		}
		if i.video || strings.Contains(m[3], "attached pic") { // the first one counts, and a cover is not a video
			continue
		}
		i.video, i.codec = true, m[2]
		if d := sizeRe.FindStringSubmatch(m[3]); d != nil {
			i.width, _ = strconv.Atoi(d[1])
			i.height, _ = strconv.Atoi(d[2])
		}
		if f := fpsRe.FindStringSubmatch(m[3]); f != nil && f[2] == "" {
			i.fps, _ = strconv.ParseFloat(f[1], 64)
		}
	}
	return i
}

// probe asks FFmpeg what a file has. Without an output it always ends in error: what it wrote is what counts.
func (s *Store) probe(ctx context.Context, format, path string) info {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.ffmpeg, append([]string{"-hide_banner", "-nostdin"}, input(format, path)...)...)
	var out bytes.Buffer
	cmd.Stderr = &out
	_ = cmd.Run()
	return parseProbe(out.String())
}

// rate writes a frame rate as television does: 29.97 is 30000/1001.
func rate(fps, most float64) string {
	if fps < 5 {
		fps = 25
	}
	for fps > most+0.5 {
		fps /= 2
	}
	for _, n := range []int{24, 30, 60} {
		if math.Abs(fps-float64(n)*1000/1001) < 0.011 {
			return fmt.Sprintf("%d000/1001", n)
		}
	}
	return strconv.FormatFloat(math.Round(fps*100)/100, 'f', -1, 64)
}

// rates chooses those of the result. A video that was already light is not made heavier than it came: the newer
// codecs say the same with less, so theirs may grow a little.
func rates(q quality, i info, size int64) (video, mux int) {
	video = q.video
	if i.duration > 1 {
		was := float64(size) * 8 / 1000 / i.duration
		switch i.codec {
		case "hevc", "av1", "vp9", "vvc":
			was *= 1.6
		}
		video = min(video, max(minVideo, int(was)*100/113-q.audio))
	}
	return video, (video + q.audio) * 113 / 100 // with room for the headers
}

func arguments(c codecs, v Video, i info, from, to string) ([]string, int) {
	q := qualities[v.Quality]
	video, mux := rates(q, i, v.Size)
	// Square pixels, inside the box and even. A video that stands is put in the middle of a wide picture: no decoder
	// or television expects a tall one.
	graph := fmt.Sprintf("[0:v:0]yadif=deint=interlaced,scale=w='trunc(iw*sar/2)*2':h=ih,setsar=1,"+
		"scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease,"+
		"pad=w='if(lt(iw,ih),2*ceil(ih*8/9),2*ceil(iw/2))':h='2*ceil(ih/2)':x='(ow-iw)/2':y='(oh-ih)/2':color=black,setsar=1,fps=%s,format=yuv420p[v]", q.width, q.height, rate(i.fps, q.fps))
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-progress", "pipe:1"}
	args = append(args, input(v.Format, from)...)
	audio := "0:a:0"
	if !i.audio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		audio = "1:a:0"
	}
	// A sound that ends before its picture goes on in silence, so the loop does not lose it. The length that a
	// transport stream says is a guess: there both end when they end.
	sound := "aresample=async=1"
	length := i.duration
	open := false
	if known := length > 0 && v.Format != "mpegts" && v.Format != "mpeg"; !known {
		length, open = 0, !i.audio
	} else if !i.plain {
		sound += ",apad"
	}
	// Picture and sound go in one graph: in two, with the silence at the end of one of them, FFmpeg 8 stops for ever in
	// the middle of some long videos, each part waiting for the other.
	args = append(args, "-filter_complex", graph+";["+audio+"]"+sound+"[a]", "-map", "[v]", "-map", "[a]", "-sn", "-dn", "-map_metadata", "-1")
	if open {
		args = append(args, "-shortest")
	}
	if most := float64(v.MaxSec); most > 0 && (length == 0 || length > most) {
		length = most
	}
	if length > 0 {
		args = append(args, "-t", strconv.FormatFloat(length, 'f', 3, 64))
	}
	k := func(n int) string { return strconv.Itoa(n) + "k" }
	args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-profile:v", "main", "-b:v", k(video), "-maxrate", k(video), "-bufsize", k(video),
		"-force_key_frames", "expr:gte(t,n_forced*2)", "-sc_threshold", "0", "-threads", strconv.Itoa(max(1, min(4, runtime.NumCPU()/2))),
		"-c:a", c.audio, "-b:a", k(q.audio), "-ar", "48000", "-ac", "2",
		"-f", "mpegts", "-muxrate", k(mux), "-muxdelay", "0", "-muxpreload", "0")
	if c.discontinuity {
		args = append(args, "-mpegts_flags", "+initial_discontinuity")
	}
	return append(args, to), mux
}

// command runs FFmpeg with the lowest priority: the channels on air come first.
func (s *Store) command(ctx context.Context, args []string) *exec.Cmd {
	if runtime.GOOS != "windows" {
		if nice, err := exec.LookPath("nice"); err == nil {
			return exec.CommandContext(ctx, nice, append([]string{"-n", "19", s.ffmpeg}, args...)...)
		}
	}
	return exec.CommandContext(ctx, s.ffmpeg, args...)
}

// work converts one at a time, in the order they came.
func (s *Store) work(ctx context.Context) {
	defer close(s.done)
	for {
		s.mu.Lock()
		var v Video
		for _, x := range s.list {
			if x.State == Queued {
				x.State, x.Percent = Converting, 0
				v = *x
				break
			}
		}
		job, cancel := context.WithCancel(ctx)
		s.now, s.cancel = v.ID, cancel
		s.mu.Unlock()
		if v.ID == "" {
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		done, why, err := s.convert(job, v)
		cancel()
		if ctx.Err() != nil { // the agent closes: it begins again next time
			_ = os.Remove(s.unfinished(v.ID))
			return
		}
		s.finish(v, done, why, err)
	}
}

func (s *Store) finish(v Video, done Video, why string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now, s.cancel = "", nil
	_ = os.Remove(s.unfinished(v.ID))
	_ = os.Remove(s.original(v.ID))
	x := s.findLocked(v.ID)
	if x == nil { // taken away while it was made
		_ = os.Remove(s.Path(v.ID))
		_ = os.Remove(s.poster(v.ID))
		return
	}
	if why != "" {
		x.State, x.Why, x.Percent = Failed, why, 0
		s.log.Warn("a video could not be converted", "video", v.ID, "why", why, "error", err)
	} else {
		*x = done
	}
	if err := s.saveLocked(); err != nil {
		s.log.Warn("the list of videos could not be saved", "error", err)
	}
}

func (s *Store) convert(ctx context.Context, v Video) (Video, string, error) {
	from := s.original(v.ID)
	i := s.probe(ctx, v.Format, from)
	if !i.video {
		return v, WhyNoVideo, nil
	}
	if (v.Format == "mpegts" || v.Format == "mpeg") && float64(v.Size)*8/1000 < i.duration*unlikely {
		// Its length is a guess from its first and last times, and a recording that jumps makes it hours: it is read
		// once to know. What it says then is right, or it is not known.
		args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-progress", "pipe:1"}, input(v.Format, from)...)
		i.duration, _ = s.run(ctx, "", 0, append(args, "-map", "0:v:0", "-c", "copy", "-f", "null", "-"))
	}
	length := i.duration
	if v.MaxSec > 0 && (length == 0 || length > float64(v.MaxSec)) {
		length = float64(v.MaxSec)
	}
	args, mux := arguments(s.detect(), v, i, from, s.unfinished(v.ID))
	if free, ok := s.FreeMB(); ok && uint64(length*float64(mux)/8/1024) > free {
		return v, WhySpace, nil
	}
	_, err := s.run(ctx, v.ID, length, args)
	if errors.Is(err, errStalled) { // once more, as simple as it can be
		s.log.Warn("the conversion of a video stood still, it begins again", "video", v.ID)
		i.plain = true
		args, _ = arguments(s.detect(), v, i, from, s.unfinished(v.ID))
		_, err = s.run(ctx, v.ID, length, args)
	}
	if err != nil {
		if free, ok := s.freeMB(s.dir); ok && free < 64 {
			return v, WhySpace, err
		}
		return v, WhyRead, err
	}
	st, err := os.Stat(s.unfinished(v.ID))
	if err != nil || st.Size() < minClip {
		return v, WhyRead, err
	}
	got := s.probe(ctx, "mpegts", s.unfinished(v.ID))
	if !got.video {
		return v, WhyRead, nil
	}
	s.shoot(ctx, v.ID, got.duration)
	if err := os.Rename(s.unfinished(v.ID), s.Path(v.ID)); err != nil {
		return v, WhyRead, err
	}
	v.State, v.Percent, v.Why, v.Format = Ready, 0, "", ""
	v.FinalSize, v.Kbps, v.Width, v.Height = st.Size(), mux, got.width, got.height
	v.DurationSec = math.Round(float64(st.Size())*8/float64(mux)/100) / 10 // what the loop lasts at its rate
	return v, "", nil
}

// run waits for FFmpeg, tells how far the video id is, and gives how much it went through. One that stands still is ended.
func (s *Store) run(ctx context.Context, id string, length float64, args []string) (secs float64, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	cmd := s.command(ctx, args)
	cmd.WaitDelay = 5 * time.Second
	still := time.AfterFunc(s.stalled, func() { cancel(errStalled) })
	defer still.Stop()
	var wrong bytes.Buffer
	cmd.Stderr = &tailWriter{b: &wrong}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	was := map[string]string{}
	for lines := bufio.NewScanner(out); lines.Scan(); {
		name, at, _ := strings.Cut(lines.Text(), "=")
		if (name == "frame" || name == "total_size" || name == "out_time") && was[name] != at {
			was[name] = at
			still.Reset(s.stalled)
		}
		p := strings.Split(strings.TrimSpace(at), ":")
		if name != "out_time" || len(p) != 3 {
			continue
		}
		secs = max(secs, clock(p[0], p[1], p[2]))
		if length <= 0 {
			continue
		}
		s.mu.Lock()
		if v := s.findLocked(id); v != nil {
			v.Percent = max(v.Percent, min(99, int(secs*100/length)))
		}
		s.mu.Unlock()
	}
	if err := cmd.Wait(); err != nil {
		if cause := context.Cause(ctx); errors.Is(cause, errStalled) {
			err = cause
		}
		return 0, fmt.Errorf("%w: %s", err, strings.TrimSpace(wrong.String()))
	}
	return secs, nil
}

// tailWriter keeps the first errors only: a broken file may have one for each frame.
type tailWriter struct{ b *bytes.Buffer }

func (t *tailWriter) Write(p []byte) (int, error) {
	if room := 600 - t.b.Len(); room > 0 {
		t.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// shoot leaves a picture of the video for the panel; without it there is only no picture.
func (s *Store) shoot(ctx context.Context, id string, length float64) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	// A seek in a short transport stream may land after its end: then the beginning will do.
	for _, at := range []float64{min(length/10, 20), 0} {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-ss", strconv.FormatFloat(at, 'f', 2, 64)}
		args = append(args, input("mpegts", s.unfinished(id))...)
		args = append(args, "-map", "0:v:0", "-frames:v", "1", "-an", "-vf", "scale=320:-2:out_range=full,format=yuvj420p", "-c:v", "mjpeg", "-q:v", "4", "-f", "image2", s.poster(id))
		err := exec.CommandContext(ctx, s.ffmpeg, args...).Run()
		if st, serr := os.Stat(s.poster(id)); err == nil && serr == nil && st.Size() > 0 {
			return
		}
	}
	s.log.Debug("no picture of a video", "video", id)
}
