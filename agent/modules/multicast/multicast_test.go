package multicast

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"nodo/agent/internal/module"
	"nodo/agent/internal/service"
)

type fakeStreams struct {
	mu      sync.Mutex
	chans   []module.Channel
	outputs map[string][]string
	lcn     map[string]int
	sets    int
}

func (f *fakeStreams) Channels() []module.Channel                                          { return f.chans }
func (f *fakeStreams) ServeTS(http.ResponseWriter, *http.Request, string, string)          {}
func (f *fakeStreams) ServeHLS(http.ResponseWriter, *http.Request, string, string, string) {}
func (f *fakeStreams) ServiceID(id string) int                                             { return 100 + len(id) }

func (f *fakeStreams) Outputs(id string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.chans {
		if c.ID == id {
			return append([]string(nil), f.outputs[id]...), nil
		}
	}
	return nil, service.ErrNotFound
}

func (f *fakeStreams) LCN(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lcn[id]
}

func (f *fakeStreams) SetOutputs(id string, urls []string, lcn int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outputs[id] = urls
	if lcn >= 0 {
		if f.lcn == nil {
			f.lcn = map[string]int{}
		}
		f.lcn[id] = lcn
	}
	f.sets++
	return nil
}

func newPlan(t *testing.T, outputs map[string][]string) (*Module, *fakeStreams) {
	t.Helper()
	m := &Module{}
	if err := m.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if outputs == nil {
		outputs = map[string][]string{}
	}
	f := &fakeStreams{chans: []module.Channel{{ID: "uno", Name: "Uno", Number: 1}, {ID: "dos", Name: "Dos", Number: 2}, {ID: "tres", Name: "Tres", Number: 3}}, outputs: outputs}
	if err := m.Start(f); err != nil {
		t.Fatal(err)
	}
	return m, f
}

