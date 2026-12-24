package radio

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// onePixel is a whole PNG picture.
const onePixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func fetchPage(t *testing.T, url string) (int, http.Header, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

func TestStationPage(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	addr, _ := s.addrs()
	base := "http://" + addr
	if code, _, _ := fetchPage(t, base+"/escuchar/live"); code != 404 {
		t.Fatalf("a page nobody turned on: %d", code)
	}
	st.Name, st.URL, st.Description = `Radio <b>"Uno"</b>`, "javascript:alert(1)", "</script><script>alert(1)</script>"
	st.Page = Page{On: true, Color: "#2F6FED", Logo: "made-up"}
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("turn it on: %d", code)
	}
	if got, _ := s.m.pageStation("live"); got.Page != (Page{On: true, Color: "#2f6fed"}) {
		t.Fatalf("saved as %+v", got.Page)
	}
	code, h, body := fetchPage(t, base+"/escuchar/live")
	if code != 200 || strings.Contains(body, "<b>") || strings.Contains(body, "<script>alert") || strings.Contains(body, "javascript:") {
		t.Fatalf("page %d with the station's texts loose:\n%s", code, body)
	}
	nonce := strings.Split(strings.Split(body, `nonce="`)[1], `"`)[0]
	if !strings.Contains(h.Get("Content-Security-Policy"), "'nonce-"+nonce+"'") || strings.Contains(body, "ZgotmplZ") ||
		!strings.Contains(body, "--accent:#2f6fed;--ink:#ffffff") || strings.Contains(body, `class="mini"`) {
		t.Fatalf("policy %q\n%s", h.Get("Content-Security-Policy"), body)
	}
	if _, _, again := fetchPage(t, base+"/escuchar/live"); strings.Contains(again, nonce) {
		t.Fatal("the nonce repeats")
	}
	if code, _, body = fetchPage(t, base+"/escuchar/live/mini?tema=oscuro"); code != 200 || !strings.Contains(body, `class="mini"`) || !strings.Contains(body, `data-theme="dark"`) {
		t.Fatalf("strip %d\n%s", code, body)
	}
	for _, p := range []string{"/escuchar/", "/escuchar/nope", "/escuchar/live/other", "/escuchar/live/logo", "/escuchar/../radio.json"} {
		if code, _, _ := fetchPage(t, base+p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	if code, _, _ = fetchPage(t, base+"/escuchar/live/"); code != 200 { // redirected to the page
		t.Errorf("with a slash: %d", code)
	}

	// The logo: pictures only, and it goes with the station.
	logo := func(b64 string) int {
		return s.call("PUT", "/api/v1/radio/stations/live/logo", map[string]string{"data": b64}, nil)
	}
	if c := logo(base64.StdEncoding.EncodeToString([]byte("<svg xmlns='http://www.w3.org/2000/svg'/>"))); c != 400 {
		t.Errorf("an SVG logo: %d", c)
	}
	if c := logo(onePixel); c != 200 {
		t.Fatalf("logo: %d", c)
	}
	if code, h, _ = fetchPage(t, base+"/escuchar/live/logo"); code != 200 || h.Get("Content-Type") != "image/png" || len(h.Values("Cache-Control")) != 1 {
		t.Fatalf("logo %d %v", code, h)
	}
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, &st); code != 200 || st.Page.Logo == "" {
		t.Fatalf("saving the station lost its logo: %d %+v", code, st.Page)
	}
	if code := s.call("DELETE", "/api/v1/radio/stations/live", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, err := os.Stat(s.m.logoPath("live")); !os.IsNotExist(err) {
		t.Errorf("the logo of a deleted station: %v", err)
	}
}

func TestStationPageSongs(t *testing.T) {
	s := newSuite(t)
	st := s.station("live", Input{ID: "main", Name: "Estudio", Password: "password-1"})
	st.Page.On = true
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("turn it on: %d", code)
	}
	addr, _ := s.addrs()
	state := func() (p pageState) {
		_, _, body := fetchPage(t, "http://"+addr+"/escuchar/live/datos")
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := state(); p.OnAir || len(p.Streams) != 0 || p.Songs == nil {
		t.Fatalf("off the air: %+v", p)
	}
	src := startSource(t, addr, "live", "password-1", 1)
	defer src.close()
	waitFor(t, "on the air", func() bool { return s.live("live").OnAir })
	if p := state(); p.Title != "" || len(p.Songs) != 0 || len(p.Streams) != 1 || p.Streams[0].Path != listenPath(st) {
		t.Fatalf("no title yet: %+v", p)
	}
	_, mt, _ := s.m.lookup("live")
	for _, title := range []string{"Uno - A", "En cabina", "Dos - B", "En cabina", "RADIO LIVE en vivo", "Tres - C"} {
		if !mt.setInputTitle("main", title) {
			t.Fatal("no source")
		}
	}
	names := func(songs []song) string {
		var out []string
		for _, x := range songs {
			out = append(out, x.Title)
		}
		return strings.Join(out, ", ")
	}
	if p := state(); p.Title != "Tres - C" || names(p.Songs) != "En cabina, Dos - B, Uno - A" {
		t.Fatalf("songs %q, now %q", names(p.Songs), p.Title)
	}
	for i := range 3 * songsKept {
		mt.setInputTitle("main", "Tema "+itoa(i+1))
	}
	if n := len(state().Songs); n != songsKept-1 {
		t.Fatalf("%d songs kept", n)
	}
	st.Page.HideSongs = true
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 || len(state().Songs) != 0 {
		t.Fatalf("hidden songs: %d %+v", code, state().Songs)
	}
}

func TestInkOn(t *testing.T) {
	for color, want := range map[string]string{"#b8ff3d": "#0b0c0f", "#2f6fed": "#ffffff", "#ffc83d": "#0b0c0f", "#000000": "#ffffff", "#ffffff": "#0b0c0f", "#7c5cff": "#ffffff"} {
		if got := inkOn(color); got != want {
			t.Errorf("%s: %s, want %s", color, got, want)
		}
	}
}
