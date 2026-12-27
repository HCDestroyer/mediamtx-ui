package slate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A waiting screen may also be a short video: it is uploaded once, checked with FFmpeg (it must decode and carry a
// video stream), and turned into a clip at constant rate when a service needs it, with its own sound and the title
// and the text laid over it as a picture drawn here (FFmpeg's overlay filter, which every build has: no drawtext).

const (
	// MaxVideoBytes is the largest video accepted.
	MaxVideoBytes = 40 << 20
	// MaxVideoSec is the longest part of a video played: a longer one is cut.
	MaxVideoSec = 60
	// maxVideos bounds the disk the videos can take.
	maxVideos = 8

	videoKbps = 2000 // H.264 rate of a video clip
	audioKbps = 128
	muxKbps   = 2400 // constant rate of the transport stream: video, audio and room for the headers

	videoBuildTimeout = 5 * time.Minute
	probeTimeout      = 20 * time.Second
)

// IsVideoID reports whether id names an uploaded video (MP4/MOV stored as .mp4, transport streams as .mts).
func IsVideoID(id string) bool {
	return IsImageID(id) && (strings.HasSuffix(id, ".mp4") || strings.HasSuffix(id, ".mts"))
}

// sniffVideo says how a file is stored when it is a video ("mp4" or "mts"), from its own bytes; "" when it is not.
func sniffVideo(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" { // ISO base media: MP4, MOV
		return "mp4"
	}
	if len(data) >= 188*3 && data[0] == 0x47 && data[188] == 0x47 && data[376] == 0x47 {
		return "mts"
	}
	return ""
}

// demuxer is the FFmpeg input format of a stored video: it is always given, so FFmpeg never guesses from the content.
func demuxer(id string) string {
	if strings.HasSuffix(id, ".mts") {
		return "mpegts"
	}
	return "mov"
}

// posterName is the still picture of a video, used for the panel's thumbnail and preview.
func posterName(id string) string { return id + ".poster.jpg" }

// videoInput are the FFmpeg options that open a stored video: its format fixed and only local files allowed, so a
// crafted upload cannot make FFmpeg reach anything else.
func videoInput(id, path string) []string {
	return []string{"-protocol_whitelist", "file", "-f", demuxer(id), "-i", path}
}

type videoInfo struct {
	video    bool
	audio    bool
	duration float64 // seconds; 0 when unknown
}

var (
	durationRe = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)
	streamRe   = regexp.MustCompile(`(?m)^\s*Stream #\d+:\d+.*?: (Video|Audio): (.*)$`)
)

// parseProbe reads what FFmpeg prints about an input.
func parseProbe(out string) videoInfo {
	var vi videoInfo
	if m := durationRe.FindStringSubmatch(out); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		s, _ := strconv.ParseFloat(m[3], 64)
		vi.duration = float64(h*3600+mi*60) + s
	}
	for _, m := range streamRe.FindAllStringSubmatch(out, -1) {
		switch {
		case m[1] == "Video" && !strings.Contains(m[2], "attached pic"): // a cover picture is not the video
			vi.video = true
		case m[1] == "Audio":
			vi.audio = true
		}
	}
	return vi
}

