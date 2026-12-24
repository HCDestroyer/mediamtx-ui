package iptv

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/module"
)

// The API the Nodo app speaks, under /nodo/v1 on the subscribers' listener. Everything after registration goes with
// the device's token (Authorization: Bearer, or in the path of a stream so players can follow HLS links).

const deviceAPI = "/nodo/v1"

// deviceLimits are the module's brakes on the device API.
type deviceLimits struct {
	// registrations slows down a script registering devices from one address; a hotel behind one address gets
	// plenty before the first wait.
	registrations *auth.Limiter
	// logins locks the user-and-password shortcut of a device for 5 minutes after 5 wrong tries.
	logins *auth.Limiter
}

func newDeviceLimits() deviceLimits {
	return deviceLimits{registrations: auth.NewLimiter(60, time.Second, time.Minute), logins: auth.NewLimiter(4, 5*time.Minute, 5*time.Minute)}
}

func (m *Module) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+deviceAPI+"/sitio", m.siteDescriptor)
	mux.HandleFunc("GET "+deviceAPI+"/servidores", m.otherServers)
	mux.HandleFunc("GET "+deviceAPI+"/servidores/{id}/logo", func(w http.ResponseWriter, r *http.Request) { serveRelayLogo(m, w, r) })
	mux.HandleFunc("GET "+deviceAPI+"/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(deviceOpenAPI)
	})
	mux.HandleFunc("POST "+deviceAPI+"/equipos", m.registerDevice)
	mux.HandleFunc("GET "+deviceAPI+"/equipo", m.deviceStatus)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/acceso", m.deviceLogin)
	mux.HandleFunc("DELETE "+deviceAPI+"/equipo/acceso", m.deviceLogout)
	mux.HandleFunc("GET "+deviceAPI+"/prueba", m.netProbe)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/red", m.netReport)
	mux.HandleFunc("GET "+deviceAPI+"/equipo/cuenta", m.deviceAccount)
	mux.HandleFunc("POST "+deviceAPI+"/equipo/multicast", m.multicastLease)
	mux.HandleFunc("DELETE "+deviceAPI+"/equipo/multicast", m.multicastRelease)
	mux.HandleFunc("POST "+deviceAPI+"/emparejar", m.pairByCode)
	mux.HandleFunc("GET "+deviceAPI+"/canales", m.deviceChannels)
	mux.HandleFunc("GET "+deviceAPI+"/guia", m.deviceGuide)
	mux.HandleFunc("GET "+deviceAPI+"/guia/{key}", m.deviceChannelGuide)
	mux.HandleFunc("GET "+deviceAPI+"/live/{token}/{file}", m.deviceLive)
	mux.HandleFunc("GET "+deviceAPI+"/live/{token}/{id}/{seg}", m.deviceSegment)
	mux.HandleFunc("GET "+deviceAPI+"/foto/{token}/{file}", m.deviceThumb)
	mux.HandleFunc("GET "+deviceAPI+"/mensajes", m.deviceMessages)
	mux.HandleFunc("GET "+deviceAPI+"/radios", m.deviceRadios)
	mux.HandleFunc("GET "+deviceAPI+"/radios/now", m.deviceRadiosNow)
	mux.HandleFunc("GET "+deviceAPI+"/radio/{token}/{id}", m.deviceRadioStream)
	mux.HandleFunc("GET "+deviceAPI+"/eventos", m.deviceEvents)
	mux.HandleFunc("GET "+deviceAPI+"/imagenes/{hash}", m.deviceMessageImage)
	mux.HandleFunc("GET "+logoPrefix+"{hash}", m.serveLogo)
	mux.HandleFunc("GET "+deviceAPI+"/app.apk", m.deviceApp)
	mux.HandleFunc("POST "+deviceAPI+"/mensajes/{id}/{accion}", m.deviceMessageSeen)
}

// ---- the site key ----

// keyFile holds the Ed25519 key the site descriptor is signed with. Every node of the operator should carry the same
// key (imported from the panel), whose public half is built into the app; a node without one makes its own.
const keyFile = "iptv-site.key"

// siteKey returns the signing key, creating it on first use.
func (m *Module) siteKey() (ed25519.PrivateKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key != nil {
		return m.key, nil
	}
	path := filepath.Join(m.dir, keyFile)
	data, err := os.ReadFile(path)
	if err == nil {
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("%s: not an Ed25519 key", keyFile)
		}
		m.key = ed25519.NewKeyFromSeed(seed)
		return m.key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := writeKey(path, key); err != nil {
		return nil, err
	}
	m.key = key
	return key, nil
}

