package playout

import (
	"math"
	"strings"
	"sync"
	"time"
)

const (
	// resolveWait is the most a start, an event or a list waits for its files: a network disk that is down may take
	// a minute to say so for each one.
	resolveWait = 90 * time.Second
	startWait   = 10 * time.Second
	// eventWait is what an event may hold the ones after it in the same minute, to go out in their order.
	eventWait = 5 * time.Second
	// maxSample is the highest sample taken from a file, 18 dB over full scale: more is a broken file.
	maxSample = 8
)

// resolveAll resolves paths, a few at a time, and gives what each one is; nil for those that are no audio or did not
// answer in wait.
func (p *Player) resolveAll(paths []string, wait time.Duration) []*Track {
	var mu sync.Mutex
	next, left := 0, len(paths)
	out := make([]*Track, len(paths))
	done := make(chan struct{})
	if left == 0 {
		return out
	}
	for range min(4, len(paths)) {
		go func() {
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= len(paths) || p.ctx.Err() != nil {
					return
				}
				t, err := p.resolve(paths[i])
				mu.Lock()
				if err == nil && out != nil {
					out[i] = &t
				}
				if left--; left == 0 {
					close(done)
				}
				mu.Unlock()
			}
		}()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-p.ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	next = len(paths) // the rest is not looked at
	got := out
	out = nil
	return got
}

// listExt are the lists it reads, and moreExt the audio files they may name besides the library's.
var (
	listExt = map[string]bool{".m3u": true, ".m3u8": true, ".pls": true}
	moreExt = map[string]bool{".wma": true, ".mp2": true, ".mp1": true, ".mpa": true, ".ac3": true, ".mka": true, ".webm": true,
		".amr": true, ".wv": true, ".ape": true, ".mpc": true, ".m4b": true, ".aifc": true, ".caf": true, ".w64": true, ".bwf": true}
)

func isAudio(ext string) bool { ext = strings.ToLower(ext); return audioExt[ext] || moreExt[ext] }

// clean is a decoded sample: a broken file's infinite, huge and not-a-number ones would silence the encoders.
func clean(v float32) float32 {
	switch {
	case v != v:
		return 0
	case v > maxSample:
		if math.IsInf(float64(v), 0) {
			return 0
		}
		return maxSample
	case v < -maxSample:
		if math.IsInf(float64(v), 0) {
			return 0
		}
		return -maxSample
	}
	return v
}
