package service

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
	"weak"

	"nodo/agent/internal/slate"
	"nodo/agent/internal/ts"
)

// The waiting screen is a hidden last input of a service. It plays a looping clip built once by FFmpeg (see package
// slate) and is chosen only when every real input has been down for the configured time; the stabilizer maps its
// streams onto the service's own PIDs like any other backup, so the outputs keep their structure. It never counts as a
// source: it is absent from the inputs list, the connection views and the quality check.

const (
	// slateRetry is how long the source waits after a failed build before asking again (the store also remembers
	// failures, so this only spaces out the status updates).
	slateRetry = 20 * time.Second
	// slateReturnMin and slateReturnMax bound how long a real input must have been steady before the slate leaves.
	slateReturnMin = 3 * time.Second
	slateReturnMax = 10 * time.Second
	// slateFresh is how recent the clip's last data must be for the slate to count as ready.
	slateFresh = 5 * time.Second
)

// SlateFeed gives a service its waiting screen: the store that builds the clips and the settings to start with.
type SlateFeed struct {
	Store *slate.Store
	// Spec is the slate the service starts with; nil while it has none (it can be set later).
	Spec *slate.Spec
}

// SlateStatus is the waiting screen of a running service. It is absent when the service has none configured.
type SlateStatus struct {
	// Ready is true once the clip exists and is playing.
	Ready bool `json:"ready"`
	// Active is true while the waiting screen is what the outputs carry.
	Active bool `json:"active"`
	// Since is when it became active (Unix seconds), 0 when it is not.
	Since int64 `json:"since,omitempty"`
	// Reason says why it became active.
	Reason   string `json:"reason,omitempty"`
	AfterSec int    `json:"afterSec"`
	// Note explains a degraded card; Error says why it could not be built.
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`
}

// slateSource plays the clip of the current spec in a loop at its own rate. It builds the clip when it starts (off the
// streaming loop: FFmpeg runs in its own process) and again when the spec changes.
type slateSource struct {
	store  *slate.Store
	change chan struct{}

	mu   sync.Mutex
	spec *slate.Spec
	note string
	err  string
}

func newSlateSource(store *slate.Store, spec *slate.Spec) *slateSource {
	return &slateSource{store: store, spec: spec, change: make(chan struct{}, 1)}
}

// SetSpec replaces what is played; nil stops it.
func (s *slateSource) SetSpec(sp *slate.Spec) {
	s.mu.Lock()
	s.spec = sp
	if sp == nil {
		s.note, s.err = "", ""
	}
	s.mu.Unlock()
	select {
	case s.change <- struct{}{}:
	default:
	}
}

func (s *slateSource) current() *slate.Spec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spec
}

func (s *slateSource) report() (note, err string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.note, s.err
}

func (s *slateSource) setReport(note, err string) {
	s.mu.Lock()
	s.note, s.err = note, err
	s.mu.Unlock()
}

// Run implements media.Input: it idles while there is no spec and never returns an error (a failed build is retried
// later and shown in the status), so the runtime's restart loop is not involved.
func (s *slateSource) Run(ctx context.Context, emit func([]byte)) error {
	for ctx.Err() == nil {
		sp := s.current()
		if sp == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-s.change:
			}
			continue
		}
		res, err := s.store.Ensure(ctx, *sp)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			s.setReport("", redactURL(err.Error()))
			select {
			case <-ctx.Done():
				return nil
			case <-s.change:
			case <-time.After(slateRetry):
			}
			continue
		}
		c, err := loadClip(res.Path)
		if err != nil {
			s.setReport("", fmt.Sprintf("the waiting screen clip is unusable: %v", err))
			select {
			case <-ctx.Done():
				return nil
			case <-s.change:
			case <-time.After(slateRetry):
			}
			continue
		}
		s.setReport(res.Note, "")
		s.play(ctx, sp, c, emit)
	}
	return nil
}

// clip is a prepared clip, read-only once loaded: every service playing the same file shares one copy (a video clip
// is megabytes, and a default waiting screen may be followed by every channel).
type clip struct {
	data []byte
	kbps float64 // the rate it plays at
}

var clips = struct {
	sync.Mutex
	m map[string]weak.Pointer[clip]
}{m: map[string]weak.Pointer[clip]{}}

// loadClip returns the prepared clip of a file, shared while any service holds it. A clip file never changes once
// built (its name is the hash of what it shows), so the path identifies it.
func loadClip(path string) (*clip, error) {
	clips.Lock()
	defer clips.Unlock()
	if c := clips.m[path].Value(); c != nil {
		return c, nil
	}
	for k, w := range clips.m {
		if w.Value() == nil {
			delete(clips.m, k)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	kbps, err := prepareClip(data)
	if err != nil {
		return nil, err
	}
	c := &clip{data: data, kbps: kbps}
	clips.m[path] = weak.Make(c)
	return c, nil
}

// prepareClip checks the clip, marks the discontinuity of its clock where the loop restarts (so a decoder follows the
// jump instead of stalling on it) and returns the rate it plays at, measured between its first and last clock
// reference: the clip of a video is as long as the video, not slate.Duration. It changes data in place.
func prepareClip(data []byte) (float64, error) {
	if len(data) < ts.PacketSize*50 || len(data)%ts.PacketSize != 0 || data[0] != ts.SyncByte {
		return 0, fmt.Errorf("not a transport stream")
	}
	first, last := -1, -1
	var pcrFirst, pcrLast uint64
	var pcrPID uint16
	for off := 0; off+ts.PacketSize <= len(data); off += ts.PacketSize {
		p := data[off : off+ts.PacketSize]
		if p[0] != ts.SyncByte {
			return 0, fmt.Errorf("lost sync at packet %d", off/ts.PacketSize)
		}
		v, ok := ts.PCR(p)
		if !ok {
			continue
		}
		if first < 0 {
			ts.SetDiscontinuity(p)
			first, pcrFirst, pcrPID = off/ts.PacketSize, v, ts.PID(p)
		} else if ts.PID(p) == pcrPID {
			last, pcrLast = off/ts.PacketSize, v
		}
	}
	if first < 0 {
		return 0, fmt.Errorf("the clip has no clock")
	}
	fallback := float64(len(data)) * 8 / slate.Duration.Seconds() / 1000
	if last <= first {
		return fallback, nil
	}
	secs := ts.PCRStep(pcrFirst, pcrLast)
	if secs <= 0 {
		return fallback, nil
	}
	return float64((last-first)*ts.PacketSize) * 8 / secs / 1000, nil
}

// play loops the clip at the rate it was encoded at until the spec changes or the context ends.
func (s *slateSource) play(ctx context.Context, sp *slate.Spec, c *clip, emit func([]byte)) {
	const batch = 7 * ts.PacketSize
	// c itself (not only its bytes) is held while playing, so other services keep finding it in the shared cache.
	interval := time.Duration(float64(batch*8) / (c.kbps * 1000) * float64(time.Second))
	next := time.Now()
	for {
		for off := 0; off < len(c.data); off += batch {
			end := min(off+batch, len(c.data))
			emit(c.data[off:end])
			next = next.Add(interval)
			if late := time.Since(next); late > time.Second {
				next = time.Now() // the process was paused: do not burst to catch up
			}
			select {
			case <-ctx.Done():
				return
			case <-s.change:
				if cur := s.current(); cur == nil || cur.Key() != sp.Key() {
					return
				}
			case <-time.After(time.Until(next)):
			}
		}
	}
}
