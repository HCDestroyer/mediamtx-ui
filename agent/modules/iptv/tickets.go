package iptv

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"time"
)

// Stream tickets: the playback URLs of the lineup carry a ticket instead of the device's token. A URL that leaks
// (a log, a shared link) stops working within two days and never gives the device's token away; revoking the device
// stops it at once: each request looks the device up, and the streams already open are cut (cuts.go).
//
// A ticket is "t" + base64url(device id, expiry, HMAC-SHA256 of both truncated to 16 bytes). The HMAC key comes from
// the site key, so every node of the operator that carries the same key accepts the same tickets.

const (
	ticketDay = 24 * time.Hour
	// A ticket lasts from one to two days: the expiry is rounded to the day, so the lineup (and its ETag) stays the
	// same all day and an app that refreshes daily never holds a dead URL.
	ticketLife = 2 * ticketDay
)

func (m *Module) ticketKey() ([]byte, error) {
	key, err := m.siteKey()
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key.Seed())
	mac.Write([]byte("nodo stream ticket v1"))
	return mac.Sum(nil), nil
}

// streamTicket issues the ticket of a device for now.
func (m *Module) streamTicket(device int64) (string, error) {
	key, err := m.ticketKey()
	if err != nil {
		return "", err
	}
	day := m.store.now().Truncate(ticketDay)
	var b [32]byte
	binary.BigEndian.PutUint64(b[0:8], uint64(device))
	binary.BigEndian.PutUint64(b[8:16], uint64(day.Add(ticketLife).Unix()))
	mac := hmac.New(sha256.New, key)
	mac.Write(b[:16])
	copy(b[16:], mac.Sum(nil))
	return "t" + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// ticketDevice checks a ticket: the device it was issued to, while it has not expired.
func (m *Module) ticketDevice(t string) (int64, bool) {
	if len(t) < 2 || t[0] != 't' {
		return 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(t[1:])
	if err != nil || len(raw) != 32 {
		return 0, false
	}
	key, err := m.ticketKey()
	if err != nil {
		return 0, false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw[:16])
	if !hmac.Equal(mac.Sum(nil)[:16], raw[16:]) {
		return 0, false
	}
	if m.store.now().Unix() >= int64(binary.BigEndian.Uint64(raw[8:16])) {
		return 0, false
	}
	return int64(binary.BigEndian.Uint64(raw[0:8])), true
}