func writeKey(path string, key ed25519.PrivateKey) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(base64.StdEncoding.EncodeToString(key.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// importKey replaces the signing key with the operator's (its 32-byte seed, base64).
func (m *Module) importKey(seed string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(seed))
	if err != nil || len(raw) != ed25519.SeedSize {
		return nil, fmt.Errorf("%w: the key is the 32-byte Ed25519 seed in base64", ErrInvalid)
	}
	key := ed25519.NewKeyFromSeed(raw)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := writeKey(filepath.Join(m.dir, keyFile), key); err != nil {
		return nil, err
	}
	m.key = key
	return key.Public().(ed25519.PublicKey), nil
}

// keyID names a public key briefly: the first 8 bytes of its SHA-256.
func keyID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:8])
}

// ---- site descriptor ----

// SiteDescriptor tells the app what this server is and how it can deliver the channels. It is signed: the body goes
// as it is, and X-Nodo-Signature carries the Ed25519 signature of those exact bytes (base64).
type SiteDescriptor struct {
	V           int            `json:"v"`
	Name        string         `json:"name"`
	Time        int64          `json:"time"`
	API         string         `json:"api"`
	Deliveries  []string       `json:"deliveries"`
	Recommended string         `json:"recommended"`
	Multicast   *MulticastInfo `json:"multicast,omitempty"`
	Support     string         `json:"support,omitempty"`
	Key         string         `json:"key"`
}

// MulticastInfo says where multicast arrives and which group to try.
type MulticastInfo struct {
	Networks []string `json:"networks"`
	// TestURL is a group of the lineup the app joins for a moment to see whether multicast reaches it.
	TestURL string `json:"testUrl"`
}

// groups maps each channel to its multicast group, from the multicast module when the edition has it.
func (m *Module) groups() map[string]module.Group {
	out := map[string]module.Group{}
	if m.groupsFn != nil { // tests
		for _, g := range m.groupsFn() {
			out[g.Channel] = g
		}
		return out
	}
	for _, other := range module.All() {
		if src, ok := other.(module.GroupSource); ok {
			for _, g := range src.Groups() {
				if _, seen := out[g.Channel]; !seen {
					out[g.Channel] = g
				}
			}
		}
	}
	return out
}

func groupURL(g module.Group) string {
	scheme := "udp"
	if g.RTP {
		scheme = "rtp"
	}
	return fmt.Sprintf("%s://@%s:%d", scheme, g.IP, g.Port)
}

func inNetworks(ip string, nets []string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, n := range nets {
		if p, err := netip.ParsePrefix(n); err == nil && p.Contains(a) {
			return true
		}
	}
	return false
}

func (m *Module) siteDescriptor(w http.ResponseWriter, r *http.Request) {
	key, err := m.siteKey()
	if err != nil {
		m.log.Error("site key", "error", err)
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	cfg := m.config()
	d := SiteDescriptor{V: 1, Name: m.serverName(cfg), Time: m.store.now().Unix(), API: deviceAPI, Deliveries: []string{"http-ts", "hls"},
		Recommended: "http-ts", Support: cfg.SupportPhone, Key: keyID(key.Public().(ed25519.PublicKey))}
	if d.Name == "" {
		d.Name = "Nodo"
	}
	if groups := m.groups(); len(groups) > 0 {
		info := &MulticastInfo{Networks: append([]string{}, cfg.MulticastNetworks...)}
		for _, c := range m.streams.Channels() {
			if g, ok := groups[c.ID]; ok && !c.Hidden {
				info.TestURL = groupURL(g)
				break
			}
		}
		if info.TestURL != "" {
			d.Multicast = info
			d.Deliveries = append([]string{"multicast"}, d.Deliveries...)
			ip := remoteIP(r)
			if inNetworks(ip, cfg.MulticastNetworks) && !inNetworks(ip, cfg.WirelessNetworks) {
				d.Recommended = "multicast"
			}
		}
	}
	body, _ := json.Marshal(d)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Nodo-Signature", base64.StdEncoding.EncodeToString(ed25519.Sign(key, body)))
	_, _ = w.Write(body)
}
