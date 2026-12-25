package restream

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/configbundle"
)

// world is a fake Google and a fake Facebook.
type world struct {
	mu      sync.Mutex
	asked   []string // method, path and what matters
	yes     bool     // the person allowed it
	title   string
	life    string // of the YouTube broadcast
	viewers string
	refuse  string // the token is no longer accepted
	n       int    // live videos made
	server  *httptest.Server
}

func newWorld(t *testing.T, s *suite) *world {
	w := &world{life: "live", viewers: "7"}
	w.server = httptest.NewServer(w)
	t.Cleanup(w.server.Close)
	s.m.web.google, s.m.web.tube, s.m.web.graph = w.server.URL+"/google", w.server.URL+"/tube", w.server.URL+"/graph"
	return w
}

func (w *world) did(what string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.asked {
		if strings.HasPrefix(a, what) {
			n++
		}
	}
	return n
}

func (w *world) set(edit func()) { w.mu.Lock(); edit(); w.mu.Unlock() }

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	say := func(code int, v any) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(code)
		_ = json.NewEncoder(rw).Encode(v)
	}
	type o = map[string]any
	if !strings.HasPrefix(r.URL.Path, "/tube") {
		_ = r.ParseForm()
	}
	var body o
	if strings.HasPrefix(r.URL.Path, "/tube") {
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Header.Get("Authorization") != "Bearer short" {
			say(401, o{"error": o{"message": "no"}})
			return
		}
	}
	w.asked = append(w.asked, r.Method+" "+r.URL.Path+" "+r.Form.Get("crossposting_actions")+r.Form.Get("end_live_video")+r.URL.Query().Get("broadcastStatus"))
	snippet := func() {
		sn := body["snippet"].(o)
		w.title = sn["title"].(string)
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /google/device/code":
		say(200, o{"device_code": "dev", "user_code": "ABCD-EFGH", "verification_url": "https://www.google.com/device", "expires_in": 1800, "interval": 5})
	case "POST /google/token":
		switch {
		case w.refuse != "":
			say(400, o{"error": "invalid_grant", "error_description": w.refuse})
		case r.Form.Get("grant_type") == "refresh_token":
			say(200, o{"access_token": "short", "expires_in": 3600})
		case !w.yes:
			say(428, o{"error": "authorization_pending"})
		default:
			say(200, o{"access_token": "short", "refresh_token": "refresh-secret", "expires_in": 3600})
		}
	case "POST /google/revoke":
		say(200, o{})
	case "GET /tube/channels":
		say(200, o{"items": []o{{"id": "UC1", "snippet": o{"title": "Canal Uno"}}}})
	case "POST /tube/liveStreams":
		say(200, o{"id": "stream1", "cdn": o{"ingestionInfo": o{"streamName": "yt-key-secret", "rtmpsIngestionAddress": "rtmps://a.example/live2"}}})
	case "GET /tube/liveStreams":
		say(200, o{"items": []o{{"id": "stream1", "cdn": o{"ingestionInfo": o{"streamName": "yt-key-secret", "rtmpsIngestionAddress": "rtmps://a.example/live2"}},
			"status": o{"healthStatus": o{"status": "bad", "configurationIssues": []o{{"type": "videoIngestionStarved", "severity": "error"}, {"type": "x", "severity": "info"}}}}}}})
	case "POST /tube/liveBroadcasts":
		snippet()
		w.n++
		w.life = "live"
		say(200, o{"id": "live" + string(rune('0'+w.n))})
	case "PUT /tube/liveBroadcasts":
		snippet()
		say(200, o{})
	case "GET /tube/liveBroadcasts":
		say(200, o{"items": []o{{"status": o{"lifeCycleStatus": w.life}, "statistics": o{"concurrentViewers": w.viewers}}}})
	case "POST /tube/liveBroadcasts/bind", "POST /tube/liveBroadcasts/transition":
		say(200, o{})
	case "GET /graph/me":
		say(200, o{"id": "100", "name": "Página", "category": "TV"})
	case "GET /graph/100/crosspost_whitelisted_pages":
		say(200, o{"data": []o{{"id": "200", "name": "Otra página", "allows_live_crossposts": true}}})
	case "POST /graph/100/live_videos":
		w.title = r.Form.Get("title")
		w.n++
		say(200, o{"id": "555", "secure_stream_url": "rtmps://f.example:443/rtmp/FB-555-secret?s_bl=1&a=b"})
	case "GET /graph/555":
		say(200, o{"status": "LIVE", "live_views": 12, "permalink_url": "/100/videos/555", "crossposted_broadcasts": o{"data": []o{{"status": "LIVE", "from": o{"id": "200", "name": "Otra página"}}}}})
	case "POST /graph/555":
		if v := r.Form.Get("title"); v != "" {
			w.title = v
		}
		say(200, o{"success": true})
	default:
		say(404, o{"error": o{"message": "not here: " + r.URL.Path}})
	}
}

