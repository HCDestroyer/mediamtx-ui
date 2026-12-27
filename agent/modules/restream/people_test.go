package restream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/configbundle"
	"nodo/agent/internal/module"
)

// town are the accounts of a panel; the first one is its administrator.
type town struct {
	names []string
	gone  []func(string)
}

func (p *town) Has(name string) bool         { return slices.Contains(p.names, name) }
func (p *town) OnRemove(f func(name string)) { p.gone = append(p.gone, f) }
func (p *town) Chief() string {
	if len(p.names) == 0 {
		return ""
	}
	return p.names[0]
}

func (p *town) leave(name string) {
	p.names = slices.DeleteFunc(p.names, func(n string) bool { return n == name })
	for _, f := range p.gone {
		f(name)
	}
}

func newTown(t *testing.T) (*suite, *town) {
	p := &town{names: []string{"jefe", "ana", "beto"}}
	return newSuiteOf(t, t.TempDir(), nil, p), p
}

// as makes what follows be asked by somebody.
func (s *suite) as(who string) *suite {
	s.who, s.admin = who, who == "jefe" || who == "otrojefe"
	return s
}

type overviewOf struct {
	Broadcasts   []BroadcastView
	Destinations []DestinationView
	Accounts     struct{ List []AccountView }
	Foreign      []Foreign
}

func (s *suite) look() (o overviewOf) { s.t.Helper(); s.call("GET", "", nil, &o); return o }

func (s *suite) place(name string) (d DestinationView) {
	s.t.Helper()
	if code := s.call("POST", "/destinations", map[string]string{"name": name, "platform": "twitch", "url": "rtmp://private.example/live", "key": "the-secret-key-of-" + s.who}, &d); code != 201 {
		s.t.Fatalf("destination: %d", code)
	}
	return d
}

func to(name string, ids ...string) map[string]any {
	list := []Target{}
	for _, id := range ids {
		list = append(list, Target{ID: id})
	}
	return map[string]any{"name": name, "source": Source{"service", "uno"}, "targets": list}
}

func (s *suite) lend(id string, people ...string) int {
	return s.call("PUT", "/destinations/"+id+"/people", map[string]any{"people": people}, nil)
}

