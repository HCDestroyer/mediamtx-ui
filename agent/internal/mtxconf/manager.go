package mtxconf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Timing defaults. MediaMTX's own limit is one second; the rest is margin for its 10 ms settle delay.
const (
	DefaultMinGap   = 1200 * time.Millisecond
	DefaultDebounce = 1500 * time.Millisecond
	DefaultMaxWait  = 8 * time.Second
)

// SetTiming changes how writes of the generated file are spaced. With debounce zero a change is written at once
// unless another was written less than minGap ago (tests use all zeros).
func (m *Manager) SetTiming(minGap, debounce, maxWait time.Duration) {
	m.mu.Lock()
	m.minGap, m.debounce, m.maxWait = minGap, debounce, maxWait
	m.mu.Unlock()
}

// SetMinGap is SetTiming with no debounce.
func (m *Manager) SetMinGap(d time.Duration) { m.SetTiming(d, 0, DefaultMaxWait) }

// writeOut replaces the generated file now, or schedules it. immediate skips the timing (start-up: MediaMTX reads
// the file right after). Caller holds m.mu.
func (m *Manager) writeOut(content []byte, immediate bool) error {
	now := time.Now()
	if immediate {
		return m.writeNowLocked(content)
	}
	if m.timer == nil && m.debounce == 0 && now.Sub(m.lastOut) >= m.minGap {
		return m.writeNowLocked(content)
	}
	if m.pending == nil {
		m.firstAt = now
	}
	m.pending, m.lastAt = content, now // a newer content replaces one that has not been written yet
	if m.timer == nil {
		m.timer = time.AfterFunc(m.nextDelayLocked(now), m.flushPending)
	}
	return nil
}

func (m *Manager) writeNowLocked(content []byte) error {
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.pending = nil
	if err := writeAtomic(m.paths.Out, content); err != nil {
		return err
	}
	m.lastOut = time.Now()
	return nil
}

// nextDelayLocked is how long to wait before looking at the pending content again: until the changes have been
// quiet for `debounce`, but never past `maxWait` since the first one, and never inside `minGap` of the last write.
func (m *Manager) nextDelayLocked(now time.Time) time.Duration {
	due := m.lastAt.Add(m.debounce)
	if limit := m.firstAt.Add(m.maxWait); due.After(limit) {
		due = limit
	}
	if floor := m.lastOut.Add(m.minGap); due.Before(floor) {
		due = floor
	}
	return max(due.Sub(now), 0)
}

func (m *Manager) flushPending() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.timer = nil
	if m.pending == nil {
		return
	}
	if d := m.nextDelayLocked(time.Now()); d > 5*time.Millisecond {
		m.timer = time.AfterFunc(d, m.flushPending) // more changes arrived meanwhile: keep waiting
		return
	}
	_ = m.writeNowLocked(m.pending)
}

// Flush writes any content still waiting for its turn (on shutdown, and in tests).
func (m *Manager) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil {
		_ = m.writeNowLocked(m.pending)
	}
}

// Validator checks a candidate configuration file; the real one runs `mediamtx --validate-conf`.
type Validator func(path string) error

// Paths of the three files.
type Paths struct {
	Base    string // the operator's mediamtx.yml; read only, may be empty
	Overlay string // the additional file, owned by the agent
	Out     string // the merged file MediaMTX is started with
}

// Manager keeps Out equal to Merge(Base, Overlay) and never leaves a bad file behind.
type Manager struct {
	paths    Paths
	validate Validator // nil: only the structural checks
	// available tells whether validate can really run right now (a binary may be installed later); nil means yes.
	available func() bool

	// Writes of the generated file are timed for two reasons, both learned from a real MediaMTX:
	//  - it ignores (and never retries) a change that comes less than a second after its previous reload (minGap);
	//  - every reload restarts each path whose settings differ from what is running, and that closes the
	//    publisher's connection. A panel operation such as the transcode wizard makes several changes in a row, and
	//    writing each intermediate state would restart the same path several times. So the file waits until the
	//    changes stop (debounce) and only the final state is written, which matches what already runs live.
	minGap   time.Duration
	debounce time.Duration
	maxWait  time.Duration
	lastOut  time.Time
	pending  []byte
	firstAt  time.Time // when the oldest unwritten change arrived
	lastAt   time.Time // when the newest one arrived
	timer    *time.Timer
	mu       sync.Mutex
}

// New creates the manager and its directory.
func New(p Paths, v Validator) (*Manager, error) {
	if p.Overlay == "" || p.Out == "" {
		return nil, errors.New("overlay and output paths are required")
	}
	for _, f := range []string{p.Overlay, p.Out} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			return nil, err
		}
	}
	return &Manager{paths: p, validate: v, minGap: DefaultMinGap, debounce: DefaultDebounce, maxWait: DefaultMaxWait}, nil
}

// SetAvailability tells the manager when its validator can actually run, for the panel to show the truth.
func (m *Manager) SetAvailability(fn func() bool) { m.available = fn }

