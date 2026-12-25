package restream

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Video is what the source's picture is, or what goes out.
type Video struct {
	Codec      string  `json:"codec"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	FPS        float64 `json:"fps,omitempty"`
	Interlaced bool    `json:"interlaced,omitempty"`
	pixfmt     string
	shape      float64 // width by height as it is seen, with pixels that may not be square
}

// Audio is one of the source's audio tracks.
type Audio struct {
	Codec    string `json:"codec"`
	Rate     int    `json:"rate,omitempty"`
	Channels string `json:"channels,omitempty"`
	Lang     string `json:"lang,omitempty"`
}

// Media is what a stream carries.
type Media struct {
	Video *Video  `json:"video,omitempty"`
	Audio []Audio `json:"audio"`
}

var (
	streamRe = regexp.MustCompile(`Stream #0:\d+(?:\[0x[0-9a-fA-F]+\])?(?:\(([A-Za-z]{2,3})[^)]*\))?: (Video|Audio): (\w+)([^,]*)(?:, (.*))?$`)
	sizeRe   = regexp.MustCompile(`\b(\d{2,5})x(\d{2,5})\b`)
	fpsRe    = regexp.MustCompile(`([\d.]+k?) fps`)
	tbrRe    = regexp.MustCompile(`([\d.]+k?) tbr`)
	rateRe   = regexp.MustCompile(`(\d+) Hz`)
	pixRe    = regexp.MustCompile(`^(?:[^,]*, )?(yuv\w+|nv12|p010\w*|gray\w*)`)
	darRe    = regexp.MustCompile(`DAR (\d+):(\d+)`)
	fieldRe  = regexp.MustCompile(`(?:top|bottom) (?:coded )?first`)
)

// parseMedia reads the streams FFmpeg lists for an input on its error output.
func parseMedia(stderr string) Media {
	m := Media{Audio: []Audio{}}
	for _, line := range strings.Split(stderr, "\n") {
		g := streamRe.FindStringSubmatch(strings.TrimSpace(line))
		if g == nil {
			continue
		}
		lang, kind, codec, rest := g[1], g[2], g[3], g[5]
		if kind == "Audio" {
			a := Audio{Codec: codec, Lang: lang}
			if r := rateRe.FindStringSubmatch(rest); r != nil {
				a.Rate, _ = strconv.Atoi(r[1])
			}
			if f := strings.Split(rest, ", "); len(f) > 1 {
				a.Channels = f[1]
			}
			if a.Rate == 0 { // announced but nothing heard yet: FFmpeg cannot decode it
				a.Channels = ""
			}
			m.Audio = append(m.Audio, a)
			continue
		}
		if m.Video != nil {
			continue
		}
		v := &Video{Codec: codec, Interlaced: fieldRe.MatchString(rest)}
		if s := sizeRe.FindStringSubmatch(rest); s != nil {
			v.Width, _ = strconv.Atoi(s[1])
			v.Height, _ = strconv.Atoi(s[2])
			v.shape = float64(v.Width) / float64(max(v.Height, 1))
		}
		if d := darRe.FindStringSubmatch(rest); d != nil {
			a, _ := strconv.ParseFloat(d[1], 64)
			b, _ := strconv.ParseFloat(d[2], 64)
			if a > 0 && b > 0 {
				v.shape = a / b
			}
		}
		f := fpsRe.FindStringSubmatch(rest)
		if f == nil {
			f = tbrRe.FindStringSubmatch(rest)
		}
		if f != nil && !strings.HasSuffix(f[1], "k") {
			v.FPS, _ = strconv.ParseFloat(f[1], 64)
		}
		if p := pixRe.FindStringSubmatch(rest); p != nil {
			v.pixfmt = p[1]
		}
		m.Video = v
	}
	return m
}

// probeMedia asks FFmpeg what a piece of MPEG-TS carries.
func probeMedia(ctx context.Context, ffmpeg string, sample []byte) (Media, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// Without an output FFmpeg lists the streams and ends with an error: only its text matters.
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-analyzeduration", "10000000", "-probesize", strconv.Itoa(max(len(sample), 32)), "-f", "mpegts", "-i", "pipe:0")
	cmd.Stdin = bytes.NewReader(sample)
	out := &tail{max: 64 << 10}
	cmd.Stderr = out
	err := cmd.Run()
	if cmd.ProcessState == nil {
		return Media{}, err // it did not start
	}
	return parseMedia(out.String()), ctx.Err()
}
