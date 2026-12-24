// Package booth is the booth app behind its window: the saved settings, the engine they run, and the local API the
// window (or, in the cloud booth, the browser) drives.
package booth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"nodo/radioenc/engine"
	"nodo/radioenc/playout"
	"nodo/radioenc/wg"
)

// Settings is what the booth keeps between runs.
type Settings struct {
	engine.Config
	Title     string `json:"title,omitempty"`     // «now playing» typed in the window
	TitleFile string `json:"titleFile,omitempty"` // or the file a playout program writes
	// OnAir is kept so the booth goes back on the air by itself after a restart (a power cut, an update): the
	// station stays on line.
	OnAir bool `json:"onAir,omitempty"`
	// Login is the cloud booth's password (PBKDF2), unused by the window.
	Login *Login `json:"login,omitempty"`
	// Tunnel is the booth's WireGuard link to its Nodo server, with its private key.
	Tunnel *wg.State `json:"tunnel,omitempty"`
	// Monitor is the air on the booth's speakers.
	Monitor *MonitorSettings `json:"monitor,omitempty"`
	// Window is how the booth's window behaves on this computer.
	Window *WindowSettings `json:"window,omitempty"`
}

// Booth runs the engine for the saved settings and changes them.
type Booth struct {
	path, ffmpeg, version string

	mu     sync.Mutex
	set    Settings
	eng    *engine.Engine
	onAir  bool
	ctx    context.Context
	stop   context.CancelFunc
	engErr string // why the engine could not start (no FFmpeg, bad settings)
	// titleStop ends the watch on the title file.
	titleStop context.CancelFunc
	// link is the running tunnel; tunErr why it could not start.
	link   *wg.Link
	tunErr string
	// lib and auto are the automation: the library and its player, the input "auto".
	lib  *playout.Library
	auto *playout.Player
	// player is auto for the engine's input, read without b.mu (Close holds it while the engine stops).
	player atomic.Pointer[playout.Player]
	// mon is the monitor, fed with the engine's air.
	mon *monitor
	// host is the computer of the booth's window; nil in the cloud booth.
	host Host
	// autoStop ends the library's scans, when another library takes its place.
	autoStop  context.CancelFunc
	restoring sync.Mutex
	upd       updater
}

// Open loads the settings at path (or starts empty) for an engine that encodes with ffmpeg.
func Open(path, ffmpeg, version string) (*Booth, error) {
	b := &Booth{path: path, ffmpeg: ffmpeg, version: version}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &b.set); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		b.onAir = b.set.OnAir
	}
	ms := MonitorSettings{}
	if b.set.Monitor != nil {
		ms = *b.set.Monitor
	}
	b.mon = newMonitor(ms, func() bool {
		p := b.player.Load()
		return p != nil && p.MicOn()
	})
	return b, nil
}

// Start runs the engine until ctx ends.
func (b *Booth) Start(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ctx = ctx
	b.startTunnel()
	b.startAuto()
	b.restart()
	go b.watchUpdates(ctx)
}

// Close stops the engine and the tunnel.
func (b *Booth) Close() {
	b.mu.Lock()
	auto := b.auto
	defer func() {
		l := b.takeLink()
		b.mu.Unlock()
		if auto != nil { // without the lock: its loop asks the booth whether it is on the air
			auto.Close()
		}
		if l != nil {
			l.Close()
		}
	}()
	if b.titleStop != nil {
		b.titleStop()
	}
	if b.stop != nil {
		b.stop()
	}
	if b.eng != nil {
		b.eng.Stop()
		b.eng = nil
	}
	b.mon.close()
}

// restart starts an engine for the current settings, keeping on air and the title. b.mu is held.
func (b *Booth) restart() {
	if b.stop != nil {
		b.stop()
	}
	if b.eng != nil {
		b.eng.Stop()
		b.eng = nil
	}
	e, err := engine.New(b.set.Config, b.ffmpeg, b.version)
	if err != nil {
		b.engErr = err.Error()
		return
	}
	b.engErr = ""
	e.SetOpen(b.openInput)
	e.SetTap(b.mon.feed)
	ctx, cancel := context.WithCancel(b.ctx)
	b.eng, b.stop = e, cancel
	e.Start(ctx)
	if b.set.Title != "" {
		e.SetTitle(ctx, b.set.Title)
	}
	b.watchTitle()
	e.SetOnAir(b.onAir)
}

// watchTitle follows the title file of the settings, if there is one. b.mu is held.
func (b *Booth) watchTitle() {
	if b.titleStop != nil {
		b.titleStop()
		b.titleStop = nil
	}
	if b.eng == nil || b.set.TitleFile == "" {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.titleStop = cancel
	go b.eng.WatchTitleFile(ctx, b.set.TitleFile)
}

// Settings is a copy of the settings.
func (b *Booth) Settings() Settings {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.Outputs = append([]engine.Output(nil), s.Outputs...)
	return s
}

// Apply checks new settings and saves them. A running engine takes them without stopping what did not change (an
// output that stays the same keeps its listeners); otherwise the engine starts with them. The login and on the
// air, the tunnel, the monitor and the window stay as they were.
func (b *Booth) Apply(s Settings) error {
	if err := s.Check(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s.Login, s.OnAir, s.Tunnel, s.Monitor, s.Window = b.set.Login, b.set.OnAir, b.set.Tunnel, b.set.Monitor, b.set.Window
	if err := b.save(s); err != nil {
		return err
	}
	oldFile := b.set.TitleFile
	b.set = s
	if b.eng == nil {
		b.restart()
		return nil
	}
	if err := b.eng.Reconfigure(s.Config); err != nil {
		return err
	}
	if s.TitleFile != oldFile {
		b.watchTitle()
	}
	return nil
}

// save writes the settings, readable only by this user: they hold the stations' passwords.
func (b *Booth) save(s Settings) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return err
	}
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.path)
}

// SetOnAir puts the booth on the air or takes it off, and keeps that for the next start.
func (b *Booth) SetOnAir(on bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.OnAir = on
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	b.onAir = on
	if b.eng != nil {
		b.eng.SetOnAir(on)
	}
	return nil
}

// SetTitle changes «now playing» and keeps it.
func (b *Booth) SetTitle(title string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.Title = title
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	if b.eng != nil {
		b.eng.SetTitle(b.ctx, title)
	}
	return nil
}

// State is what the window shows: the engine's status, or why there is none.
type State struct {
	Version string        `json:"version"`
	OnAir   bool          `json:"onAir"`
	Error   string        `json:"error,omitempty"`
	Status  engine.Status `json:"status"`
}

// State says how the booth is doing.
func (b *Booth) State() State {
	b.mu.Lock()
	e := b.eng
	// The automation's mix may pass full scale on purpose: the limiter takes it back, nothing distorts.
	mixed := b.set.Input == AutoInput && !b.set.Process.NoLimit
	st := State{Version: b.version, OnAir: b.onAir, Error: b.engErr}
	b.mu.Unlock()
	if e != nil {
		st.Status = e.Status()
		st.Status.Input.Clip = st.Status.Input.Clip && !mixed
	}
	if st.Status.Outputs == nil {
		st.Status.Outputs = []engine.OutputStatus{} // a list even when the engine could not start
	}
	return st
}
