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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nodo/radioenc/engine"
	"nodo/radioenc/keep"
	"nodo/radioenc/playout"
	"nodo/radioenc/wg"
)

// Settings is what the booth keeps between runs.
type Settings struct {
	engine.Config
	Title     string `json:"title,omitempty"`     // «now playing» typed in the window
	TitleFile string `json:"titleFile,omitempty"` // or the file a playout program writes
	// TitleFixed keeps the typed title: neither the automation's songs, nor another station's, nor the file change it.
	TitleFixed bool `json:"titleFixed,omitempty"`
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
	// Remote is the phones' remote control, with its key.
	Remote *RemoteSettings `json:"remote,omitempty"`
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
	// song is what the automation plays ("" in a spot or a jingle), known also while the title is a fixed one.
	song string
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
	// ear is the announcer's own voice, straight from the microphone.
	ear *monitor
	// hearsAuto says the engine's input is the automation, whose microphone is then in the air.
	hearsAuto atomic.Bool
	// host is the computer of the booth's window; nil in the cloud booth.
	host Host
	// autoStop ends the library's scans, when another library takes its place.
	autoStop  context.CancelFunc
	restoring sync.Mutex
	// rem is the remote control, and voice what a phone says on the air.
	rem   *remote
	voice *voice
	upd   updater
	// cloud says it is reached with a browser, from anywhere (setCloud).
	cloud bool
	// loginMod and loginSize are the settings file's when its password was last read (login).
	loginMod  time.Time
	loginSize int64
}

// Open loads the settings at path (or starts empty) for an engine that encodes with ffmpeg.
func Open(path, ffmpeg, version string) (*Booth, error) {
	b := &Booth{path: path, ffmpeg: ffmpeg, version: version, rem: &remote{seen: map[string]time.Time{}}}
	err := keep.Read(path, func(raw []byte) error {
		b.set = Settings{}
		return json.Unmarshal(raw, &b.set)
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	b.onAir = b.set.OnAir
	ms := MonitorSettings{}
	if b.set.Monitor != nil {
		ms = *b.set.Monitor
	}
	ownMic := func() bool {
		p := b.player.Load()
		return p != nil && p.MicOn()
	}
	b.voice = newVoice(ownMic)
	b.ear = newMonitor(MonitorSettings{}, nil)
	b.mon = newMonitor(ms, func() bool { return ownMic() || b.voice.on() })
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
	b.startRemote()
	go b.watchUpdates(ctx)
}

// Close stops the engine and the tunnel.
func (b *Booth) Close() {
	b.rem.stop()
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
	b.ear.close()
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
	if title := b.titleNow(); title != "" {
		e.SetTitle(ctx, title)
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
	if b.eng == nil || b.set.TitleFile == "" || b.set.TitleFixed {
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

// setCloud says the booth is a cloud one, whose settings anybody signed in changes from far.
func (b *Booth) setCloud() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cloud = true
}

// check validates settings from outside, new or from a copy, and fills their defaults.
func (b *Booth) check(s *Settings) error {
	b.mu.Lock()
	cloud := b.cloud
	b.mu.Unlock()
	if f := s.TitleFile; cloud && f != "" && !strings.EqualFold(filepath.Ext(f), ".txt") {
		return errors.New("the title file of a cloud booth is a .txt") // its first line is shown to everybody
	}
	return s.Check()
}

// Apply checks new settings and saves them. A running engine takes them without stopping what did not change (an
// output that stays the same keeps its listeners); otherwise the engine starts with them. The login and on the
// air, the tunnel, the monitor and the window stay as they were.
func (b *Booth) Apply(s Settings) error {
	if err := b.check(&s); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s.TitleFixed = b.set.TitleFixed
	s.Login, s.OnAir, s.Tunnel, s.Monitor, s.Window, s.Remote = b.set.Login, b.set.OnAir, b.set.Tunnel, b.set.Monitor, b.set.Window, b.set.Remote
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
	if s.Login == b.set.Login { // the password command may have changed it while this runs
		b.readLogin()
		s.Login = b.set.Login
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return keep.Write(b.path, raw)
}

// SetOnAir puts the booth on the air or takes it off, and keeps that for the next start.
func (b *Booth) SetOnAir(on bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	if on && !slices.ContainsFunc(s.Outputs, func(o engine.Output) bool { return !o.Disabled }) {
		return ErrNoOutputs
	}
	s.OnAir = on
	err := b.save(s) // a full disk must not keep the booth on the air, or off it
	b.set = s
	b.onAir = on
	if b.eng != nil {
		b.eng.SetOnAir(on)
	}
	return err
}

// ErrNoOutputs: there is no server to send the sound to.
var ErrNoOutputs = errors.New("the booth has no output to go on the air with")

// titleNow is «now playing»: the song of the automation, or the typed title when it is fixed or there is no song. b.mu
// is held.
func (b *Booth) titleNow() string {
	if !b.set.TitleFixed && b.set.Input == AutoInput && b.song != "" {
		return b.song
	}
	return b.set.Title
}

// FixTitle makes the typed title stay whatever plays, or lets it follow the music again, at once.
func (b *Booth) FixTitle(title string, fixed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.Title, s.TitleFixed = title, fixed
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	if b.eng != nil {
		b.eng.SetTitle(b.ctx, b.titleNow())
	}
	b.watchTitle()
	return nil
}

// SetTitle changes «now playing» and keeps it. Unless it is fixed, the next song takes its place.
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
	Voice   VoiceStatus   `json:"voice"`
}

// State says how the booth is doing.
func (b *Booth) State() State {
	b.mu.Lock()
	e := b.eng
	// The automation's mix may pass full scale on purpose: the limiter takes it back, nothing distorts.
	mixed := b.set.Input == AutoInput && !b.set.Process.NoLimit
	st := State{Version: b.version, OnAir: b.onAir, Error: b.engErr}
	b.mu.Unlock()
	st.Voice, _ = b.voice.peek()
	if e != nil {
		st.Status = e.Status()
		st.Status.Input.Clip = st.Status.Input.Clip && !mixed
	}
	if st.Status.Outputs == nil {
		st.Status.Outputs = []engine.OutputStatus{} // a list even when the engine could not start
	}
	return st
}