func chanOf(t *testing.T, v View, id string) ChannelView {
	t.Helper()
	for _, c := range v.Channels {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no channel %s", id)
	return ChannelView{}
}

func TestAssignsStableGroups(t *testing.T) {
	// "dos" already sends to .1 by hand: the plan skips it.
	m, _ := newPlan(t, map[string][]string{"dos": {"udp://239.10.0.1:1234#ttl=2"}})
	v, err := m.view()
	if err != nil {
		t.Fatal(err)
	}
	if got := chanOf(t, v, "uno"); got.IP != "239.10.0.2" || got.Port != 1234 || got.On {
		t.Fatalf("uno: %+v", got)
	}
	if got := chanOf(t, v, "dos"); got.IP != "239.10.0.3" || len(got.Others) != 1 {
		t.Fatalf("dos: %+v", got)
	}
	// A new channel gets the next free group; the others keep theirs, also after a restart.
	m.streams.(*fakeStreams).chans = append(m.streams.(*fakeStreams).chans, module.Channel{ID: "cero", Name: "Cero"})
	v, _ = m.view()
	if got := chanOf(t, v, "cero"); got.IP != "239.10.0.5" {
		t.Fatalf("cero: %+v", got)
	}
	again := &Module{}
	_ = again.Setup(&module.Host{Ctx: context.Background(), Log: m.log, DataDir: m.dir})
	_ = again.Start(m.streams)
	v2, _ := again.view()
	if chanOf(t, v2, "uno").IP != "239.10.0.2" || chanOf(t, v2, "cero").IP != "239.10.0.5" {
		t.Fatal("groups changed after a restart")
	}
	if v.Capacity != 254 {
		t.Fatalf("capacity: %d", v.Capacity)
	}
}

func TestOutputSwitch(t *testing.T) {
	m, f := newPlan(t, map[string][]string{"uno": {"srt://10.0.0.1:9000"}})
	on := true
	c, err := m.setChannel("uno", ChannelChange{On: &on})
	if err != nil || !c.On {
		t.Fatalf("on: %v %+v", err, c)
	}
	if got := f.outputs["uno"]; len(got) != 2 || got[0] != "srt://10.0.0.1:9000" || got[1] != "udp://239.10.0.1:1234#ttl=4" {
		t.Fatalf("outputs: %v", got)
	}
	// Moving the group moves the output.
	c, err = m.setChannel("uno", ChannelChange{IP: "239.10.0.200"})
	if err != nil || !c.On || !c.Manual || f.outputs["uno"][1] != "udp://239.10.0.200:1234#ttl=4" {
		t.Fatalf("move: %v %+v %v", err, c, f.outputs["uno"])
	}
	// Another channel cannot take that group.
	if _, err := m.setChannel("dos", ChannelChange{IP: "239.10.0.200"}); !errors.Is(err, ErrTaken) {
		t.Fatalf("collision: %v", err)
	}
	if _, err := m.setChannel("dos", ChannelChange{IP: "10.0.0.1"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unicast: %v", err)
	}
	off := false
	if _, err := m.setChannel("uno", ChannelChange{On: &off}); err != nil || len(f.outputs["uno"]) != 1 {
		t.Fatalf("off: %v %v", err, f.outputs["uno"])
	}
	// Turning everything on, then the groups the gateway may open.
	v, errs := m.setAll(true)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, c := range v.Channels {
		if !c.On {
			t.Fatalf("%s off after all on", c.ID)
		}
	}
	if g := m.Groups(); len(g) != 3 {
		t.Fatalf("groups: %+v", g)
	}
}

func TestSettingsRewriteOutputs(t *testing.T) {
	m, f := newPlan(t, nil)
	on := true
	if _, err := m.setChannel("uno", ChannelChange{On: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.setChannel("dos", ChannelChange{IP: "239.20.0.9"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.setSettings(Plan{Range: "239.30.0.0/24", Port: 5000, TTL: 2, Interface: "nodo-no-existe"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown interface accepted: %v", err)
	}
	v, err := m.setSettings(Plan{Range: "239.30.0.0/24", Port: 5000, TTL: 2, Interface: "127.0.0.1", DSCP: 34}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := chanOf(t, v, "uno"); got.IP != "239.30.0.1" || got.Port != 5000 {
		t.Fatalf("uno not reassigned: %+v", got)
	}
	if got := chanOf(t, v, "dos"); got.IP != "239.20.0.9" {
		t.Fatalf("a manual group moved: %+v", got)
	}
	if got := f.outputs["uno"]; len(got) != 1 || got[0] != "udp://127.0.0.1@239.30.0.1:5000#ttl=2&dscp=34" {
		t.Fatalf("output not rewritten: %v", got)
	}
	for _, bad := range []Plan{
		{Range: "10.0.0.0/24", Port: 1234, TTL: 4},
		{Range: "224.0.0.0/24", Port: 1234, TTL: 4},
		{Range: "239.1.0.0/8", Port: 1234, TTL: 4},
		{Range: "239.1.0.0/24", Port: 0, TTL: 4},
	} {
		if _, err := m.setSettings(bad, false); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v accepted: %v", bad, err)
		}
	}
}

func TestExports(t *testing.T) {
	m, _ := newPlan(t, nil)
	m.setAll(true)
	mux := http.NewServeMux()
	pass := func(h http.HandlerFunc) http.HandlerFunc { return h }
	m.Routes(module.Router{Mux: mux, Auth: pass, Operator: pass, Admin: pass})

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/multicast/export.csv", nil))
	if !strings.Contains(w.Body.String(), "1,Uno,uno,103,239.10.0.1,1234,udp,true,udp://@239.10.0.1:1234") {
		t.Fatalf("csv: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/multicast/playlist.m3u", nil))
	if !strings.Contains(w.Body.String(), "tvg-chno=\"2\",Dos\nudp://@239.10.0.2:1234") {
		t.Fatalf("m3u: %s", w.Body.String())
	}
}

func TestLCNFollowsTheChannelNumber(t *testing.T) {
	m, f := newPlan(t, nil)
	on := true
	if _, err := m.setChannel("dos", ChannelChange{On: &on}); err != nil {
		t.Fatal(err)
	}
	if f.LCN("dos") != 0 {
		t.Fatal("LCN set while the plan's LCN is off")
	}
	in := m.plan
	in.LCN = true
	v, err := m.setSettings(in, false)
	if err != nil {
		t.Fatal(err)
	}
	if !v.LCN || f.LCN("dos") != 2 {
		t.Fatalf("lcn %v, dos %d", v.LCN, f.LCN("dos"))
	}
	if _, err := m.setChannel("tres", ChannelChange{On: &on}); err != nil || f.LCN("tres") != 3 {
		t.Fatalf("tres %d %v", f.LCN("tres"), err)
	}
	// A channel without a number has nothing to send, and the plan says so.
	f.mu.Lock()
	f.chans = append(f.chans, module.Channel{ID: "sin", Name: "Sin número"})
	f.mu.Unlock()
	if _, err := m.setChannel("sin", ChannelChange{On: &on}); err != nil || f.LCN("sin") != 0 {
		t.Fatalf("sin %d %v", f.LCN("sin"), err)
	}
	v, _ = m.view()
	found := false
	for _, w := range v.Warnings {
		found = found || w.Code == WarnNoLCN && w.Value == "Sin número"
	}
	if !found {
		t.Fatalf("warnings %v", v.Warnings)
	}
	// Turning the plan's LCN off removes the numbers it put, not one written by hand.
	f.mu.Lock()
	f.lcn["tres"] = 300
	f.mu.Unlock()
	in = m.plan
	in.LCN = false
	if _, err := m.setSettings(in, false); err != nil {
		t.Fatal(err)
	}
	if f.LCN("dos") != 0 || f.LCN("tres") != 300 {
		t.Fatalf("dos %d tres %d", f.LCN("dos"), f.LCN("tres"))
	}
}