// onAir pretends that a broadcast sends to a destination: what matters here is what the platforms are told.
func (s *suite) onAir(b BroadcastView, d DestinationView) *runner {
	r := newRunner(b.ID, "", s.m, b.Broadcast, time.Now())
	r.pushers[d.ID] = newPusher("", d.ID, newFan(), nil, nil)
	s.m.mu.Lock()
	s.m.runners[b.ID] = r
	s.m.mu.Unlock()
	s.t.Cleanup(func() { s.m.mu.Lock(); delete(s.m.runners, b.ID); s.m.mu.Unlock() })
	return r
}

func TestYouTube(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	w := newWorld(t, s)
	if code := s.call("POST", "/connect", map[string]string{"platform": "youtube"}, nil); code != 400 {
		t.Fatalf("without an application: %d", code)
	}
	if code, raw := s.raw("PUT", "/apps", map[string]any{"youtube": map[string]string{"id": "app", "secret": "app-secret"}}); code != 200 || strings.Contains(raw, "app-secret") {
		t.Fatalf("%d %s", code, raw)
	}
	var f struct{ ID, Code, URL, State string }
	s.call("POST", "/connect", map[string]string{"platform": "youtube"}, &f)
	if f.Code != "ABCD-EFGH" || f.URL == "" {
		t.Fatalf("%+v", f)
	}
	poll := func() (state, raw string) {
		s.m.mu.Lock()
		if x := s.m.flows[f.ID]; x != nil {
			x.last = time.Time{}
		}
		s.m.mu.Unlock()
		_, raw = s.raw("GET", "/connect/"+f.ID, nil)
		var a struct{ State string }
		_ = json.Unmarshal([]byte(raw), &a)
		return a.State, raw
	}
	if st, raw := poll(); st != "pending" {
		t.Fatal(raw)
	}
	w.set(func() { w.yes = true })
	if st, raw := poll(); st != "done" || !strings.Contains(raw, "Canal Uno") || strings.Contains(raw, "secret") {
		t.Fatal(raw)
	}
	acc := s.m.st.Accounts[0]
	var d DestinationView
	if code := s.call("POST", "/destinations", map[string]any{"name": "YouTube", "platform": "x", "url": "", "account": acc.ID}, &d); code != 201 || d.Platform != "youtube" {
		t.Fatalf("%d %+v", code, d)
	}
	if code := s.call("DELETE", "/accounts/"+acc.ID, nil, nil); code != 409 {
		t.Fatalf("an account in use was deleted: %d", code)
	}
	b := s.broadcast(Broadcast{Name: "Canal", Title: "Noticias <hoy>", Description: "Uno\ndos", Privacy: "unlisted", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID}}})
	where, err := s.m.address(t.Context(), b.ID, d.ID)
	if err != nil || where.address() != "rtmps://a.example/live2/yt-key-secret" {
		t.Fatalf("%v %v", where, err)
	}
	if w.title != "Noticias hoy" || s.m.st.Destinations[0].Stream != "stream1" {
		t.Fatalf("title %q, state %+v", w.title, s.m.st.Destinations)
	}
	// A cut connection goes on in the same live video, also after the agent starts again.
	if _, err := s.m.address(t.Context(), b.ID, d.ID); err != nil || w.did("POST /tube/liveBroadcasts ") != 1 {
		t.Fatalf("%v: %v", err, w.asked)
	}
	r := s.onAir(b, d)
	s.m.follow()
	if l := r.looks[d.ID]; l.Viewers != 7 || l.Health != "bad" || len(l.Issues) != 1 || !strings.Contains(l.Watch, "live1") {
		t.Fatalf("%+v", l)
	}
	b.Title = "Deportes"
	if code := s.call("PUT", "/broadcasts/"+b.ID, b.Broadcast, nil); code != 200 {
		t.Fatal(code)
	}
	s.m.follow()
	if w.title != "Deportes" {
		t.Fatalf("title %q", w.title)
	}
	// It ended there: another opens.
	w.set(func() { w.life = "complete" })
	s.m.askNow(b.ID)
	s.m.follow()
	if _, err := s.m.address(t.Context(), b.ID, d.ID); err != nil || w.did("POST /tube/liveBroadcasts ") != 2 || w.did("POST /tube/liveStreams") != 1 {
		t.Fatalf("%v: %v", err, w.asked)
	}
	s.m.ended(b.ID, d.ID)
	if w.did("POST /tube/liveBroadcasts/transition complete") != 1 || len(s.m.st.Posts) != 0 {
		t.Fatalf("%v", w.asked)
	}
	// The person withdraws the permission.
	w.set(func() { w.refuse = "Token has been revoked" })
	s.m.web.tokens = map[string]googleToken{}
	if _, err := s.m.address(t.Context(), b.ID, d.ID); err == nil || !s.m.st.Accounts[0].Broken {
		t.Fatalf("%v %+v", err, s.m.st.Accounts)
	}
	_, all := s.raw("GET", "", nil)
	for _, secret := range []string{"refresh-secret", "app-secret", "yt-key-secret"} {
		if strings.Contains(all, secret) {
			t.Errorf("%s leaves in the overview", secret)
		}
	}
	open, _ := json.Marshal(s.m.Export(false))
	if bytes.Contains(open, []byte("-secret")) {
		t.Errorf("a secret leaves in the file: %s", open)
	}
	other := newSuite(t, t.TempDir(), nil)
	sec := &configbundle.Section{}
	var late []configbundle.Step
	other.m.Plan(open, configbundle.Options{}, sec, nil, &late)
	if len(sec.Errors) > 0 || late[0]() != nil || !other.m.st.Accounts[0].Broken {
		t.Fatalf("on another node the account must be connected again: %+v %+v", sec, other.m.st.Accounts)
	}
}

