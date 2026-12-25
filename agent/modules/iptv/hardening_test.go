package iptv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/module"
)

// freshGuesses gives a test a limiter of its own: the module's is shared by the whole process.
func freshGuesses(t *testing.T) {
	old := guesses
	guesses = auth.NewLimiter(10, time.Second, 2*time.Minute)
	t.Cleanup(func() { guesses = old })
}

func TestEveryTSConnectionIsAScreenAndCanBeCut(t *testing.T) {
	s := newScreens()
	sub := Subscriber{ID: 7, Username: "ana"}
	cut := 0
	for i := 0; i < 20; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		context.AfterFunc(ctx, func() {})
		if _, ok := s.acquire(sub, 2, "noticias", "10.0.0.2", "device:1", "ts", func() { cut++; cancel() }); !ok {
			t.Fatal("a TV that opens its channel again takes its own oldest place")
		}
	}
	if cut != 18 || s.count(7) != 2 {
		t.Fatalf("%d cut, %d counted: a plan of 2 plays 2", cut, s.count(7))
	}
	if _, ok := s.acquire(sub, 2, "noticias", "10.0.0.3", "device:2", "ts", func() {}); ok {
		t.Fatal("another TV beyond the plan")
	}
	s.kick(7)
	if cut != 20 {
		t.Fatalf("cutting the account left %d playing", 20-cut)
	}
}

func TestPlayersThatShareAScreenByTurnsAreStopped(t *testing.T) {
	for _, who := range []string{"10.0.0.2", "device:1"} {
		s := newScreens()
		now := time.Unix(1_000_000, 0)
		s.now = func() time.Time { return now }
		sub := Subscriber{ID: 7, Username: "ana"}
		open := func(ch string) bool {
			now = now.Add(time.Second)
			_, ok := s.acquire(sub, 1, ch, "10.0.0.2", who, "hls", nil)
			return ok
		}
		refused := 0
		for i := 0; i < 60; i++ {
			for _, ch := range []string{"a", "b"} {
				if !open(ch) {
					refused++
				}
			}
		}
		if refused < 40 {
			t.Fatalf("%s: two channels at once with one screen: %d of 120 refused", who, refused)
		}
	}
	// A person going back and forth, and one running through the whole lineup, never notice.
	s := newScreens()
	now := time.Unix(1_000_000, 0)
	s.now = func() time.Time { return now }
	for i := 0; i < 40; i++ {
		ch := []string{"a", "b"}[i%2]
		for seg := 0; seg < 4; seg++ {
			now = now.Add(2 * time.Second)
			if _, ok := s.acquire(Subscriber{ID: 7}, 1, ch, "10.0.0.2", "device:1", "hls", nil); !ok {
				t.Fatalf("going back to %s was refused (change %d)", ch, i)
			}
		}
	}
	for i := 0; i < 100; i++ {
		now = now.Add(300 * time.Millisecond)
		if _, ok := s.acquire(Subscriber{ID: 8}, 1, "canal-"+itoa(i), "10.0.0.2", "device:2", "hls", nil); !ok {
			t.Fatalf("zapping was refused at channel %d", i)
		}
	}
}

