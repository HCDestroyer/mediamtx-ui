package restream

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
)

type suite struct {
	t   *testing.T
	m   *Module
	api *httptest.Server
	dir string
	// who asks, and whether they are an administrator.
	who   string
	admin bool
}

func newSuite(t *testing.T, dir string, now func() time.Time) *suite {
	return newSuiteOf(t, dir, now, nil)
}

func newSuiteOf(t *testing.T, dir string, now func() time.Time, people module.People) *suite {
	t.Helper()
	s := &suite{t: t, m: &Module{now: now}, dir: dir}
	ctx, cancel := context.WithCancel(context.Background())
	cfg := &media.Config{FFmpeg: filepath.Join(dir, "no-ffmpeg")}
	if err := s.m.Setup(&module.Host{Ctx: ctx, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: dir, Media: cfg, People: people}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	open := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			role := "operator"
			if r.Header.Get("X-Admin") != "" {
				role = "admin"
			}
			h(w, r.WithContext(module.WithRole(module.WithActor(r.Context(), r.Header.Get("X-Who")), role)))
		}
	}
	s.m.Routes(module.Router{Mux: mux, Auth: open, Operator: open, Admin: open})
	s.api = httptest.NewServer(mux)
	t.Cleanup(func() {
		s.api.Close()
		s.m.Close()
		cancel()
	})
	return s
}

