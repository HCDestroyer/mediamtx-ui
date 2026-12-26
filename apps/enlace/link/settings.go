// Package link is Nodo Enlace: it takes the stream of a program on this computer (OBS, vMix or any other that sends
// SRT) and sends it to a Nodo by all the networks the computer has.
package link

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"nodo/agent/uplink"
	"nodo/enlace/gear"
)

// Settings are what the user chose. The file holds the reception's key and OBS's password: only the user can read it.
type Settings struct {
	// Address is the one «Recibir» of the Nodo gives: srtla://host:port?streamid=…&passphrase=…&latency=….
	Address string `json:"address"`
	// Uses says how each interface takes part ("", "reserve", "off"); one that is not here is used, unless it belongs to a
	// virtual machine or a VPN, or has no way out.
	Uses   map[string]string `json:"uses,omitempty"`
	Mirror bool              `json:"mirror,omitempty"`
	Port   int               `json:"port"` // where the program sends to
	// Network lets other devices of the local network (a phone with an SRT app) send too.
	Network bool   `json:"network,omitempty"`
	On      bool   `json:"on,omitempty"` // it was working when it closed
	OBS     bool   `json:"obs,omitempty"`
	OBSHost string `json:"obsHost,omitempty"`
	OBSPass string `json:"obsPassword,omitempty"`
	// Want is what the picture is for (gear.Want…). HEVC: use it when the card can. Fixed: the quality does not follow the
	// links.
	Want  string `json:"want,omitempty"`
	HEVC  bool   `json:"hevc,omitempty"`
	Fixed bool   `json:"fixed,omitempty"`
	Memory
}

// Memory is what the program finds out by itself; the page cannot change it.
type Memory struct {
	Measured   []uplink.Capacity `json:"measured,omitempty"`
	MeasuredAt int64             `json:"measuredAt,omitempty"` // unix seconds
	Canvas     *Canvas           `json:"canvas,omitempty"`     // of the user's profile in OBS
	// UserProfile is the one to go back to, and UserAudio its sound settings when ours was made.
	UserProfile string     `json:"userProfile,omitempty"`
	UserAudio   string     `json:"userAudio,omitempty"`
	Using       *gear.Plan `json:"using,omitempty"` // what OBS was given
	Exact       bool       `json:"exact,omitempty"` // with the encoder's own settings, not only the simple ones
	Most        int        `json:"most,omitempty"`  // pixels a second this computer turned out to manage
}

// Canvas is the picture the scenes are made on.
type Canvas struct {
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Rate   gear.Rate `json:"rate"`
}

// total is what the measured links in use give together; with a copy of everything by each, what the slowest gives.
func (s Settings) total() float64 {
	sum, least := 0.0, 0.0
	for _, c := range s.Measured {
		if s.Uses[c.ID] != uplink.UseNormal || c.Mbps == 0 {
			continue
		}
		sum += c.Mbps
		if least == 0 || c.Mbps < least {
			least = c.Mbps
		}
	}
	if s.Mirror {
		return least
	}
	return sum
}

const (
	defaultPort    = 9710
	defaultOBS     = "127.0.0.1:4455"
	defaultLatency = 2000
)

// Target is what an address says.
type Target struct {
	Server     string `json:"server"` // host:port
	StreamID   string `json:"streamid"`
	Passphrase string `json:"passphrase"`
	Latency    int    `json:"latency"` // ms
}

// Errors the page has words for.
var (
	ErrAddress = errors.New("the address is not one of a reception")
	ErrPort    = errors.New("the port must be between 1024 and 65535")
	ErrUse     = errors.New("unknown use of a link")
	ErrWant    = errors.New("unknown kind of quality")
)

// ParseAddress reads the address of a reception.
func ParseAddress(s string) (Target, error) {
	var t Target
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "srtla" || u.Hostname() == "" {
		return t, ErrAddress
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil || p < 1 || p > 65535 {
		return t, ErrAddress
	}
	q := u.Query()
	t = Target{Server: net.JoinHostPort(u.Hostname(), u.Port()), StreamID: q.Get("streamid"), Passphrase: q.Get("passphrase"), Latency: defaultLatency}
	if v := q.Get("latency"); v != "" {
		if t.Latency, err = strconv.Atoi(v); err != nil || t.Latency < 20 || t.Latency > 30000 {
			return t, ErrAddress
		}
	}
	return t, nil
}

func (s Settings) check() error {
	if s.Address != "" {
		if _, err := ParseAddress(s.Address); err != nil {
			return err
		}
	}
	if s.Port < 1024 || s.Port > 65535 {
		return ErrPort
	}
	for _, u := range s.Uses {
		if u != uplink.UseNormal && u != uplink.UseReserve && u != uplink.UseOff {
			return ErrUse
		}
	}
	if !slices.Contains(gear.Wants, s.Want) {
		return ErrWant
	}
	return nil
}

// SourceURL is what a program that takes an SRT address (OBS, PRISM, FFmpeg) sends to. FFmpeg's latency goes in
// microseconds.
func SourceURL(t Target, port int) string {
	q := url.Values{"mode": {"caller"}, "latency": {strconv.Itoa(t.Latency * 1000)}, "pkt_size": {"1316"}}
	if t.StreamID != "" {
		q.Set("streamid", t.StreamID)
	}
	if t.Passphrase != "" {
		q.Set("passphrase", t.Passphrase)
	}
	return "srt://127.0.0.1:" + strconv.Itoa(port) + "?" + q.Encode()
}

func load(path string) (Settings, error) {
	s := Settings{Port: defaultPort, OBSHost: defaultOBS}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	return s, s.check()
}

func save(path string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeWhole(path, b)
}

// writeWhole writes a file whole or not at all, and only the user can read it.
func writeWhole(path string, b []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