func TestNobodyReachesWhatIsOfAnother(t *testing.T) {
	s, _ := newTown(t)
	s.as("ana")
	d := s.place("Página de Ana")
	var b BroadcastView
	if code := s.call("POST", "/broadcasts", to("Programa de Ana", d.ID), &b); code != 201 || b.Owner != "" {
		t.Fatalf("%d %+v", code, b)
	}
	if o := s.look(); len(o.Broadcasts) != 1 || len(o.Destinations) != 1 || len(o.Foreign) != 0 {
		t.Fatalf("hers: %+v", o)
	}
	for _, who := range []string{"beto", "jefe"} {
		s.as(who)
		if o := s.look(); len(o.Broadcasts)+len(o.Destinations)+len(o.Accounts.List) != 0 {
			t.Fatalf("%s sees %+v", who, o)
		}
		for _, x := range []struct {
			method, path string
			body         any
			code         int
		}{
			{"PUT", "/destinations/" + d.ID, map[string]string{"name": "Mía", "platform": "twitch", "url": "rtmp://thief.example/live"}, 404},
			{"PUT", "/destinations/" + d.ID + "/people", map[string]any{"people": []string{who, "beto"}}, 404},
			{"POST", "/broadcasts", to("Con lo ajeno", d.ID), 400},
			{"PUT", "/broadcasts/" + b.ID, to("Mío", d.ID), 404},
			{"POST", "/broadcasts/" + b.ID + "/start", nil, 404},
			{"PUT", "/broadcasts/" + b.ID + "/targets/" + d.ID, map[string]bool{"off": true}, 404},
			{"GET", "/broadcasts/" + b.ID + "/picture", nil, 404},
			{"GET", "/broadcasts/" + b.ID + "/stats", nil, 404},
			{"POST", "/broadcasts/" + b.ID + "/studios", nil, 404},
		} {
			if code, raw := s.raw(x.method, x.path, x.body); code != x.code {
				t.Errorf("%s: %s %s: %d %s", who, x.method, x.path, code, raw)
			}
		}
		// What comes in the body does not make anybody the owner.
		var mine DestinationView
		s.call("POST", "/destinations", map[string]any{"name": "Otra", "platform": "twitch", "url": "rtmp://x.example/live", "owner": "ana", "shared": []string{"ana"}}, &mine)
		if i, _ := s.m.st.destination(mine.ID); s.m.st.Destinations[i].Owner != who || s.m.st.Destinations[i].Shared != nil {
			t.Errorf("%+v", s.m.st.Destinations[i])
		}
	}
	s.as("beto")
	for _, path := range []string{"/broadcasts/" + b.ID, "/destinations/" + d.ID} {
		if code := s.call("DELETE", path, nil, nil); code != 404 {
			t.Errorf("deleted by another: %d", code)
		}
	}
	if code, _ := s.raw("POST", "/broadcasts/"+b.ID+"/stop", nil); code != 404 {
		t.Errorf("stopped by another: %d", code)
	}
	if _, raw := s.raw("GET", "", nil); strings.Contains(raw, "Ana") || strings.Contains(raw, "private.example") {
		t.Errorf("beto reads what is of ana: %s", raw)
	}
	// An administrator knows it exists, and may stop it and take it away.
	s.as("jefe")
	_, raw := s.raw("GET", "", nil)
	if o := s.look(); len(o.Foreign) != 3 || o.Foreign[0].Kind != "broadcast" || o.Foreign[0].Owner != "ana" || strings.Contains(raw, "private.example") || strings.Contains(raw, "secret") {
		t.Fatalf("%s", raw)
	}
	s.as("ana").call("POST", "/broadcasts/"+b.ID+"/start", nil, nil)
	if code, _ := s.as("jefe").raw("POST", "/broadcasts/"+b.ID+"/stop", nil); code != 204 || s.m.st.Broadcasts[0].Live {
		t.Fatalf("stop: %d", code)
	}
	if code := s.call("DELETE", "/destinations/"+d.ID, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if o := s.as("ana").look(); len(o.Destinations) != 0 || len(o.Broadcasts[0].Targets) != 0 {
		t.Fatalf("%+v", o)
	}
	if code := s.as("jefe").call("DELETE", "/broadcasts/"+b.ID, nil, nil); code != 204 {
		t.Fatalf("delete the broadcast: %d", code)
	}
}

func TestLendingADestination(t *testing.T) {
	s, _ := newTown(t)
	s.as("ana")
	lent, own := s.place("Prestada"), s.place("Solo mía")
	if code, raw := s.raw("PUT", "/destinations/"+lent.ID+"/people", map[string]any{"people": []string{"nadie"}}); code != 400 || !strings.Contains(raw, "nobody") {
		t.Fatalf("%d %s", code, raw)
	}
	var v DestinationView
	if code := s.call("PUT", "/destinations/"+lent.ID+"/people", map[string]any{"people": []string{"beto", " beto ", "ana"}}, &v); code != 200 || !slices.Equal(v.Shared, []string{"beto"}) {
		t.Fatalf("%d %+v", code, v)
	}
	s.as("beto")
	o := s.look()
	if len(o.Destinations) != 1 || o.Destinations[0].Owner != "ana" || o.Destinations[0].URL != "" || o.Destinations[0].KeyHint != "" || o.Destinations[0].Shared != nil {
		t.Fatalf("%+v", o.Destinations)
	}
	if code := s.lend(lent.ID, "beto", "jefe"); code != 404 {
		t.Errorf("beto lends what is of ana: %d", code)
	}
	if code := s.call("PUT", "/destinations/"+lent.ID, map[string]any{"name": "x", "platform": "twitch", "url": "rtmp://thief.example/a"}, nil); code != 404 {
		t.Errorf("beto changes what is of ana: %d", code)
	}
	if code := s.call("DELETE", "/destinations/"+lent.ID, nil, nil); code != 404 {
		t.Errorf("beto deletes what is of ana: %d", code)
	}
	mine := s.place("De Beto")
	var both, only BroadcastView
	s.call("POST", "/broadcasts", to("Las dos", lent.ID, mine.ID), &both)
	s.call("POST", "/broadcasts", to("Solo la prestada", lent.ID), &only)
	s.call("POST", "/broadcasts/"+only.ID+"/start", nil, nil)
	// Its owner sees who sends to it, but not what goes with what is of beto.
	s.as("ana")
	o = s.look()
	i := slices.IndexFunc(o.Destinations, func(d DestinationView) bool { return d.ID == lent.ID })
	if len(o.Broadcasts) != 1 || o.Broadcasts[0].Owner != "beto" || len(o.Destinations[i].UsedBy) != 1 || o.Destinations[i].Others != 1 {
		t.Fatalf("%+v", o)
	}
	// She cannot put there one that beto may not use.
	if code := s.call("PUT", "/broadcasts/"+only.ID, to("x", lent.ID, own.ID), nil); code != 400 {
		t.Fatalf("a private destination in the broadcast of another: %d", code)
	}
	// Taken back, it leaves at once, and what sent only there stops.
	if code := s.lend(lent.ID); code != 200 {
		t.Fatal(code)
	}
	o = s.as("beto").look()
	if len(o.Destinations) != 1 || len(o.Broadcasts) != 2 || s.m.runners[only.ID] != nil {
		t.Fatalf("%+v", o)
	}
	for _, b := range o.Broadcasts {
		if b.Live || slices.ContainsFunc(b.Targets, func(x Target) bool { return x.ID == lent.ID }) {
			t.Errorf("it still sends to what is no longer lent: %+v", b.Broadcast)
		}
	}
}

func TestAStudioDoesNotReachFurtherThanItsPerson(t *testing.T) {
	s, _ := newTown(t)
	d := s.as("ana").place("Prestada")
	s.lend(d.ID, "beto")
	var server DestinationView
	s.call("POST", "/destinations", map[string]string{"name": "Servidor", "platform": "custom", "url": "rtmp://private.example/a"}, &server)
	s.lend(server.ID, "beto")
	var b BroadcastView
	s.as("beto").call("POST", "/broadcasts", to("De Beto", d.ID, server.ID), &b)
	var c, k struct{ Code, Key string }
	s.call("POST", "/broadcasts/"+b.ID+"/studios", nil, &c)
	s.studio("POST", "/pair", "", map[string]string{"code": c.Code}, &k)
	var v studioState
	s.studio("GET", "", k.Key, nil, &v)
	if len(v.Targets) != 2 || v.Targets[1].Own || v.Targets[1].URL != "" {
		t.Fatalf("the studio may change the server of ana: %+v", v.Targets)
	}
	if code := s.studio("PUT", "/targets/"+server.ID, k.Key, map[string]string{"name": "x", "url": "rtmp://thief.example/a"}, nil); code != 404 {
		t.Fatalf("%d", code)
	}
	if code := s.studio("POST", "/targets", k.Key, map[string]string{"name": "Del estudio", "url": "rtmp://studio.example/a"}, &v); code != 200 || len(v.Targets) != 3 || !v.Targets[2].Own {
		t.Fatalf("%d %+v", code, v.Targets)
	}
	if o := s.as("ana").look(); len(o.Broadcasts) != 0 {
		t.Fatalf("ana sees a broadcast with a server of beto: %+v", o.Broadcasts)
	}
	// One connected by ana to a broadcast of beto that she may run stops working when she no longer may.
	var shared BroadcastView
	s.as("beto").call("POST", "/broadcasts", to("Compartida", d.ID), &shared)
	s.as("ana").call("POST", "/broadcasts/"+shared.ID+"/studios", nil, &c)
	s.studio("POST", "/pair", "", map[string]string{"code": c.Code}, &k)
	if code := s.studio("POST", "/start", k.Key, nil, nil); code != 200 {
		t.Fatal(code)
	}
	own := s.as("beto").place("De Beto")
	s.call("PUT", "/broadcasts/"+shared.ID, to("Compartida", d.ID, own.ID), nil)
	if code := s.studio("GET", "", k.Key, nil, nil); code != 401 {
		t.Fatalf("the studio still runs it: %d", code)
	}
}

func (s *suite) connectYouTube(w *world) (code int, raw, flow string) {
	var f struct{ ID string }
	s.call("POST", "/connect", map[string]string{"platform": "youtube"}, &f)
	s.m.mu.Lock()
	s.m.flows[f.ID].last = time.Time{}
	s.m.mu.Unlock()
	w.set(func() { w.yes = true })
	code, raw = s.raw("GET", "/connect/"+f.ID, nil)
	return code, raw, f.ID
}

func TestAnAccountIsOnlyOfWhoeverConnectedIt(t *testing.T) {
	s, _ := newTown(t)
	w := newWorld(t, s)
	s.as("jefe").call("PUT", "/apps", map[string]any{"youtube": map[string]string{"id": "app", "secret": "app-secret"}}, nil)
	// Nobody picks up the connection somebody else started.
	var f struct{ ID string }
	s.as("ana").call("POST", "/connect", map[string]string{"platform": "youtube"}, &f)
	for _, who := range []string{"beto", "jefe"} {
		if code, raw := s.as(who).raw("GET", "/connect/"+f.ID, nil); code != 404 {
			t.Fatalf("%s: %d %s", who, code, raw)
		}
	}
	// The same channel connected by two people is two accounts.
	for _, who := range []string{"ana", "beto", "beto"} {
		if code, raw, _ := s.as(who).connectYouTube(w); code != 200 || !strings.Contains(raw, "done") {
			t.Fatalf("%s: %d %s", who, code, raw)
		}
	}
	if len(s.m.st.Accounts) != 2 {
		t.Fatalf("%+v", s.m.st.Accounts)
	}
	hers, his := s.as("ana").look().Accounts.List[0], s.as("beto").look().Accounts.List[0]
	if hers.ID == his.ID {
		t.Fatal("they share the account")
	}
	link := map[string]any{"name": "Canal", "platform": "youtube", "url": "", "account": hers.ID}
	for _, who := range []string{"beto", "jefe"} {
		if code := s.as(who).call("POST", "/destinations", link, nil); code != 400 {
			t.Errorf("%s publishes with the account of ana: %d", who, code)
		}
	}
	if code := s.as("beto").call("DELETE", "/accounts/"+hers.ID, nil, nil); code != 404 {
		t.Errorf("beto disconnects ana: %d", code)
	}
	// Google takes back the permission of the whole channel: not while another account here has it.
	if code := s.call("DELETE", "/accounts/"+his.ID, nil, nil); code != 204 || w.did("POST /google/revoke") != 0 {
		t.Errorf("%d %v", code, w.asked)
	}
	// An administrator takes it away with its destinations, closing what was open.
	var d DestinationView
	var b BroadcastView
	s.as("ana").call("POST", "/destinations", link, &d)
	s.call("POST", "/broadcasts", to("Programa", d.ID), &b)
	if _, err := s.m.address(t.Context(), b.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	if code := s.call("DELETE", "/accounts/"+hers.ID, nil, nil); code != 409 {
		t.Errorf("hers, in use: %d", code)
	}
	if code := s.as("jefe").call("DELETE", "/accounts/"+hers.ID, nil, nil); code != 204 {
		t.Errorf("by the administrator: %d", code)
	}
	if w.did("POST /tube/liveBroadcasts/transition complete") != 1 || w.did("POST /google/revoke") != 1 {
		t.Errorf("%v", w.asked)
	}
	if len(s.m.st.Accounts)+len(s.m.st.Destinations)+len(s.m.st.Broadcasts[0].Targets) != 0 {
		t.Errorf("%+v", s.m.st)
	}
}

func TestWhatWasEverybodysGoesToTheAdministrator(t *testing.T) {
	dir := t.TempDir()
	old := `{"destinations":[{"id":"d1","name":"Vieja","platform":"twitch","url":"rtmp://a.example/x","key":"k"},{"id":"d2","name":"Cruzada","platform":"facebook","url":"","account":"a1","crosspost":[{"id":"2","name":"Otra"}]}],
	"broadcasts":[{"id":"b1","name":"Canal","source":{"kind":"service","id":"uno"},"targets":[{"id":"d1"},{"id":"d2"}],"quality":{"mode":"auto"},"live":true}],
	"accounts":[{"id":"a1","platform":"facebook","name":"P","ref":"1","token":"t"}],"studios":[{"id":"s1","name":"E","broadcast":"b1","hash":"x"}]}`
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, historyFile), []byte(`[{"id":"h1","broadcast":"b1","name":"Canal"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &town{} // the panel has no account yet
	s := newSuiteOf(t, dir, nil, p)
	if o := s.as("").look(); len(o.Destinations) != 2 {
		t.Fatalf("%+v", o)
	}
	p.names = []string{"jefe", "ana"}
	s.as("otrojefe").who = "api-token" // the server's token acts for the administrator
	if o := s.look(); len(o.Destinations) != 2 || len(o.Accounts.List) != 1 || len(o.Broadcasts) != 1 || !o.Broadcasts[0].Live || len(o.Foreign) != 0 {
		t.Fatalf("%+v", o)
	}
	if o := s.as("ana").look(); len(o.Destinations)+len(o.Accounts.List)+len(o.Broadcasts) != 0 {
		t.Fatalf("%+v", o)
	}
	var h struct{ Sessions []Session }
	if s.call("GET", "/history", nil, &h); len(h.Sessions) != 0 {
		t.Fatalf("%+v", h)
	}
	if s.as("jefe").call("GET", "/history", nil, &h); len(h.Sessions) != 1 || len(s.m.st.Studios) != 1 {
		t.Fatalf("%+v %+v", h, s.m.st.Studios)
	}
	if again := newSuiteOf(t, dir, nil, p); again.m.st.Destinations[0].Owner != "jefe" || !again.m.st.Apps.Facebook.Crosspost {
		t.Fatalf("it is not on disk: %+v", again.m.st)
	}
}

func TestADeletedPersonLeavesNothing(t *testing.T) {
	s, p := newTown(t)
	w := newWorld(t, s)
	s.as("jefe").call("PUT", "/apps", map[string]any{"youtube": map[string]string{"id": "app", "secret": "x"}}, nil)
	jefe := s.place("Del jefe")
	s.lend(jefe.ID, "ana", "beto")
	s.as("ana").connectYouTube(w)
	hers := s.place("De Ana")
	s.lend(hers.ID, "beto")
	var b, c BroadcastView
	s.call("POST", "/broadcasts", to("De Ana", hers.ID, jefe.ID), &b)
	s.call("POST", "/broadcasts/"+b.ID+"/start", nil, nil)
	s.as("beto").call("POST", "/broadcasts", to("De Beto", hers.ID, jefe.ID), &c)
	p.leave("ana")
	p.names = append(p.names, "ana") // another person gets the name
	if o := s.as("ana").look(); len(o.Destinations)+len(o.Accounts.List)+len(o.Broadcasts) != 0 {
		t.Fatalf("the new one finds %+v", o)
	}
	var h struct{ Sessions []Session }
	if s.call("GET", "/history", nil, &h); len(h.Sessions) != 0 {
		t.Fatalf("%+v", h)
	}
	if o := s.as("beto").look(); len(o.Broadcasts) != 1 || len(o.Broadcasts[0].Targets) != 1 || len(o.Destinations) != 1 {
		t.Fatalf("%+v", o)
	}
	s.m.closed.Wait()
	if w.did("POST /google/revoke") != 1 {
		t.Fatalf("%v", w.asked)
	}
}

func TestTheFileOfAnAdministratorDoesNotOpenThePagesOfOthers(t *testing.T) {
	s, p := newTown(t)
	s.as("ana")
	newWorld(t, s)
	if code, raw := s.raw("POST", "/accounts/token", map[string]string{"token": "page-token-ana"}); code != 201 {
		t.Fatal(raw)
	}
	hers := s.place("De Ana")
	var hb BroadcastView
	s.call("POST", "/broadcasts", to("Programa de Ana", hers.ID), &hb)
	his := s.as("jefe").place("Del jefe")
	file, _ := json.Marshal(s.m.ExportFor("jefe", true))
	if text := string(file); strings.Contains(text, "page-token-ana") || strings.Contains(text, "the-secret-key-of-ana") || !strings.Contains(text, "the-secret-key-of-jefe") {
		t.Fatalf("%s", text)
	}
	bring := func(m *Module, text, actor string, replace bool) *configbundle.Section {
		t.Helper()
		sec := &configbundle.Section{}
		var late []configbundle.Step
		m.Plan([]byte(text), configbundle.Options{Actor: actor, Replace: replace}, sec, nil, &late)
		if len(sec.Errors) > 0 {
			t.Fatalf("%v", sec.Errors)
		}
		if err := late[0](); err != nil {
			t.Fatal(err)
		}
		return sec
	}
	// A file retouched to say that everything is of the administrator, or lent to them, changes nothing of hers.
	before, _ := json.Marshal(s.m.st)
	forged := strings.ReplaceAll(string(file), `"owner":"ana"`, `"owner":"jefe","shared":["jefe"]`)
	bring(s.m, forged, "jefe", true)
	if after, _ := json.Marshal(s.m.st); string(after) != string(before) {
		t.Fatalf("before %s\nafter  %s", before, after)
	}
	// On another server, what is of somebody who is not there is of whoever brings it, without what opens it.
	other := newSuiteOf(t, t.TempDir(), nil, &town{names: []string{"nuevo"}})
	bring(other.m, string(file), "nuevo", false)
	o := other.as("nuevo").look()
	if len(o.Destinations) != 2 || len(o.Accounts.List) != 1 || !o.Accounts.List[0].Broken || len(o.Broadcasts) != 1 {
		t.Fatalf("%+v", o)
	}
	i, _ := other.m.st.destination(hers.ID)
	j, _ := other.m.st.destination(his.ID)
	if other.m.st.Destinations[i].Key != "" || other.m.st.Destinations[j].Key == "" {
		t.Fatalf("%+v", other.m.st.Destinations)
	}
	// A person deleted by the same file does not come back through it.
	sec := &configbundle.Section{}
	var late []configbundle.Step
	s.m.Plan([]byte(`{"destinations":[],"broadcasts":[]}`), configbundle.Options{Actor: "jefe"}, sec, nil, &late)
	p.leave("ana")
	if err := late[0](); err != nil {
		t.Fatal(err)
	}
	if len(s.m.st.Accounts) != 0 || len(s.m.st.Destinations) != 1 || len(s.m.st.Broadcasts) != 0 {
		t.Fatalf("%+v", s.m.st)
	}
}

func TestFacebookIsAskedOnlyForWhatIsUsed(t *testing.T) {
	var scope string
	f := facebook{newWeb(), App{ID: "1", Secret: "2"}}
	srv := newRecorder(t, func(r *http.Request) { scope = r.FormValue("scope") }, `{"code":"c","user_code":"U"}`, 200)
	f.graph = srv
	if _, err := f.connect(t.Context()); err != nil || scope != "pages_show_list,pages_read_engagement,pages_manage_posts" {
		t.Fatalf("%v %q", err, scope)
	}
	f.app.Crosspost = true
	if _, err := f.connect(t.Context()); err != nil || !strings.HasSuffix(scope, ",publish_video") {
		t.Fatalf("%v %q", err, scope)
	}
	// A page that does not let Nodo read how the video goes is not a reason to cut it.
	f.graph = newRecorder(t, func(*http.Request) {}, `{"error":{"code":200,"message":"requires publish_video"}}`, 403)
	l, err := f.look(t.Context(), Account{Ref: "1", Token: "t"}, Destination{}, Post{ID: "9"})
	if err != nil || !strings.Contains(l.Error, "publish_video") || l.over {
		t.Fatalf("%+v %v", l, err)
	}
}

var _ module.People = (*town)(nil)

func newRecorder(t *testing.T, see func(*http.Request), answer string, code int) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		see(r)
		w.WriteHeader(code)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