func (s *suite) call(method, path string, body, out any) int {
	s.t.Helper()
	code, raw := s.raw(method, path, body)
	if out != nil {
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			s.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return code
}

func (s *suite) raw(method, path string, body any) (int, string) {
	s.t.Helper()
	var r io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		r = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, s.api.URL+"/api/v1/restream"+path, r)
	req.Header.Set("X-Who", s.who)
	if s.admin {
		req.Header.Set("X-Admin", "1")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

func (s *suite) destination(name, url, key string) DestinationView {
	s.t.Helper()
	var d DestinationView
	if code := s.call("POST", "/destinations", map[string]any{"name": name, "platform": "custom", "url": url, "key": key}, &d); code != 201 {
		s.t.Fatalf("destination %s: %d", name, code)
	}
	return d
}

func (s *suite) broadcast(b Broadcast) BroadcastView {
	s.t.Helper()
	var v BroadcastView
	if code := s.call("POST", "/broadcasts", b, &v); code != 201 {
		s.t.Fatalf("broadcast: %d", code)
	}
	return v
}

// waitFor polls cond for up to limit.
func waitFor(t *testing.T, limit time.Duration, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestKeysNeverLeave(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	const key, pass = "live_12345_SeCrEtKeY99", "srt-pass-phrase"
	d := s.destination("Canal", "rtmp://live.example/app", key)
	if !d.HasKey || d.KeyHint != "eY99" {
		t.Fatalf("the view does not tell the key is there: %+v", d)
	}
	srt := s.destination("SRT", "srt://srt.example:9000?streamid=room-7&passphrase="+pass, "")
	s.broadcast(Broadcast{Name: "Todo", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID}}})
	for _, path := range []string{"", "/history"} {
		if _, raw := s.raw("GET", path, nil); strings.Contains(raw, key) || strings.Contains(raw, pass) || strings.Contains(raw, "room-7") {
			t.Fatalf("GET %s gives a secret away: %s", path, raw)
		}
	}
	// Changing the name keeps the key and what the address hides.
	if code := s.call("PUT", "/destinations/"+srt.ID, map[string]any{"name": "Otro", "platform": "custom", "url": srt.URL}, &srt); code != 200 || srt.Name != "Otro" {
		t.Fatalf("rename: %d %+v", code, srt)
	}
	if code := s.call("PUT", "/destinations/"+d.ID, map[string]any{"name": "Canal 2", "platform": "custom", "url": d.URL}, &d); code != 200 || !d.HasKey {
		t.Fatalf("rename: %d %+v", code, d)
	}
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if got := s.m.st.Destinations[1].URL; !strings.Contains(got, pass) || !strings.Contains(got, "room-7") {
		t.Fatalf("the address lost its secrets: %s", got)
	}
	if s.m.st.Destinations[0].Key != key {
		t.Fatal("the key was lost")
	}
}

func TestRefusesHiddenAddressOfAnotherServer(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	d := s.destination("SRT", "srt://srt.example:9000?passphrase=0123456789", "")
	if code, _ := s.raw("PUT", "/destinations/"+d.ID, map[string]any{"name": "SRT", "platform": "custom", "url": strings.Replace(d.URL, "srt.example", "other.example", 1)}); code != 400 {
		t.Fatalf("a hidden secret went to another server: %d", code)
	}
}

func TestDestinationRules(t *testing.T) {
	for url, ok := range map[string]bool{
		"rtmp://a.example/live": true, "rtmps://a.example:443/app/": true, "srt://a.example:9000": true, "RTMP://a.example/live": true,
		"rtmp://a.example": false, "srt://a.example": false, "http://a.example/live": false, "file:///etc/passwd": false,
		"rtmp://a.example/live timeout=1": false, "tee:rtmp://a.example/x": false, "": false, "-f": false,
	} {
		d := Destination{Name: "x", Platform: "custom", URL: url}
		if err := d.clean(); (err == nil) != ok {
			t.Errorf("%q: %v", url, err)
		}
	}
	d := Destination{Name: "x", Platform: "custom", URL: "rtmp://a.example/live", Key: "a b"}
	if d.clean() == nil {
		t.Error("a key with a space ends the address: FFmpeg would read the rest as options")
	}
}

func TestAddressAndMask(t *testing.T) {
	d := Destination{URL: "rtmps://a.example:443/live2/", Key: "/abcd-efgh?backup=1"}
	if got := d.address(); got != "rtmps://a.example:443/live2/abcd-efgh?backup=1" {
		t.Fatal(got)
	}
	said := "[out#0/flv @ 0x55] Error opening output rtmps://a.example:443/live2/abcd-efgh?backup=1: Input/output error\nstream abcd-efgh"
	if got := d.mask(said); strings.Contains(got, "abcd-efgh") {
		t.Fatalf("the key is in the message: %s", got)
	}
	if got := (Destination{URL: "srt://h:9000?mode=caller"}).address(); got != "srt://h:9000?mode=caller&pkt_size=1316" {
		t.Fatal(got)
	}
}

func TestBroadcastRules(t *testing.T) {
	known := func(id string) bool { return id == "d1" }
	good := Broadcast{Name: "a", Source: Source{"path", "tv/uno"}, Targets: []Target{{ID: "d1"}}}
	if err := good.clean(known); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(b *Broadcast){
		"no name":            func(b *Broadcast) { b.Name = "  " },
		"no source":          func(b *Broadcast) { b.Source = Source{} },
		"climbing path":      func(b *Broadcast) { b.Source.ID = "../etc" },
		"path with options":  func(b *Broadcast) { b.Source.ID = "uno?x=1" },
		"unknown target":     func(b *Broadcast) { b.Targets = []Target{{ID: "zz"}} },
		"repeated target":    func(b *Broadcast) { b.Targets = []Target{{ID: "d1"}, {ID: "d1"}} },
		"odd size":           func(b *Broadcast) { b.Quality.Height = 333 },
		"odd mode":           func(b *Broadcast) { b.Quality.Mode = "magic" },
		"huge bitrate":       func(b *Broadcast) { b.Quality.Kbps = 1e6 },
		"slot without days":  func(b *Broadcast) { b.Schedule = []Slot{{From: "10:00", To: "11:00"}} },
		"slot with bad time": func(b *Broadcast) { b.Schedule = []Slot{{Days: []int{1}, From: "10:00", To: "25:00"}} },
		"slot with bad date": func(b *Broadcast) { b.Schedule = []Slot{{Date: "2026-02-31", From: "10:00", To: "11:00"}} },
	} {
		b := good
		b.Targets = slices.Clone(good.Targets)
		change(&b)
		if b.clean(known) == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	return t
}

func TestSchedule(t *testing.T) {
	// 2026-12-25 is a Friday.
	weekly := []Slot{{Days: []int{5}, From: "22:00", To: "02:00"}, {Days: []int{6}, From: "02:00", To: "03:00"}}
	for now, want := range map[string]string{
		"2026-12-25 21:59": "", "2026-12-25 22:00": "2026-12-26 03:00", "2026-12-26 01:59": "2026-12-26 03:00",
		"2026-12-26 02:30": "2026-12-26 03:00", "2026-12-26 03:00": "", "2026-12-24 23:00": "",
	} {
		end, in := slotNow(weekly, at(now))
		if in != (want != "") || in && !end.Equal(at(want)) {
			t.Errorf("%s: in=%v until %v, want %q", now, in, end, want)
		}
	}
	if next, ok := nextSlot(weekly, at("2026-12-26 04:00")); !ok || !next.Equal(at("2027-01-01 22:00")) {
		t.Errorf("next: %v %v", next, ok)
	}
	once := []Slot{{Date: "2027-03-01", From: "10:00", To: "11:00"}}
	if next, ok := nextSlot(once, at("2026-12-26 04:00")); !ok || !next.Equal(at("2027-03-01 10:00")) {
		t.Errorf("next of a date: %v %v", next, ok)
	}
	if _, ok := nextSlot(once, at("2027-03-01 10:30")); ok {
		t.Error("a date does not come back")
	}
	if _, in := slotNow([]Slot{{Days: []int{0, 1, 2, 3, 4, 5, 6}, From: "00:00", To: "00:00"}}, at("2026-12-25 13:00")); !in {
		t.Error("the whole day, every day, is always on")
	}
}

func TestScheduleStartsAndStopSkipsTheTurn(t *testing.T) {
	now := at("2026-12-25 21:00")
	s := newSuite(t, t.TempDir(), func() time.Time { return now })
	if err := s.m.Start(noStreams{}); err != nil {
		t.Fatal(err)
	}
	tick := func(to string) { // the clock moves as the module looks at it
		s.m.mu.Lock()
		now = at(to)
		s.m.mu.Unlock()
		s.m.reconcile()
	}
	d := s.destination("Canal", "rtmp://127.0.0.1:1/live", "k")
	b := s.broadcast(Broadcast{Name: "Noche", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID}}, Schedule: []Slot{{Days: []int{5, 6}, From: "22:00", To: "23:00"}}})
	get := func() Status {
		v, err := s.m.broadcastView(b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.Status
	}
	if st := get(); st.State != stateOff || st.Next == nil || !st.Next.Equal(at("2026-12-25 22:00")) {
		t.Fatalf("before: %+v", st)
	}
	tick("2026-12-25 22:05")
	if st := get(); st.State == stateOff || st.By != "schedule" || st.Until == nil || !st.Until.Equal(at("2026-12-25 23:00")) {
		t.Fatalf("in its time: %+v", st)
	}
	if code := s.call("POST", "/broadcasts/"+b.ID+"/stop", nil, nil); code != 200 {
		t.Fatal(code)
	}
	tick("2026-12-25 22:30")
	if st := get(); st.State != stateOff || !st.Skipped {
		t.Fatalf("the operator stopped it and it came back: %+v", st)
	}
	if code := s.call("POST", "/broadcasts/"+b.ID+"/start", nil, nil); code != 200 {
		t.Fatal(code)
	}
	if st := get(); st.State == stateOff || st.Until == nil {
		t.Fatalf("started again in its time, the schedule ends it: %+v", st)
	}
	tick("2026-12-25 23:00")
	if st := get(); st.State != stateOff || st.Next == nil || !st.Next.Equal(at("2026-12-26 22:00")) {
		t.Fatalf("after: %+v", st)
	}
	var h struct{ Sessions []Session }
	s.call("GET", "/history", nil, &h)
	if len(h.Sessions) != 2 || h.Sessions[0].By != "schedule" || len(h.Sessions[0].Targets) != 1 || h.Sessions[0].Targets[0].Name != "Canal" {
		t.Fatalf("history: %+v", h.Sessions)
	}
}

func TestLiveComesBackAfterARestart(t *testing.T) {
	dir := t.TempDir()
	s := newSuite(t, dir, nil)
	_ = s.m.Start(noStreams{})
	d := s.destination("Canal", "rtmp://127.0.0.1:1/live", "k")
	b := s.broadcast(Broadcast{Name: "Siempre", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID}}, Live: true})
	if code, _ := s.raw("DELETE", "/destinations/"+d.ID, nil); code != 409 && b.Status.State != stateOff {
		waitFor(t, 3*time.Second, "the destination in use", func() bool { c, _ := s.raw("DELETE", "/destinations/"+d.ID, nil); return c == 409 })
	}
	s.m.Close()
	again := newSuite(t, dir, nil)
	_ = again.m.Start(noStreams{})
	if v, err := again.m.broadcastView(b.ID); err != nil || v.Status.State == stateOff {
		t.Fatalf("it did not come back: %+v %v", v.Status, err)
	}
	if st, err := os.Stat(filepath.Join(dir, stateFile)); err != nil || st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("others can read the keys: %v %v", st.Mode(), err)
	}
}