func TestFacebook(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	w := newWorld(t, s)
	code, raw := s.raw("POST", "/accounts/token", map[string]string{"token": "page-secret"})
	if code != 201 || !strings.Contains(raw, "Página") || strings.Contains(raw, "page-secret") {
		t.Fatalf("%d %s", code, raw)
	}
	acc := s.m.st.Accounts[0]
	var p struct{ Pages []CrossPage }
	s.call("GET", "/accounts/"+acc.ID+"/pages", nil, &p)
	if len(p.Pages) != 1 || p.Pages[0].ID != "200" {
		t.Fatalf("%+v", p)
	}
	var d DestinationView
	s.call("POST", "/destinations", map[string]any{"name": "Facebook", "platform": "facebook", "url": "", "account": acc.ID, "crosspost": []CrossPage{{ID: "200", Name: "Otra página", Post: true}}}, &d)
	b := s.broadcast(Broadcast{Name: "Canal", Title: "Misa", Source: Source{"service", "uno"}, Targets: []Target{{ID: d.ID, Title: "Misa en Facebook"}}})
	where, err := s.m.address(t.Context(), b.ID, d.ID)
	if err != nil || where.address() != "rtmps://f.example:443/rtmp/FB-555-secret?s_bl=1&a=b" || w.title != "Misa en Facebook" {
		t.Fatalf("%v %v %q", where, err, w.title)
	}
	if w.did(`POST /graph/555 [{"page_id":"200","action":"enable_crossposting_and_create_post"}]`) != 1 {
		t.Fatalf("%v", w.asked)
	}
	r := s.onAir(b, d)
	s.m.follow()
	if l := r.looks[d.ID]; l.Viewers != 12 || len(l.Crossed) != 1 || l.Watch != "https://www.facebook.com/100/videos/555" {
		t.Fatalf("%+v", l)
	}
	// Facebook takes eight hours: a little before, another live video goes on.
	s.m.quiet(func(st *state) { st.Posts[0].At = time.Now().Add(-8 * time.Hour) })
	s.m.askNow(b.ID)
	s.m.follow()
	if _, err := s.m.address(t.Context(), b.ID, d.ID); err != nil || w.n != 2 || w.did("POST /graph/555 true") != 1 {
		t.Fatalf("%v: %v", err, w.asked)
	}
}

func TestPlatformsErrorsCarryNoToken(t *testing.T) {
	s := newSuite(t, t.TempDir(), nil)
	s.m.web.graph = "http://127.0.0.1:1"
	err := s.m.platform(platformFacebook).(facebook).call(t.Context(), "GET", "/me", "page-secret", url.Values{}, nil)
	if err == nil || strings.Contains(err.Error(), "page-secret") {
		t.Fatal(err)
	}
}