func TestOwnAccountDoesNotBuyMoreGuesses(t *testing.T) {
	freshGuesses(t)
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	h := m.Handler()
	limited := 0
	for i := 0; i < 40; i++ {
		if i%9 == 8 {
			if w := get(t, h, "/player_api.php?username="+sub.Username+"&password=clave-segura", "10.0.0.9"); w.Code != 200 {
				t.Fatalf("a subscriber whose login is remembered must get in while its address waits: %d", w.Code)
			}
		}
		if w := get(t, h, "/player_api.php?username=victima&password=intento-"+itoa(i), "10.0.0.9"); w.Code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited < 20 {
		t.Fatalf("only %d of 40 guesses were stopped", limited)
	}
}

func TestDeviceLoginIsChargedToTheAddress(t *testing.T) {
	freshGuesses(t)
	m, _ := newModule(t)
	h := m.Handler()
	limited := 0
	for d := 0; d < 6; d++ {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/nodo/v1/equipos", strings.NewReader(`{"tipo":"android_tv","installId":"instalacion-`+itoa(d)+`"}`))
		r.RemoteAddr = "10.0.0.9:1"
		h.ServeHTTP(w, r)
		var st DeviceStatus
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Token == "" {
			t.Fatalf("register: %d %s", w.Code, w.Body)
		}
		for i := 0; i < 4; i++ {
			w, r := httptest.NewRecorder(), httptest.NewRequest("POST", "/nodo/v1/equipo/acceso", strings.NewReader(`{"username":"victima","password":"intento-`+itoa(d*10+i)+`"}`))
			r.RemoteAddr = "10.0.0.9:1"
			r.Header.Set("Authorization", "Bearer "+st.Token)
			if h.ServeHTTP(w, r); w.Code == http.StatusTooManyRequests {
				limited++
			}
		}
	}
	if limited < 10 {
		t.Fatalf("new devices gave %d fresh guesses of 24", 24-limited)
	}
}

func TestClientAddrBelievesOnlyTrustedProxies(t *testing.T) {
	for _, c := range []struct{ peer, xff, want string }{
		{"127.0.0.1:1", "198.51.100.7", "198.51.100.7"},
		{"127.0.0.1:1", "8.8.8.8, 198.51.100.7", "198.51.100.7"}, // the first is what the client wrote
		{"127.0.0.1:1", "", "127.0.0.1"},
		{"127.0.0.1:1", "not an address", "127.0.0.1"},
		{"10.0.0.5:1", "198.51.100.7", "198.51.100.7"},            // listed
		{"127.0.0.1:1", "198.51.100.7, 10.0.0.5", "198.51.100.7"}, // two proxies in a row
		{"10.0.0.6:1", "198.51.100.7", "10.0.0.6"},                // a subscriber with a private address
		{"203.0.113.9:1", "198.51.100.7", "203.0.113.9"},          // from outside
		{"[2001:db8::1]:1", "198.51.100.7", "2001:db8::1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientAddr(r, []string{"10.0.0.5/32"}); got != c.want {
			t.Errorf("%s with %q: %s, want %s", c.peer, c.xff, got, c.want)
		}
	}
}

func TestABlockIsNotAvoidedWithAMadeUpHeader(t *testing.T) {
	m, _ := newModule(t)
	m.blocks.set(Blocks{IPs: []string{"198.51.100.7"}})
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.5:1"
	r.Header.Set("X-Forwarded-For", "8.8.8.8, 198.51.100.7")
	w := httptest.NewRecorder()
	if m.Handler().ServeHTTP(w, r); w.Code != http.StatusForbidden {
		t.Fatalf("%d", w.Code)
	}
}

func TestStreamsEndWithTheDeviceAndTheTerm(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 3)
	d, err := m.store.Preset("02:00:00:00:00:01", DeviceConfig{SubscriberID: sub.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.db.Exec(`UPDATE devices SET state = ? WHERE id = ?`, DevEnabled, d.ID); err != nil {
		t.Fatal(err)
	}
	var tv, other int
	open := func() {
		tv, other = 0, 0
		m.screens.acquire(sub, 3, "canal-local", "10.0.0.2", deviceViewer(d.ID), "ts", func() { tv++ })
		m.screens.acquire(sub, 3, "canal-local", "10.0.0.3", "10.0.0.3", "ts", func() { other++ })
	}
	open()
	if m.cutEnded(); tv+other != 0 {
		t.Fatal("a round cut streams that are fine")
	}
	radio, done := m.listeners.add(context.Background(), d.ID, listenRadio, maxRadios)
	defer done()
	w, r := httptest.NewRecorder(), httptest.NewRequest("DELETE", "/", nil)
	r.SetPathValue("id", itoa(int(d.ID)))
	if m.deleteDevice(w, r); w.Code != http.StatusNoContent || tv != 1 || other != 0 || radio.Err() == nil {
		t.Fatalf("revoking one TV: %d, cut %d, others %d, radio %v", w.Code, tv, other, radio.Err())
	}
	m.screens.kick(sub.ID)
	open()
	sub.ExpiresAt = m.store.now().Add(time.Hour).Unix()
	if sub, err = m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	later := m.store.now().Add(2 * time.Hour)
	m.store.now = func() time.Time { return later }
	if m.cutEnded(); tv != 1 || other != 1 {
		t.Fatalf("the term ended: %d and %d", tv, other)
	}
}

func TestADeviceHoldsFewLongAnswers(t *testing.T) {
	var l listeners
	first, _ := l.add(context.Background(), 1, listenRadio, 2)
	second, done := l.add(context.Background(), 1, listenRadio, 2)
	events, _ := l.add(context.Background(), 1, listenEvents, 2)
	third, _ := l.add(context.Background(), 1, listenRadio, 2)
	if first.Err() == nil || second.Err() != nil || third.Err() != nil || events.Err() != nil {
		t.Fatal("past the limit the oldest of its kind ends")
	}
	done()
	if l.kick(1, listenRadio); third.Err() == nil || events.Err() != nil || len(l.open[1]) != 1 {
		t.Fatal("kick ends one kind")
	}
}

func TestAFullWaitingListKeepsTheTVBeingInstalled(t *testing.T) {
	m, _ := newModule(t)
	reg := func(id, ip string) (Device, error) {
		d, _, err := m.store.Register(Registration{InstallID: id, Kind: "android_tv"}, ip)
		return d, err
	}
	tv, err := reg("la-tele-del-salon", "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxPending+20; i++ {
		if _, err := reg("relleno-"+itoa(i), "203.0.113.9"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := m.store.Device(tv.ID); err != nil {
		t.Fatal("a flood from one address pushed out somebody else's TV")
	}
	if _, err := reg("otra-tele", "10.0.0.3"); err != nil {
		t.Fatalf("a new TV cannot register: %v", err)
	}
	var n int
	if _ = m.store.db.QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n); n > maxPending {
		t.Fatalf("%d devices waiting", n)
	}
}

func TestAResellerCannotUndoTheOperator(t *testing.T) {
	m, _ := newModule(t)
	pkg := seed(t, m, 1).PackageID
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", Packages: []ResellerPackage{{ID: pkg, Credits: 1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 50, "", "sara"); err != nil {
		t.Fatal(err)
	}
	line, err := m.store.Sell("pedro", Sale{Username: "linea-1", Password: "clave-segura-1", PackageID: pkg, Term: Term{Months: 1}})
	if err != nil {
		t.Fatal(err)
	}
	api := resellerAPI(t, m)
	path := "/api/v1/iptv/reseller/lines/" + itoa(int(line.ID))
	state := func(s string) int { return api("pedro", "PUT", path, map[string]any{"name": "x", "state": s}, nil) }
	for _, s := range []string{StateCut, StateCut, StateActive} {
		if state(s) != 200 {
			t.Fatal("a reseller pauses and resumes its own line")
		}
	}
	operator := func(s string) {
		v, _ := m.store.Subscriber(line.ID)
		v.State = s
		if _, err := m.store.UpdateSubscriber(v); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{StateCut, StateGone, StatePending} {
		if operator(s); state(StateActive) != http.StatusConflict {
			t.Errorf("the reseller undid the operator's %q", s)
		}
		if s == StatePending {
			continue
		}
		if _, err := m.store.Extend("pedro", line.ID, Term{Months: 1}, 0); !errors.Is(err, ErrOperatorLine) {
			t.Errorf("renewing over %q: %v", s, err)
		}
	}
	operator(StateActive)
	me, _ := m.store.Reseller("pedro")
	if me.Credits != 49 {
		t.Fatalf("refused renewals took credits: %d", me.Credits)
	}
	me.Disabled = true
	if _, err := m.store.PutReseller(me); err != nil {
		t.Fatal(err)
	}
	if state(StateCut) != http.StatusConflict || api("pedro", "DELETE", path, nil, nil) != http.StatusConflict ||
		api("pedro", "POST", path+"/password", map[string]string{"password": "otra-clave-22"}, nil) != http.StatusConflict {
		t.Error("a reseller that is off still changes lines")
	}
}

func TestMovingToADearerPackageChargesTheTimeLeft(t *testing.T) {
	m, _ := newModule(t)
	base := seed(t, m, 1).PackageID
	full, err := m.store.PutPackage(Package{Name: "Completo", Screens: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.PutReseller(Reseller{Username: "pedro", Packages: []ResellerPackage{{ID: base, Credits: 1}, {ID: full.ID, Credits: 10}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.TopUp("pedro", 1000, "", "sara"); err != nil {
		t.Fatal(err)
	}
	credits := func() int64 { r, _ := m.store.Reseller("pedro"); return r.Credits }
	line, err := m.store.Sell("pedro", Sale{Username: "linea-1", Password: "clave-segura-1", PackageID: base, Term: Term{Months: 36}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Extend("pedro", line.ID, Term{Months: 1}, full.ID); err != nil || credits() != 1000-370 {
		t.Fatalf("37 months of the dear package cost %d (%v), not 370", 1000-credits(), err)
	}
	if _, err := m.store.Extend("pedro", line.ID, Term{Months: 1}, base); err != nil || credits() != 1000-371 {
		t.Fatalf("going back to the cheap one gives nothing back and charges its month: %d (%v)", 1000-credits(), err)
	}
}

func TestTheRelayNeverNamesTheServerNorServesPages(t *testing.T) {
	w := httptest.NewRecorder()
	m, _ := newModule(t)
	_, err := relayClient.Get("http://169.254.1.1/player_api.php?username=ana&password=hunter2")
	if m.relayFailed(w, "srv", err); err == nil || strings.Contains(w.Body.String(), "hunter2") || strings.Contains(w.Body.String(), "169.254") {
		t.Fatalf("%v: %s", err, w.Body)
	}
	for ct, want := range map[string]string{"text/html": "application/octet-stream", "": "application/octet-stream", "application/javascript": "application/octet-stream",
		"video/mp2t": "video/mp2t", "image/png; charset=x": "image/png", "audio/aac": "audio/aac"} {
		if got := relayType(ct); got != want {
			t.Errorf("%q: %q", ct, got)
		}
	}
	for host, want := range map[string]bool{"10.0.0.5": true, "192.168.1.9": true, "203.0.113.9": false, "": false} {
		if got := relayPrivate(context.WithValue(context.Background(), relayFrom{}, host)); got != want {
			t.Errorf("a server at %q may lead inside: %v", host, got)
		}
	}
	if !refusedLogin(200, []byte(`{"user_info":{"auth":0}}`)) || refusedLogin(200, []byte(`{"user_info":{"auth":1}}`)) || refusedLogin(200, []byte(`[]`)) || !refusedLogin(401, nil) {
		t.Error("refused logins are not told apart")
	}
}

func TestAStationDoesNotLeadToThisMachine(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Content-Type", "audio/mpeg") }))
	defer inside.Close()
	addr := strings.TrimPrefix(inside.URL, "http://")
	for host, ok := range map[string]bool{"radio.example": false, "203.0.113.9": false, "127.0.0.1": true, "localhost": true, "::1": true} {
		err := radioDial(context.WithValue(context.Background(), stationHost{}, host), "tcp", addr, nil)
		if (err == nil) != ok {
			t.Errorf("a station at %s: %v", host, err)
		}
	}
	if radioDial(context.Background(), "tcp", "169.254.169.254:80", nil) == nil {
		t.Error("link-local let through")
	}
}

func TestSeeingATVDoesNotWakeTheOthers(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	gen := m.store.gen.Load()
	m.store.Touch(1, "10.0.0.2")
	m.store.SetAppVersion(1, "1.0")
	_, _ = m.store.Seen(sub.ID, "10.0.0.2")
	if m.store.gen.Load() != gen {
		t.Fatal("bookkeeping counted as a change every TV must look at")
	}
}

func TestOnlyAnAdministratorReadsTheAddressesWithKeys(t *testing.T) {
	m, _ := newModule(t)
	c := m.config()
	c.Alerts.Webhook = "https://hooks.example/services/llave-del-aviso"
	c.GuideSources = []string{"https://ana:clave-guia@guia.example/epg.xml"}
	if _, err := m.setConfig(c); err != nil {
		t.Fatal(err)
	}
	read := func(role string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/iptv/config", nil)
		m.getConfig(w, r.WithContext(module.WithRole(r.Context(), role)))
		return w.Body.String()
	}
	for _, role := range []string{"support", "operator", "custom:turno"} {
		if got := read(role); strings.Contains(got, "llave-del-aviso") || strings.Contains(got, "clave-guia") || !strings.Contains(got, "guia.example") {
			t.Errorf("%s reads %s", role, got)
		}
	}
	if got := read("admin"); !strings.Contains(got, "llave-del-aviso") || !strings.Contains(got, "clave-guia") {
		t.Error("the administrator edits what is stored, so it reads it whole")
	}
	if m.config().GuideSources[0] != c.GuideSources[0] {
		t.Error("reading the settings changed them")
	}
}