func TestStartNeedsADestination(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	d := s.destination("Canal", "rtmp://a.example/live", "k")
	b := s.broadcast(Broadcast{Name: "x", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID, Off: true}}})
	if code, _ := s.raw("POST", "/broadcasts/"+b.ID+"/start", nil); code != 400 {
		t.Fatal(code)
	}
	var on BroadcastView
	if code := s.call("PUT", "/broadcasts/"+b.ID+"/targets/"+d.ID, map[string]bool{"off": false}, &on); code != 200 || on.Targets[0].Off {
		t.Fatalf("turning it on: %d %+v", code, on.Targets)
	}
	if code, _ := s.raw("DELETE", "/destinations/"+d.ID, nil); code != 204 {
		t.Fatal(code)
	}
	if v, _ := s.m.broadcastView(b.ID); len(v.Targets) != 0 {
		t.Fatalf("a deleted destination stays in the list: %+v", v.Targets)
	}
	if code, _ := s.raw("PUT", "/broadcasts/nope", Broadcast{Name: "x", Source: Source{"service", "uno"}}); code != 404 {
		t.Fatal(code)
	}
}

func TestADestinationIsForOneBroadcastAtATime(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	a, b := &runner{}, &runner{}
	if !s.m.hold("d", a) || s.m.hold("d", b) || !s.m.hold("d", a) {
		t.Fatal("two broadcasts got the same destination")
	}
	s.m.free("d", b) // not its own
	if s.m.hold("d", b) {
		t.Fatal("it was given away by who did not have it")
	}
	s.m.free("d", a)
	if !s.m.hold("d", b) {
		t.Fatal("it was not given back")
	}
}

