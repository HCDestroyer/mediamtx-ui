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
	"strconv"
	"strings"

	"nodo/agent/uplink"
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

// save writes the file whole or not at all.
func save(path string, s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
