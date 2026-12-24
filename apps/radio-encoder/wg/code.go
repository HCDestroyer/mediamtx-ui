// Package wg is the booth's own WireGuard link to its Nodo server: the tunnel runs inside the booth (wireguard-go
// on a userspace network stack), so it needs no driver, no administrator and leaves the computer's routes alone.
// The booth joins with the same join code a Nodo server gives another Nodo (Túnel → add a site of kind Nodo).
package wg

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// joinPrefix starts every Nodo join code (agent/internal/tunnel/config.go writes them).
const joinPrefix = "nodo-wg1:"

// JoinCode is what the server gives: its address and key, a bootstrap key for this booth and the registration
// secret. It is a password: the booth keeps it only in its settings file, never in an answer of its API.
type JoinCode struct {
	Endpoint  string   `json:"e"` // host:port of the server, from outside
	ServerKey string   `json:"s"` // the server's public key
	Key       string   `json:"k"` // bootstrap private key of this booth
	Address   string   `json:"a"` // this booth's tunnel address with the subnet
	Allowed   []string `json:"n"` // reached through the tunnel: the tunnel subnet and the server's networks
	Register  string   `json:"r"` // registration URL on the server's tunnel address
	Token     string   `json:"t"` // registration secret
}

// ErrCode is a pasted text that is not a usable join code.
var ErrCode = errors.New("join code")

func bad(msg string) error { return fmt.Errorf("%w: %s", ErrCode, msg) }

// ParseJoinCode reads a pasted code; spaces and line breaks from the copy are ignored.
func ParseJoinCode(s string) (JoinCode, error) {
	s = strings.Join(strings.Fields(s), "")
	rest, ok := strings.CutPrefix(s, joinPrefix)
	if !ok {
		return JoinCode{}, bad("this is not a Nodo join code (it starts with " + joinPrefix + ")")
	}
	data, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return JoinCode{}, bad("the code is damaged, copy it again")
	}
	var jc JoinCode
	if err := json.Unmarshal(data, &jc); err != nil {
		return JoinCode{}, bad("the code is damaged, copy it again")
	}
	if _, err := parseKey(jc.ServerKey); err != nil {
		return JoinCode{}, bad("the code has a bad server key")
	}
	if _, err := parseKey(jc.Key); err != nil {
		return JoinCode{}, bad("the code has a bad key")
	}
	if p, err := netip.ParsePrefix(jc.Address); err != nil || !p.Addr().Is4() {
		return JoinCode{}, bad("the code has a bad tunnel address")
	}
	for _, a := range jc.Allowed {
		if _, err := netip.ParsePrefix(a); err != nil {
			return JoinCode{}, bad("the code has a bad network " + a)
		}
	}
	if !strings.HasPrefix(jc.Register, "http://") || jc.Token == "" {
		return JoinCode{}, bad("the code has no registration data")
	}
	if jc.Endpoint == "" {
		return JoinCode{}, bad("the code has no server address")
	}
	return jc, nil
}

// Encode is the text of the code (the tests make codes like the server does).
func (jc JoinCode) Encode() string {
	data, _ := json.Marshal(jc)
	return joinPrefix + base64.RawURLEncoding.EncodeToString(data)
}

// key is a Curve25519 key, written in base64 like WireGuard does.
type key [32]byte

func parseKey(s string) (key, error) {
	var k key
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != len(k) {
		return k, errors.New("bad key")
	}
	copy(k[:], b)
	return k, nil
}

func (k key) String() string { return base64.StdEncoding.EncodeToString(k[:]) }
func (k key) hex() string    { return hex.EncodeToString(k[:]) }

// public is the public key of a private key.
func (k key) public() key {
	var p key
	curve25519.ScalarBaseMult((*[32]byte)(&p), (*[32]byte)(&k))
	return p
}

// newKey makes a private key, clamped as WireGuard does.
func newKey() (key, error) {
	var k key
	if _, err := rand.Read(k[:]); err != nil {
		return k, err
	}
	k[0] &= 248
	k[31] = (k[31] & 127) | 64
	return k, nil
}
