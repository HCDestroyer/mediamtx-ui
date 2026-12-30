package restream

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"slices"
	"testing"

	"nodo/agent/internal/module"
	"nodo/agent/internal/slate"
)

type waiting struct{ module.Streams }

func (waiting) Channels() []module.Channel {
	return []module.Channel{{ID: "cam", Name: "Cámara"}, {ID: "tv", Name: "Canal"}}
}
func (waiting) Inputs(id string) []string {
	if id == "cam" {
		return []string{"srt://:7001#mode=listener"}
	}
	return []string{"udp://239.0.0.1:1234"}
}

// strict is a town where some people lost their role.
type strict struct {
	*town
	out []string
}

func (p *strict) May(name, _, _ string) bool { return p.Has(name) && !slices.Contains(p.out, name) }

type signedIn struct {
	Key    string
	Studio studioState
}

func TestAPersonSignsInFromTheStudio(t *testing.T) {
	p := &strict{town: &town{names: []string{"ana", "beto"}}}
	s := newSuiteOf(t, t.TempDir(), nil, p)
	s.m.mu.Lock()
	s.m.streams = waiting{}
	s.m.mu.Unlock()
	var err error
	if s.m.slates, err = slate.Open(t.TempDir(), "no-ffmpeg"); err != nil {
		t.Fatal(err)
	}
	var page, theirs DestinationView
	s.as("ana").call("POST", "/destinations", map[string]string{"name": "Página", "platform": "facebook", "url": "rtmp://127.0.0.1:1/live", "key": "the-secret-key"}, &page)
	s.as("beto").call("POST", "/destinations", map[string]string{"name": "De Beto", "platform": "youtube", "url": "rtmp://127.0.0.1:1/live", "key": "the-secret-key"}, &theirs)

	var in signedIn
	if code := s.as("ana").call("POST", "/studios", map[string]string{"name": "Portátil"}, &in); code != http.StatusCreated || in.Key == "" || !in.Studio.Whole || !in.Studio.Edit || in.Studio.ID != "" {
		t.Fatalf("sign in: %d %+v", code, in.Studio)
	}
	if v := in.Studio; len(v.Channels) != 1 || v.Channels[0].ID != "cam" || len(v.Saved) != 1 || v.Saved[0].ID != page.ID || !v.Saved[0].Own {
		t.Fatalf("what there is to choose: %+v", v)
	}
	ask := func(method, path string, body any, want int) (v studioState) {
		t.Helper()
		if code := s.studio(method, path, in.Key, body, &v); code != want {
			t.Fatalf("%s %s: %d, not %d", method, path, code, want)
		}
		return v
	}
	ask("POST", "/start", nil, http.StatusNotFound) // no broadcast yet
	ask("POST", "/broadcasts", map[string]string{"name": "Partido", "channel": "tv"}, http.StatusBadRequest)
	v := ask("POST", "/broadcasts", map[string]string{"name": "Partido", "channel": "cam"}, http.StatusOK)
	if v.Name != "Partido" || v.ID == "" || len(v.Receive) != 1 || len(v.Broadcasts) != 1 {
		t.Fatalf("a new broadcast: %+v", v)
	}
	first := v.ID
	v = ask("PUT", "", map[string]any{"add": []string{page.ID}}, http.StatusOK)
	if len(v.Targets) != 1 || len(v.Saved) != 0 || !v.Targets[0].Own {
		t.Fatalf("a saved destination: %+v", v)
	}
	ask("PUT", "", map[string]any{"add": []string{theirs.ID}}, http.StatusNotFound)

	v = ask("POST", "/targets", map[string]string{"name": "Canal", "platform": "youtube", "url": "rtmps://a.example/live2", "key": "the-secret-key"}, http.StatusOK)
	if len(v.Targets) != 2 || v.Targets[1].Platform != "youtube" || !v.Targets[1].Own || !v.Targets[1].HasKey {
		t.Fatalf("a platform with its key: %+v", v.Targets)
	}
	v = ask("PUT", "", map[string]any{"name": "Final", "privacy": "unlisted", "quality": Quality{Mode: ModeEncode, Height: 720, Kbps: 4000}, "clip": "card", "text": "Ya volvemos",
		"targets": []map[string]any{{"id": v.Targets[1].ID, "quality": Quality{Mode: ModeEncode, Height: 1080, Vertical: true}}}}, http.StatusOK)
	if v.Name != "Final" || v.Privacy != "unlisted" || v.Quality.Height != 720 || v.Clip != "card" || v.Text != "Ya volvemos" || v.Targets[1].Quality == nil || !v.Targets[1].Quality.Vertical {
		t.Fatalf("the picture: %+v", v)
	}
	v = ask("PUT", "", map[string]any{"targets": []map[string]any{{"id": v.Targets[1].ID, "same": true}}, "remove": []string{page.ID}}, http.StatusOK)
	if len(v.Targets) != 1 || v.Targets[0].Quality != nil || len(v.Saved) != 1 {
		t.Fatalf("one out, one as the rest: %+v", v)
	}
	ask("PUT", "", map[string]any{"quality": Quality{Mode: ModeEncode, Height: 77}}, http.StatusBadRequest)

	var picture bytes.Buffer
	_ = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 320, 180)))
	req, _ := http.NewRequest("POST", s.api.URL+"/api/v1/studio/clip", &picture)
	req.Header.Set("Authorization", "Bearer "+in.Key)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("a picture: %v %v", resp, err)
	}
	if v = ask("GET", "", nil, http.StatusOK); !slate.IsImageID(v.Clip) {
		t.Fatalf("the picture is not there: %q", v.Clip)
	}

	ask("POST", "/broadcasts", map[string]string{"name": "Otra", "channel": "cam"}, http.StatusOK)
	if v = ask("POST", "/use", map[string]string{"id": first}, http.StatusOK); v.Name != "Final" || len(v.Broadcasts) != 2 {
		t.Fatalf("back to the first: %+v", v)
	}
	var b BroadcastView
	s.as("beto").call("POST", "/broadcasts", to("De Beto", theirs.ID), &b)
	ask("POST", "/use", map[string]string{"id": b.ID}, http.StatusNotFound)

	// The one it was in is deleted: it stays, to choose another. Beto neither sees it nor takes it away.
	s.as("ana").call("DELETE", "/broadcasts/"+first, nil, nil)
	if v = ask("GET", "", nil, http.StatusOK); v.ID != "" || len(v.Broadcasts) != 1 {
		t.Fatalf("without its broadcast: %+v", v)
	}
	var list struct{ Studios []studioView }
	if s.as("beto").call("GET", "/studios", nil, &list); len(list.Studios) != 0 {
		t.Fatalf("beto sees %+v", list.Studios)
	}
	if s.as("ana").call("GET", "/studios", nil, &list); len(list.Studios) != 1 || !list.Studios[0].Whole {
		t.Fatalf("ana sees %+v", list.Studios)
	}
	if code := s.as("beto").call("DELETE", "/studios/"+list.Studios[0].ID, nil, nil); code != http.StatusNotFound {
		t.Fatalf("beto takes it away: %d", code)
	}
	// The same computer again leaves one, and a role taken away closes it.
	old := in.Key
	s.as("ana").call("POST", "/studios", map[string]string{"name": "Portátil"}, &in)
	if code := s.studio("GET", "", old, nil, nil); code != http.StatusUnauthorized || len(s.m.st.Studios) != 1 {
		t.Fatalf("the old key: %d, %d studios", code, len(s.m.st.Studios))
	}
	p.out = []string{"ana"}
	ask("GET", "", nil, http.StatusUnauthorized)
	p.out = nil
	ask("GET", "", nil, http.StatusOK)
	p.leave("ana")
	ask("GET", "", nil, http.StatusUnauthorized)
}

