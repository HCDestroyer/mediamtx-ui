package playout

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestRelayStations(t *testing.T) {
	dir := t.TempDir()
	p := &Player{statePath: filepath.Join(dir, "auto.json")}
	id, err := p.SaveRelayStation(RelayStation{Name: " Noticias ", URL: " https://radio.example/vivo "})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SaveRelayStation(RelayStation{Name: "Deportes", URL: "https://radio.example/deportes"}); err != nil {
		t.Fatal(err)
	}
	all := p.RelayStations()
	if len(all) != 2 || all[0].Name != "Deportes" || all[1] != (RelayStation{ID: id, Name: "Noticias", URL: "https://radio.example/vivo"}) {
		t.Fatalf("saved %+v", all)
	}
	for _, bad := range []RelayStation{{URL: "https://radio.example/x"}, {Name: "x", URL: "radio"}, {Name: "x", URL: "https://radio.example/vivo"}, {ID: "no", Name: "x", URL: "https://radio.example/x"}} {
		if _, err := p.SaveRelayStation(bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	if _, err := p.SaveRelayStation(RelayStation{ID: id, Name: "Red nacional", URL: "https://radio.example/vivo"}); err != nil {
		t.Fatal(err)
	}
	at, _ := RelayPath("https://radio.example/vivo", 0)
	if tr, ok := p.relayTrack(at); !ok || tr.Name() != "Red nacional" || tr.Duration != 0 {
		t.Errorf("its track is %+v", tr)
	}
	if p.DeleteRelayStation("no") == nil || p.DeleteRelayStation(id) != nil {
		t.Error("deleting")
	}
	var kept []RelayStation
	loadJSON(p.relaysPath(), &kept)
	if len(kept) != 1 || kept[0].Name != "Deportes" {
		t.Errorf("the file has %+v", kept)
	}
}

func TestRelayWithNoEnd(t *testing.T) {
	ff := ffmpegOr(t)
	dir := t.TempDir()
	file, spot := filepath.Join(dir, "otra.mp3"), filepath.Join(dir, "cuna.mp3")
	tone(t, ff, file, 1000, 4, 0, 0, 0.5, "", "")
	tone(t, ff, spot, 700, 2, 0, 0, 0.5, "", "")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var asked atomic.Int32
	var down atomic.Bool
	live := station(raw, 32<<10, &asked)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "off", http.StatusServiceUnavailable)
			return
		}
		live(w, r)
	}))
	defer srv.Close()
	p, src := newPlaying(t, ff, dir)
	at, _ := RelayPath(srv.URL+"/vivo", 0)
	until := func(what string, most time.Duration, ok func(Status) bool) {
		t.Helper()
		for end := time.Now().Add(most); time.Now().Before(end); {
			readFor(t, src, 100*time.Millisecond, nil)
			if ok(p.Status()) {
				return
			}
		}
		t.Fatalf("%s: %+v", what, p.Status())
	}
	onAir := func(path string) func(Status) bool {
		return func(st Status) bool { return st.Now != nil && st.Now.Track.Path == path && !st.Now.Fading }
	}
	readFor(t, src, 300*time.Millisecond, nil)
	if err := p.Relay(srv.URL+"/vivo", 0, true); err != nil {
		t.Fatal(err)
	}
	until("the station", 5*time.Second, func(st Status) bool { return onAir(at)(st) && st.Now.Pos > 0.5 && st.Now.Left > 1e8 })
	p.StopAfter(true)
	if p.Status().StopAfter {
		t.Error("it waits for the end of what has none")
	}
	// A spot that waits for the end of the song has its turn, and the station is back after it.
	tr, err := p.resolve(spot)
	if err != nil {
		t.Fatal(err)
	}
	p.insertEvent([]Item{{Track: tr, Quiet: true}}, "Tanda", false, time.Now())
	until("the spot", 4*time.Second, onAir(spot))
	until("the station after the spot", 6*time.Second, onAir(at))
	// What it had on the air survives a restart.
	// The station may be between songs of its own for an instant, kept in the queue instead: it is asked again.
	var kept playerFile
	for range 20 {
		p.save()
		kept = playerFile{}
		if loadJSON(p.statePath, &kept); kept.Current == at {
			break
		}
		readFor(t, src, 100*time.Millisecond, nil)
	}
	if kept.Current != at || !kept.Items[""].Again {
		t.Errorf("kept %q %+v", kept.Current, kept.Items)
	}
	// It goes silent: a song, and the station is looked for again.
	if _, err := p.Add(spot, 0); err != nil {
		t.Fatal(err)
	}
	down.Store(true)
	until("the song while it is down", 14*time.Second, onAir(spot))
	if q := p.Status().Queue; len(q) == 0 || q[0].Track.Path != at {
		t.Fatalf("the queue after it fell silent: %+v", q)
	}
	down.Store(false)
	until("the station once it is back", 8*time.Second, onAir(at))
	// The operator takes it away: it does not come back.
	if _, err := p.Add(spot, 0); err != nil {
		t.Fatal(err)
	}
	p.Next()
	until("the music", 5*time.Second, onAir(spot))
	for _, it := range p.Status().Queue {
		if stays(it.Track.Path) {
			t.Error("a station that was taken away waits in the queue")
		}
	}
}