// probe asks FFmpeg what a stored video holds. FFmpeg exits with an error without an output file: what it printed
// is what counts.
func (s *Store) probe(id, path string) videoInfo {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.ffmpeg, append([]string{"-hide_banner", "-nostdin"}, videoInput(id, path)...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	return parseProbe(stderr.String())
}

// saveVideo stores an uploaded video after FFmpeg confirmed it holds a video it can decode, with its poster.
func (s *Store) saveVideo(data []byte, ext string) (string, error) {
	if len(data) > MaxVideoBytes {
		return "", fmt.Errorf("%w: a video is limited to %d MB", ErrImage, MaxVideoBytes>>20)
	}
	if err := s.detect().err; err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])[:16] + "." + ext
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	all := s.imagesLocked()
	videos := 0
	for _, x := range all {
		if IsVideoID(x) {
			videos++
		}
	}
	if len(all) >= maxImages {
		return "", fmt.Errorf("there are already %d slate pictures and videos; delete one first", maxImages)
	}
	if videos >= maxVideos {
		return "", fmt.Errorf("there are already %d slate videos; delete one first", maxVideos)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(s.dir, ".tmp-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, id)
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if vi := s.probe(id, tmp); !vi.video {
		return "", fmt.Errorf("%w: FFmpeg finds no video in the file", ErrImage)
	}
	poster := filepath.Join(work, posterName(id))
	if err := s.extractPoster(id, tmp, poster); err != nil {
		return "", fmt.Errorf("%w: the video cannot be decoded: %v", ErrImage, err)
	}
	if err := os.Rename(poster, filepath.Join(s.dir, posterName(id))); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(filepath.Join(s.dir, posterName(id)))
		return "", err
	}
	return id, nil
}

// extractPoster writes one frame of the video, a second in (or the first one, for a shorter video), as a JPEG no
// larger than the clip.
func (s *Store) extractPoster(id, src, dst string) error {
	var last error
	for _, seek := range [][]string{{"-ss", "1"}, nil} {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, seek...)
		args = append(args, videoInput(id, src)...)
		args = append(args, "-map", "0:v:0", "-frames:v", "1", "-an",
			"-vf", "scale=w=1280:h=720:force_original_aspect_ratio=decrease:out_range=full,format=yuvj420p", "-c:v", "mjpeg", "-q:v", "3", "-f", "image2", dst)
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, s.ffmpeg, args...)
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()
		if info, serr := os.Stat(dst); err == nil && serr == nil && info.Size() > 0 {
			return nil
		}
		last = fmt.Errorf("%v %s", err, strings.TrimSpace(tail(stderr.String(), 200)))
	}
	return last
}

// videoArgs is the FFmpeg command line of a video clip: the video fitted into 1280x720 at its own frame rate, the
// text layer laid over it (when there is one), its own sound (or silence), cut at MaxVideoSec, written at a
// constant rate so the clip plays back at exactly the pace of its bytes.
func videoArgs(caps capabilities, id, videoPath, overlayPath string, vi videoInfo) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	args = append(args, videoInput(id, videoPath)...)
	next := 1
	fit := "[0:v:0]scale=w=1280:h=720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2:color=black,setsar=1"
	graph := fit + ",format=yuv420p[v]"
	if overlayPath != "" {
		args = append(args, "-loop", "1", "-framerate", "25", "-i", overlayPath)
		graph = fit + "[bg];[bg][1:v]overlay=0:0:shortest=1,format=yuv420p[v]"
		next++
	}
	audio := "0:a:0"
	if !vi.audio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		audio = fmt.Sprintf("%d:a:0", next)
	}
	dur := float64(MaxVideoSec)
	if vi.duration > 0 && vi.duration < dur {
		dur = vi.duration
	}
	args = append(args, "-filter_complex", graph, "-map", "[v]", "-map", audio,
		"-t", strconv.FormatFloat(dur, 'f', 3, 64),
		"-c:v", caps.video, "-preset", "veryfast", "-profile:v", "main",
		"-b:v", fmt.Sprintf("%dk", videoKbps), "-maxrate", fmt.Sprintf("%dk", videoKbps), "-bufsize", fmt.Sprintf("%dk", videoKbps),
		"-force_key_frames", "expr:gte(t,n_forced*1)", "-sc_threshold", "0", "-threads", "2",
		"-c:a", caps.audio, "-b:a", fmt.Sprintf("%dk", audioKbps), "-ar", "48000", "-ac", "2",
		"-f", "mpegts", "-muxrate", fmt.Sprintf("%dk", muxKbps), "-muxdelay", "0", "-muxpreload", "0")
	if caps.initialDiscontinuity {
		args = append(args, "-mpegts_flags", "+initial_discontinuity")
	}
	return append(args, "out.ts")
}