func TestBackup(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	d := s.destination("Canal", "rtmp://a.example/live", "secret-key-1234")
	s.broadcast(Broadcast{Name: "x", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID}}, Live: true})
	open, _ := json.Marshal(s.m.Export(false))
	full, _ := json.Marshal(s.m.Export(true))
	if bytes.Contains(open, []byte("secret-key")) || !bytes.Contains(full, []byte("secret-key-1234")) || bytes.Contains(full, []byte(`"live":true`)) {
		t.Fatalf("open %s\nfull %s", open, full)
	}
	plan := func(m *Module, raw []byte, opt configbundle.Options) *configbundle.Section {
		sec := &configbundle.Section{}
		var early, late []configbundle.Step
		m.Plan(raw, opt, sec, &early, &late)
		if len(sec.Errors) == 0 {
			for _, step := range late {
				if err := step(); err != nil {
					t.Fatal(err)
				}
			}
		}
		return sec
	}
	// The file without secrets, over the same node, loses nothing and stops nothing.
	if sec := plan(s.m, open, configbundle.Options{Replace: true}); sec.Skipped != 2 || len(sec.Errors) > 0 {
		t.Fatalf("over itself: %+v", sec)
	}
	if s.m.st.Destinations[0].Key != "secret-key-1234" || !s.m.st.Broadcasts[0].Live {
		t.Fatalf("over itself: %+v", s.m.st)
	}
	other := newSuite(t, t.TempDir(), nil)
	mine := other.destination("Otro", "rtmp://b.example/live", "k")
	if sec := plan(other.m, full, configbundle.Options{}); sec.Created != 2 || len(other.m.st.Destinations) != 2 || other.m.st.Broadcasts[0].Live {
		t.Fatalf("on another node: %+v %+v", sec, other.m.st)
	}
	if sec := plan(other.m, full, configbundle.Options{Replace: true}); sec.Removed != 1 || other.m.st.known(mine.ID) {
		t.Fatalf("replace: %+v", sec)
	}
	third := newSuite(t, t.TempDir(), nil)
	if sec := plan(third.m, open, configbundle.Options{}); len(sec.Warnings) != 1 || third.m.st.Destinations[0].Key != "" {
		t.Fatalf("without its key it says so: %+v", sec)
	}
	if sec := plan(third.m, []byte(`{"broadcasts":[{"id":"a","name":"x","source":{"kind":"service","id":"uno"},"targets":[{"id":"zz"}]}]}`), configbundle.Options{}); len(sec.Errors) != 1 {
		t.Fatalf("a broadcast to nowhere: %+v", sec)
	}
}

// noStreams is a node without channels.
type noStreams struct{ module.Streams }

func (noStreams) Channels() []module.Channel { return nil }

func TestDamagedFileUsesTheCopy(t *testing.T) {
	dir := t.TempDir()
	s := newSuite(t, dir, nil)
	s.destination("Canal", "rtmp://a.example/live", "k")
	if err := (&Module{}).Setup(&module.Host{Ctx: context.Background(), Log: slog.Default(), DataDir: dir}); err != nil { // it makes the copy
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, stateFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if again := newSuite(t, dir, nil); len(again.m.st.Destinations) != 1 {
		t.Fatal("the destinations were lost with the file")
	}
}
