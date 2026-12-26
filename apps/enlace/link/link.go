package link

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"nodo/agent/uplink"
	"nodo/enlace/gear"
)

// App is the program without its window.
type App struct {
	path, version string
	ifaces        func() ([]uplink.Iface, error)

	mu     sync.Mutex
	set    Settings
	ctx    context.Context
	sender *uplink.Sender
	stop   func()
	err    error
	obs    OBSState
	looked time.Time // at OBS
	gear   gear.Gear
	broken []string // encoders that did not open

	measuring  bool
	measureErr error

	obsLock sync.Mutex // one thing at a time with OBS; it goes before mu
	view    obsView
}

// ErrNoAddress: nothing says where to send yet.
var ErrNoAddress = errors.New("there is no address to send to")

// Open reads the settings of path.
func Open(path, version string) (*App, error) {
	s, err := load(path)
	if err != nil {
		return nil, err
	}
	return &App{path: path, version: version, set: s, ifaces: uplink.Interfaces, gear: gear.Read()}, nil
}

// Start brings back what was working, and watches the networks and OBS until ctx ends.
func (a *App) Start(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	on := a.set.On
	a.mu.Unlock()
	if on {
		_ = a.Connect()
	}
	go a.every(ctx, 2*time.Second, a.refresh)
	go a.every(ctx, time.Second, a.pollOBS)
	go a.every(ctx, lookEvery, func() { a.lookAfter(time.Now()) })
}

func (a *App) every(ctx context.Context, d time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		f()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// use says how an interface takes part: what the user chose, or what is usual for one like it.
func (s Settings) use(i uplink.Iface) string {
	if u, ok := s.Uses[i.ID]; ok {
		return u
	}
	if i.Virtual || !i.Gateway {
		return uplink.UseOff
	}
	return uplink.UseNormal
}

func (s Settings) paths(all []uplink.Iface) []uplink.Path {
	var out []uplink.Path
	for _, i := range all {
		out = append(out, i.Path(s.use(i)))
	}
	return out
}

// refresh gives the sender the networks there are now: a phone may have been plugged in.
func (a *App) refresh() {
	all, err := a.ifaces()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil && a.sender != nil {
		a.sender.SetPaths(a.set.paths(all))
	}
}

// Connect opens the port for the program and the links to the server.
func (a *App) Connect() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = a.connect()
	if a.err != nil {
		return a.err
	}
	return a.keep(true)
}

func (a *App) connect() error {
	if a.sender != nil {
		return nil
	}
	if a.set.Address == "" {
		return ErrNoAddress
	}
	t, err := ParseAddress(a.set.Address)
	if err != nil {
		return err
	}
	host := "127.0.0.1"
	if a.set.Network {
		host = "0.0.0.0"
	}
	s, err := uplink.Listen(uplink.Config{Server: t.Server, Listen: net.JoinHostPort(host, strconv.Itoa(a.set.Port)), Mirror: a.set.Mirror, Latency: time.Duration(t.Latency) * time.Millisecond})
	if err != nil {
		return err
	}
	if all, err := a.ifaces(); err == nil {
		s.SetPaths(a.set.paths(all))
	}
	ctx, cancel := context.WithCancel(a.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := s.Run(ctx)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.sender == s && ctx.Err() == nil {
			a.sender, a.stop, a.err = nil, nil, err
		}
	}()
	a.sender, a.stop = s, func() { cancel(); <-done }
	return nil
}

// Disconnect stops sending.
func (a *App) Disconnect() error {
	a.halt()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = nil
	return a.keep(false)
}

