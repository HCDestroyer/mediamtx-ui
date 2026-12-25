package iptv

import (
	"crypto/rand"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Network tests of the TVs. The app measures its link to Nodo (a download and a few round trips) and, while it
// plays, how fast the video pieces arrive, how long a channel takes to open and how often the picture stops. It uses
// that to size its cushion and sends a short report, which the panel shows for each TV: a bad link shows up before
// the subscriber calls.

// NetReport is the last report of a TV. Counters are since the app started.
type NetReport struct {
	DownMbps   float64 `json:"downMbps"`             // download test to Nodo
	RTTMs      int     `json:"rttMs"`                // round trip, median of a few
	JitterMs   int     `json:"jitterMs"`             // how much the round trip varies
	SegMbps    float64 `json:"segMbps,omitempty"`    // speed the video pieces arrive at, while watching
	OpenMs     int     `json:"openMs,omitempty"`     // average time from choosing a channel to its picture
	Opens      int     `json:"opens,omitempty"`      // channels opened
	Stalls     int     `json:"stalls,omitempty"`     // times the picture stopped to wait for data
	Recoveries int     `json:"recoveries,omitempty"` // times the app had to reopen a channel
	WatchedMin int     `json:"watchedMin,omitempty"` // minutes watched
	Steady     bool    `json:"steady,omitempty"`     // the app uses the larger cushion
	Player     string  `json:"player,omitempty"`     // what plays the picture: "nativo" (the TV's own), "hlsjs" or "sistema"
	At         int64   `json:"at"`                   // when Nodo received it
}

// probeChunk is what the download test sends, repeated: random bytes, so no compression on the way inflates it.
var probeChunk = func() []byte {
	b := make([]byte, 64<<10)
	_, _ = rand.Read(b)
	return b
}()

// probeMaxKB caps one download test; tests are one at a time per device.
const probeMaxKB = 8 << 10

var probing sync.Map // device id → struct{}

// netProbe answers GET /nodo/v1/prueba?kb=N with N kilobytes (none: an empty answer, for the round trip).
func (m *Module) netProbe(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	kb, _ := strconv.Atoi(r.URL.Query().Get("kb"))
	if kb < 0 || kb > probeMaxKB {
		problem(w, http.StatusBadRequest, "tamano_invalido", "kb must be 0 to 8192")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	if kb == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if _, busy := probing.LoadOrStore(d.ID, struct{}{}); busy {
		problem(w, http.StatusTooManyRequests, "prueba_en_curso", "one test at a time")
		return
	}
	defer probing.Delete(d.ID)
	w.Header().Set("Content-Length", strconv.Itoa(kb<<10))
	left := kb << 10
	for left > 0 {
		n := min(left, len(probeChunk))
		if _, err := w.Write(probeChunk[:n]); err != nil {
			return
		}
		left -= n
	}
}

// netReport takes POST /nodo/v1/equipo/red: the TV's last measurements.
func (m *Module) netReport(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	var in NetReport
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&in); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", "send the report as JSON")
		return
	}
	rep := cleanNet(in)
	rep.At = time.Now().Unix()
	if err := m.store.SetDeviceNet(d.ID, rep); err != nil {
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cleanNet keeps every number in a sensible range: the report comes from the device and is shown in the panel.
func cleanNet(in NetReport) NetReport {
	f := func(v, hi float64) float64 {
		if math.IsNaN(v) || v < 0 {
			return 0
		}
		return math.Round(math.Min(v, hi)*10) / 10
	}
	i := func(v, hi int) int { return max(0, min(v, hi)) }
	return NetReport{
		DownMbps: f(in.DownMbps, 10000), RTTMs: i(in.RTTMs, 60000), JitterMs: i(in.JitterMs, 60000), SegMbps: f(in.SegMbps, 10000),
		OpenMs: i(in.OpenMs, 600000), Opens: i(in.Opens, 1e6), Stalls: i(in.Stalls, 1e6), Recoveries: i(in.Recoveries, 1e6),
		WatchedMin: i(in.WatchedMin, 1e6), Steady: in.Steady, Player: players[in.Player],
	}
}

// players are the player names a TV may report; anything else is dropped.
var players = map[string]string{"nativo": "nativo", "hlsjs": "hlsjs", "sistema": "sistema", "app": "app"}

// SetDeviceNet keeps a device's last network report.
func (s *Store) SetDeviceNet(id int64, rep NetReport) error {
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE devices SET net = ?, net_at = ? WHERE id = ?`, string(b), rep.At, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return s.keepNetDay(id, rep, string(b))
}

// deviceLogout takes DELETE /nodo/v1/equipo/acceso: the subscriber signs this TV out. It goes back to waiting with
// its code, frees its place among the subscriber's devices, and can be enabled again (by code, or user and password).
// A TV of a site (a hotel room) belongs to the room, not to a guest: it cannot sign out.
func (m *Module) deviceLogout(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	if d.State != DevEnabled {
		problem(w, http.StatusConflict, "equipo_no_habilitado", "the device is not signed in")
		return
	}
	if sub, err := m.store.Subscriber(d.SubscriberID); err == nil && sub.Kind == KindSite {
		problem(w, http.StatusConflict, "equipo_de_sitio", "a site's TV stays with its room")
		return
	}
	nd, err := m.store.SignOutDevice(d.ID)
	if m.deviceFail(w, err) {
		return
	}
	m.kickDevice(d.ID)
	m.log.Info("device signed out by the subscriber", "device", d.Code, "subscriber", d.Username)
	writeJSON(w, m.statusOf(nd, ""))
}

// SignOutDevice returns an enabled device to waiting, without its subscriber. The token stays: the TV keeps asking
// with it and shows its code again.
func (s *Store) SignOutDevice(id int64) (Device, error) {
	before, err := s.Device(id)
	if err != nil {
		return before, err
	}
	if _, err := s.db.Exec(`UPDATE devices SET state = ?, subscriber_id = NULL, enabled_at = 0, room = '' WHERE id = ?`, DevPending, id); err != nil {
		return before, err
	}
	if before.State == DevEnabled && s.deviceEvent != nil {
		s.deviceEvent(before, ActRevoked)
	}
	return s.Device(id)
}