// Seed writes the initial additional file on a fresh install: only when there is none and the operator has
// no mediamtx.yml of their own, so nothing existing is ever replaced.
func (m *Manager) Seed(text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := os.Stat(m.paths.Overlay); err == nil {
		return nil
	}
	if m.paths.Base != "" {
		if _, err := os.Stat(m.paths.Base); err == nil {
			return nil
		}
	}
	return writeAtomic(m.paths.Overlay, []byte(text))
}

// MediaMTXValidator runs `<bin> --validate-conf <file>` and returns MediaMTX's own message on failure.
func MediaMTXValidator(bin string) Validator {
	return func(path string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "--validate-conf", path).CombinedOutput()
		if err == nil {
			return nil
		}
		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndex(msg, "ERR: "); i >= 0 {
			msg = strings.TrimSpace(msg[i+5:])
		}
		if msg == "" {
			msg = err.Error()
		}
		return &InvalidError{Message: msg}
	}
}

// InvalidError reports a configuration rejected by validation; nothing was changed.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

func readOptional(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// OutPath is the generated file MediaMTX must be started with.
func (m *Manager) OutPath() string { return m.paths.Out }

// State describes the files for the panel.
type State struct {
	BasePath  string `json:"basePath"`
	BaseFound bool   `json:"baseFound"`
	OutPath   string `json:"outPath"`
	OutFound  bool   `json:"outFound"`
	Overlay   string `json:"overlay"`
	Validator bool   `json:"validator"`
	CanUndo   bool   `json:"canUndo"`
}

// State reads the current files.
func (m *Manager) State() (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	overlay, err := readOptional(m.paths.Overlay)
	if err != nil {
		return State{}, err
	}
	_, baseErr := os.Stat(m.paths.Base)
	_, outErr := os.Stat(m.paths.Out)
	_, undoErr := os.Stat(m.paths.Overlay + ".prev")
	return State{
		BasePath: m.paths.Base, BaseFound: m.paths.Base != "" && baseErr == nil,
		OutPath: m.paths.Out, OutFound: outErr == nil,
		Overlay: string(overlay), Validator: m.validate != nil && (m.available == nil || m.available()), CanUndo: undoErr == nil,
	}, nil
}

// Preview merges and validates a candidate overlay without changing anything. The merged text has
// secret values masked.
func (m *Manager) Preview(overlay string) (merged string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := m.build([]byte(overlay))
	return string(Mask(data)), err
}

// build merges and validates the result, without touching Out.
func (m *Manager) build(overlay []byte) ([]byte, error) {
	if err := CheckOverlay(overlay); err != nil {
		return nil, &InvalidError{Message: err.Error()}
	}
	base, err := readOptional(m.paths.Base)
	if err != nil {
		return nil, err
	}
	merged, err := Merge(base, overlay)
	if err != nil {
		return nil, &InvalidError{Message: err.Error()}
	}
	if m.validate != nil {
		tmp, err := os.CreateTemp(filepath.Dir(m.paths.Out), ".candidate-*.yml")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.Write(merged); err != nil {
			tmp.Close()
			return nil, err
		}
		tmp.Close()
		if err := m.validate(tmp.Name()); err != nil {
			return nil, err
		}
	}
	return merged, nil
}

// Apply validates the overlay and, only if it is valid, replaces Out (MediaMTX hot-reloads it) and
// stores the overlay. The previous overlay and output are kept so Undo can return to them.
func (m *Manager) Apply(overlay string) error { return m.apply(overlay, false) }

func (m *Manager) apply(overlay string, immediate bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	merged, err := m.build([]byte(overlay))
	if err != nil {
		return err
	}
	// Keep one step of history, but only when the overlay really changes: regenerating at start-up
	// or after editing mediamtx.yml must not erase what Undo can return to.
	if prev, err := readOptional(m.paths.Overlay); err == nil && prev != nil && string(prev) != overlay {
		_ = writeAtomic(m.paths.Overlay+".prev", prev)
		if out, err := readOptional(m.paths.Out); err == nil && out != nil {
			_ = writeAtomic(m.paths.Out+".prev", out)
		}
	}
	if err := m.writeOut(merged, immediate); err != nil {
		return err
	}
	return writeAtomic(m.paths.Overlay, []byte(overlay))
}

// Regenerate rebuilds Out from the current base and overlay (after the operator edited mediamtx.yml, and
// at start-up). It validates first and leaves the existing Out untouched when the result is invalid.
func (m *Manager) Regenerate() error {
	m.mu.Lock()
	overlay, err := readOptional(m.paths.Overlay)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	return m.apply(string(overlay), true) // start-up and base changes: MediaMTX reads the file next, so no waiting
}

// Undo restores the previous overlay and output.
func (m *Manager) Undo() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev, err := os.ReadFile(m.paths.Overlay + ".prev")
	if err != nil {
		return errors.New("there is nothing to undo")
	}
	merged, err := m.build(prev)
	if err != nil {
		return fmt.Errorf("the previous configuration is no longer valid: %w", err)
	}
	if err := m.writeOut(merged, false); err != nil {
		return err
	}
	if err := writeAtomic(m.paths.Overlay, prev); err != nil {
		return err
	}
	return os.Remove(m.paths.Overlay + ".prev")
}
