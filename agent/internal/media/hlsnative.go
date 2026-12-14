package media

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/media/hls"
)

// #native= picks the engine of an HLS input:
//
//	(absent), 1   the agent's own reader, which also repairs the stream's clock (see hls.pcrFix); playlists it
//	              cannot read (fMP4, LL-HLS, encryption, separate audio) go to FFmpeg, once per input, with a
//	              notice in the log
//	0             FFmpeg, always
//	strict        the agent's own reader and never FFmpeg (to test a source)

// ValidateNative checks a #native value.
func ValidateNative(v string) error {
	switch v {
	case "", "0", "1", "strict":
		return nil
	}
	return fmt.Errorf("option native must be 0, 1 or strict")
}

// HLSStats describe a native HLS input for the status page.
type HLSStats struct {
	Engine string `json:"engine"` // native or ffmpeg-fallback
	hls.Stats
	Notice string `json:"notice,omitempty"`
}

// HLSReporter is implemented by inputs read by the native HLS reader.
type HLSReporter interface {
	HLSStats() *HLSStats
}

type nativeHLSInput struct {
	ff     *ffmpegInput // the same address read through FFmpeg, for the fallback
	strict bool

	mu       sync.Mutex
	reader   *hls.Reader
	fallback string // why FFmpeg reads this input from now on; empty while native
	authRun  int    // access denials in a row, for the backoff
}

func newNativeHLSInput(ff *ffmpegInput, strict bool) *nativeHLSInput {
	return &nativeHLSInput{ff: ff, strict: strict}
}

func (in *nativeHLSInput) HLSStats() *HLSStats {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.fallback != "" {
		return &HLSStats{Engine: "ffmpeg-fallback", Notice: in.fallback}
	}
	if in.reader == nil {
		return nil
	}
	return &HLSStats{Engine: "native", Stats: in.reader.Stats()}
}

// authBackoff is how long to wait before reconnecting after n access denials in a row: the runtime's own 2 s,
// then 4, 8, 16 and 30 s, so an expired token does not hammer the provider.
func authBackoff(n int) time.Duration {
	if n <= 1 {
		return 0
	}
	return min(time.Duration(1<<(n-1))*2*time.Second, 30*time.Second) - 2*time.Second
}

func (in *nativeHLSInput) Run(ctx context.Context, emit func([]byte)) (err error) {
	in.mu.Lock()
	fallback, wait := in.fallback, authBackoff(in.authRun)
	in.mu.Unlock()
	if fallback != "" {
		return in.ff.Run(ctx, emit)
	}
	if wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
	r := in.newReader()
	defer func() {
		if p := recover(); p != nil { // a bug in the reader must not take the agent down
			err = hls.Unsupported(fmt.Sprintf("internal error in the native reader (%v)", p))
		}
		in.after(err)
	}()
	err = r.Run(ctx, emit)
	if errors.Is(err, hls.ErrUnsupported) && !in.strict && ctx.Err() == nil {
		in.mu.Lock()
		in.fallback = err.Error()
		in.mu.Unlock()
		log.Printf("input %s: %v; FFmpeg reads it from now on", Redact(in.ff.url), err)
		return in.ff.Run(ctx, emit)
	}
	return err
}

func (in *nativeHLSInput) after(err error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if hls.KindOf(err) == hls.KindAuth {
		in.authRun++
	} else if err == nil || hls.KindOf(err) != "" {
		in.authRun = 0
	}
}

func (in *nativeHLSInput) newReader() *hls.Reader {
	ua := in.ff.userAgent
	if ua == "" {
		ua = defaultHTTPUserAgent
	}
	h := http.Header{}
	for _, l := range in.ff.opts.lines() {
		name, value, _ := strings.Cut(l, ": ")
		h.Set(name, value)
	}
	policy := in.ff.variant
	if policy == "" {
		policy = "best" // FFmpeg would read every rendition at once; one is what a channel needs
	}
	src := Redact(in.ff.url)
	r := hls.New(hls.Options{
		URL:       in.ff.url,
		UserAgent: ua,
		Header:    h,
		PickVariant: func(text string, base *url.URL) (string, error) {
			vs, ok := parseMaster(text, base)
			if !ok {
				return "", &hls.Error{Kind: hls.KindBadPlaylist, Msg: "the master playlist lists no rendition"}
			}
			pick := chooseVariant(vs, policy)
			if pick == nil {
				return "", &hls.Error{Kind: hls.KindBadPlaylist, Msg: "no rendition matches the variant option"}
			}
			if pick.separateAudio {
				return "", hls.Unsupported("the rendition takes its audio from a separate playlist, read through FFmpeg")
			}
			return pick.uri, nil
		},
		Event: func(msg string) { log.Printf("input %s: %s", src, msg) },
	})
	in.mu.Lock()
	in.reader = r
	in.mu.Unlock()
	return r
}