func (a *App) halt() {
	a.mu.Lock()
	stop := a.stop
	a.sender, a.stop = nil, nil
	a.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (a *App) keep(on bool) error {
	if a.set.On == on {
		return nil
	}
	a.set.On = on
	return save(a.path, a.set)
}

// Close stops, without forgetting that it was working.
func (a *App) Close() { a.halt() }

// Live says whether a program is sending through here now.
func (a *App) Live() bool {
	a.mu.Lock()
	s := a.sender
	a.mu.Unlock()
	return s != nil && s.Status().Source
}

// Apply changes the settings. The links in use go on when only their part changes; the rest opens the sender again.
func (a *App) Apply(next Settings) error {
	if err := next.check(); err != nil {
		return err
	}
	a.mu.Lock()
	old := a.set
	next.On, next.Memory = old.On, old.Memory
	if next.Want != old.Want {
		next.Most = 0 // another try
	}
	if err := save(a.path, next); err != nil {
		a.mu.Unlock()
		return err
	}
	a.set = next
	running := a.sender != nil
	a.mu.Unlock()
	if running && (old.Address != next.Address || old.Port != next.Port || old.Network != next.Network || old.Mirror != next.Mirror) {
		a.halt()
		if err := a.Connect(); err != nil {
			return err
		}
	}
	a.refresh()
	return nil
}

// IfaceView is a network of this computer for the page.
type IfaceView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	IP      string `json:"ip"`
	Use     string `json:"use"`
	Virtual bool   `json:"virtual"`
	Gateway bool   `json:"gateway"`
}

// Source is what the program that makes the stream has to be told.
type Source struct {
	URL        string `json:"url"`
	Port       int    `json:"port"`
	LAN        string `json:"lan,omitempty"` // the address for another device of the network
	StreamID   string `json:"streamid"`
	Passphrase string `json:"passphrase"`
	Latency    int    `json:"latency"`
	Server     string `json:"server"`
}

// State is all the page shows.
type State struct {
	Version  string         `json:"version"`
	Settings Settings       `json:"settings"`
	HasPass  bool           `json:"hasObsPassword"`
	Networks []IfaceView    `json:"networks"`
	Running  bool           `json:"running"`
	Error    string         `json:"error,omitempty"`
	Status   *uplink.Status `json:"status,omitempty"`
	Source   *Source        `json:"source,omitempty"`
	OBS      OBSState       `json:"obs"`
	Gear     gear.Gear      `json:"gear"`
	// Plan is the stream this computer and its links manage; Settings.Using is the one OBS has.
	Plan gear.Plan `json:"plan"`
	// Short: the links do not give enough for what the program sends now.
	Short     bool   `json:"short"`
	Measuring bool   `json:"measuring"`
	Unmeasure string `json:"measureError,omitempty"`
	CanHEVC   bool   `json:"canHevc"`
}

// State tells how everything is.
func (a *App) State() State {
	all, _ := a.ifaces()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := State{Version: a.version, Settings: a.set, HasPass: a.set.OBSPass != "", Running: a.sender != nil, OBS: a.obs, Networks: []IfaceView{},
		Gear: a.gear, Plan: a.plan(a.likely()), Measuring: a.measuring, CanHEVC: a.gear.Encoders(true)[0].HEVC}
	st.Settings.OBSPass = "" // it does not leave the program
	for _, i := range all {
		st.Networks = append(st.Networks, IfaceView{ID: i.ID, Name: i.Name, Kind: i.Kind, IP: i.IP.String(), Use: a.set.use(i), Virtual: i.Virtual, Gateway: i.Gateway})
	}
	if a.err != nil {
		st.Error = a.err.Error()
	}
	if a.measureErr != nil {
		st.Unmeasure = a.measureErr.Error()
	}
	if a.sender != nil {
		s := a.sender.Status()
		st.Status, st.Short = &s, s.Source && s.BehindMs > 2*a.set.patience()
	}
	if t, err := ParseAddress(a.set.Address); err == nil {
		st.Source = &Source{URL: SourceURL(t, a.set.Port), Port: a.set.Port, StreamID: t.StreamID, Passphrase: t.Passphrase, Latency: t.Latency, Server: t.Server}
		if a.set.Network {
			for _, i := range all {
				if !i.Virtual && i.IP.IsPrivate() {
					st.Source.LAN = i.IP.String()
					break
				}
			}
		}
	}
	return st
}