func TestAStudioWithALinkStaysInItsBroadcast(t *testing.T) {
	s, _ := newTown(t)
	d := s.as("ana").place("Una")
	spare := s.place("Guardada")
	var b, other BroadcastView
	s.call("POST", "/broadcasts", to("Esta", d.ID), &b)
	s.call("POST", "/broadcasts", to("Otra", d.ID), &other)
	var c, k struct{ Code, Key string }
	s.call("POST", "/broadcasts/"+b.ID+"/studios", nil, &c)
	s.studio("POST", "/pair", "", map[string]string{"code": c.Code}, &k)
	for _, x := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/use", map[string]string{"id": other.ID}},
		{"POST", "/broadcasts", map[string]string{"name": "x", "channel": "cam"}},
		{"PUT", "", map[string]any{"add": []string{spare.ID}}},
		{"PUT", "", map[string]any{"remove": []string{d.ID}}},
		{"PUT", "", map[string]any{"name": "x"}},
	} {
		if code := s.studio(x.method, x.path, k.Key, x.body, nil); code != http.StatusNotFound {
			t.Errorf("%s %s %v: %d", x.method, x.path, x.body, code)
		}
	}
	var v studioState
	if code := s.studio("PUT", "", k.Key, map[string]any{"quality": Quality{Mode: ModeEncode, Height: 720}}, &v); code != http.StatusOK || v.Quality.Height != 720 || v.Whole || v.Saved != nil || v.Broadcasts != nil {
		t.Errorf("its picture: %d %+v", code, v)
	}
}
