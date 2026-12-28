package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"

	"nodo/agent/internal/ts"
)

// FFmpeg is only a protocol adapter here: it copies the streams (-c copy), so it costs almost no CPU.
// The processing that matters (PIDs, PSI, continuity, failover) happens in the agent.

// defaultHTTPUserAgent is sent to HTTP(S) sources unless the address sets #ua=.
const defaultHTTPUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"

// ValidateUserAgent rejects values that could break the HTTP header (control characters) or are absurdly long.
func ValidateUserAgent(ua string) error {
	if len(ua) > 200 {
		return fmt.Errorf("the user agent is longer than 200 characters")
	}
	for _, r := range ua {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the user agent has control characters")
		}
	}
	return nil
}

// ffmpegInputArgs reads any URL FFmpeg understands and writes MPEG-TS to stdout.
func ffmpegInputArgs(url string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if strings.HasPrefix(url, "rtsp://") || strings.HasPrefix(url, "rtsps://") {
		args = append(args, "-rtsp_transport", "tcp")
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		// A stalled connection must fail in seconds so the backup logic reacts, and a dropped one is retried before
		// giving up. Every option here exists in FFmpeg 3.4, which old hosts still run.
		args = append(args,
			"-rw_timeout", "15000000",
			"-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "4")
	}
	if strings.Contains(strings.ToLower(url), ".m3u8") {
		// FFmpeg downloads HLS segments as fast as the network allows, which hands the agent six seconds of video at
		// once; -re reads them at the stream's own pace so the output is steady.
		args = append(args, "-re")
	}
	args = append(args, "-i", url, "-map", "0:v?", "-map", "0:a?")
	// HLS carries its subtitles as WebVTT, which MPEG-TS cannot hold: asking for them only made old FFmpeg builds
	// (3.4 crashes with a segmentation fault) fail on those playlists.
	if !strings.Contains(strings.ToLower(url), ".m3u8") {
		args = append(args, "-map", "0:s?")
	}
	return append(args,
		"-c", "copy",
		"-flush_packets", "1", "-muxdelay", "0", "-muxpreload", "0",
		"-f", "mpegts", "pipe:1")
}

// ffmpegOutputArgs reads MPEG-TS from stdin and publishes it to a URL in the given container format.
func ffmpegOutputArgs(url, format string) []string {
	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v?", "-map", "0:a?",
		"-c", "copy",
	}
	if format == "rtsp" {
		args = append(args, "-rtsp_transport", "tcp")
	}
	return append(args, "-f", format, url)
}

// tailBuffer keeps the end of FFmpeg's stderr to explain a failure.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2048 {
		t.buf = t.buf[len(t.buf)-2048:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(bytes.ToValidUTF8(t.buf, nil)))
}

// secretOption matches query/option values that carry credentials or signed tokens (HLS URLs often embed a JWT).
var secretOption = regexp.MustCompile(`(?i)((?:passphrase|streamid|pass|password|key|token|auth|authorization|sig|signature|hdnts|hdnea|policy|jwt|secret|session|credential)=)[^&#\s'"]*`)

// requestOption matches the address options that carry request headers. Their values hold spaces and colons, so
// they are hidden up to the next option.
var requestOption = regexp.MustCompile(`(?i)((?:cookies?|headers|referer)=)[^&#]*`)

// Redact hides credentials of a URL, secret query values and request headers, so errors and logs can show it.
func Redact(s string) string {
	s = requestOption.ReplaceAllString(redactUserinfo(s), "${1}***")
	return secretOption.ReplaceAllString(s, "${1}***")
}

func redactUserinfo(s string) string {
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		if at := strings.LastIndex(rest, "@"); at >= 0 && !strings.Contains(rest[:at], "/") {
			return s[:i+3] + "***@" + rest[at+1:]
		}
	}
	return s
}

type ffmpegInput struct {
	bin, url string
	// userAgent is sent to HTTP(S) sources that refuse FFmpeg's own (Astra's #ua= option).
	userAgent string
	// opts are the extra request headers; variant picks a rendition of a master playlist ("" keeps the URL).
	opts    httpOpts
	variant string
}

func newFFmpegInput(url string, cfg Config) (Input, error) {
	return &ffmpegInput{bin: ffmpegBin(cfg), url: url, userAgent: cfg.UserAgent}, nil
}

func ffmpegBin(cfg Config) string {
	if cfg.FFmpeg != "" {
		return cfg.FFmpeg
	}
	return "ffmpeg"
}

func (in *ffmpegInput) Run(ctx context.Context, emit func([]byte)) error {
	ua := in.userAgent
	isHTTP := strings.HasPrefix(in.url, "http://") || strings.HasPrefix(in.url, "https://")
	if ua == "" && isHTTP {
		// Many CDNs answer FFmpeg's own "Lavf" agent with 403 or reset the connection.
		ua = defaultHTTPUserAgent
	}
	url := in.url
	if in.variant != "" && isHTTP {
		// Looked up on every start, so a master playlist that changes is followed after each restart.
		if v := resolveVariant(ctx, in.url, in.variant, ua, in.opts); v != "" {
			url = v
		}
	}
	args := ffmpegInputArgs(url)
	var extra []string
	if ua != "" {
		extra = append(extra, "-user_agent", ua)
	}
	if isHTTP {
		if h := in.opts.ffmpegHeaders(); h != "" {
			extra = append(extra, "-headers", h)
		}
	}
	if len(extra) > 0 {
		for i, a := range args {
			if a == "-i" {
				args = append(args[:i:i], append(extra, args[i:]...)...)
				break
			}
		}
	}
	cmd := exec.CommandContext(ctx, in.bin, args...)
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start ffmpeg: %w", err)
	}
	var align Aligner
	var clocks ts.Clocks
	buf := make([]byte, 64*1024)
	for {
		n, rerr := out.Read(buf)
		if n > 0 {
			align.Write(buf[:n], func(b []byte) { emit(clocks.Add(b)) })
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				_ = cmd.Process.Kill()
			}
			break
		}
	}
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("ffmpeg stopped reading %s: %v: %s", Redact(in.url), werr, stderr.String())
}

type ffmpegOutput struct {
	bin, url, format string
}

func newFFmpegOutput(url, format string, cfg Config) (Output, error) {
	return &ffmpegOutput{bin: ffmpegBin(cfg), url: url, format: format}, nil
}

func (o *ffmpegOutput) Run(ctx context.Context, in <-chan []byte) error {
	cmd := exec.CommandContext(ctx, o.bin, ffmpegOutputArgs(o.url, o.format)...)
	stderr := &tailBuffer{}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start ffmpeg: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for {
		select {
		case <-ctx.Done():
			_ = stdin.Close()
			<-exited
			return nil
		case err := <-exited:
			return fmt.Errorf("ffmpeg stopped publishing to %s: %v: %s", Redact(o.url), err, stderr.String())
		case batch, ok := <-in:
			if !ok {
				_ = stdin.Close()
				<-exited
				return nil
			}
			if _, err := stdin.Write(batch); err != nil {
				<-exited
				return fmt.Errorf("ffmpeg stopped publishing to %s: %s", Redact(o.url), stderr.String())
			}
		}
	}
}
