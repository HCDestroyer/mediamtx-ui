package landing

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodo/agent/internal/module"
)

const filesAPI = "/api/v1/landing/downloads/play-android/files"

func apk(body string) []byte { return []byte("PK\x03\x04" + body) }

func TestDownloadsPublishAndServe(t *testing.T) {
	s := newSite(t)
	var d Download
	if code, body := s.call("POST", filesAPI+"?version=0.14.0&name=nodo-play-0.14.0.apk", apk("old"), &d); code != 201 {
		t.Fatalf("upload: %d %s", code, body)
	}
	if code, _ := s.call("POST", filesAPI+"?version=0.14.1&name=nodo-play-0.14.1.apk", apk("new"), &d); code != 201 {
		t.Fatalf("second upload: %d", code)
	}
	if len(d.Releases) != 2 || d.Releases[0].Version != "0.14.1" || d.Releases[0].Size != 7 || len(d.Releases[0].SHA256) != 64 {
		t.Fatalf("releases: %+v", d.Releases)
	}
	if code, loc := s.call("GET", "/sitio/descargas/play-android", nil, nil); code != 302 || loc != "/sitio/descargas/nodo-play-0.14.1.apk" {
		t.Fatalf("the fixed link: %d %s", code, loc)
	}
	resp, err := http.Get(s.srv.URL + "/sitio/descargas/play-android")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if string(got) != string(apk("new")) || resp.Header.Get("Content-Type") != "application/vnd.android.package-archive" ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="nodo-play-0.14.1.apk"` {
		t.Fatalf("served %q %v", got, resp.Header)
	}
	var ps PublicSite
	s.call("GET", "/api/sitio/site", nil, &ps)
	if len(ps.Downloads) != 6 || len(ps.Downloads[0].Releases) != 2 || ps.Downloads[3].Releases == nil {
		t.Fatalf("public: %+v", ps.Downloads)
	}

	// The same version again replaces its file; a file name in use by another version is refused.
	if code, _ := s.call("POST", filesAPI+"?version=0.14.1&name=nodo-play-0.14.1-b.apk", apk("fix"), &d); code != 201 || len(d.Releases) != 2 {
		t.Fatalf("replace: %d %+v", code, d.Releases)
	}
	if _, err := os.Stat(s.m.downloadPath("nodo-play-0.14.1.apk")); !os.IsNotExist(err) {
		t.Fatal("the replaced file is still there")
	}
	if code, _ := s.call("POST", filesAPI+"?version=0.15.0&name=nodo-play-0.14.0.apk", apk("x"), nil); code != 400 {
		t.Fatalf("a name in use: %d", code)
	}

	if code, _ := s.call("DELETE", filesAPI+"/0.14.1", nil, &d); code != 200 || len(d.Releases) != 1 {
		t.Fatalf("delete: %d %+v", code, d.Releases)
	}
	if code, _ := s.call("GET", "/sitio/descargas/nodo-play-0.14.1-b.apk", nil, nil); code != 404 {
		t.Fatalf("a deleted version is served: %d", code)
	}
}

func TestDownloadsRefuseWrongFiles(t *testing.T) {
	s := newSite(t)
	for name, c := range map[string]struct {
		path string
		body []byte
		want int
	}{
		"not an apk":  {filesAPI + "?version=1.0&name=a.apk", []byte("<html>not found</html>"), 400},
		"empty":       {filesAPI + "?version=1.0&name=a.apk", []byte{}, 400},
		"bad kind":    {filesAPI + "?version=1.0&name=a.html", apk("x"), 400},
		"no version":  {filesAPI + "?name=a.apk", apk("x"), 400},
		"bad version": {filesAPI + "?version=../1&name=a.apk", apk("x"), 400},
		"unknown":     {"/api/v1/landing/downloads/nope/files?version=1.0&name=a.apk", apk("x"), 404},
	} {
		if code, body := s.call("POST", c.path, c.body, nil); code != c.want {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.want)
		}
	}
	left, _ := os.ReadDir(filepath.Join(s.dir, downloadDir))
	if len(left) != 0 {
		t.Fatalf("files left behind: %v", left)
	}
	for in, want := range map[string]string{
		`C:\x\Nodo Play 1.0.EXE`: "Nodo-Play-1.0.exe", "../../etc/passwd": "", "../a.apk": "a.apk", ".apk": "", `a".apk`: "a-.apk",
	} {
		if got := installerName(in); got != want {
			t.Errorf("installerName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDownloadsListKeepsItsFiles(t *testing.T) {
	s := newSite(t)
	s.call("POST", filesAPI+"?version=1.0&name=a.apk", apk("x"), nil)
	var list []Download
	s.call("GET", "/api/v1/landing/downloads", nil, &list)
	list[0].Name, list[0].Releases = "Celulares", []Release{{Version: "9", File: "../../landing.json"}}
	if code, body := s.call("PUT", "/api/v1/landing/downloads", list, &list); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	if list[0].Name != "Celulares" || len(list[0].Releases) != 1 || list[0].Releases[0].File != "a.apk" {
		t.Fatalf("the releases came from the client: %+v", list[0])
	}
	list[0].Active = false
	s.call("PUT", "/api/v1/landing/downloads", list, nil)
	for _, p := range []string{"play-android", "a.apk"} {
		if code, _ := s.call("GET", "/sitio/descargas/"+p, nil, nil); code != 404 {
			t.Errorf("a hidden download is served at %s: %d", p, code)
		}
	}
	s.call("PUT", "/api/v1/landing/downloads", list[1:], nil)
	if _, err := os.Stat(s.m.downloadPath("a.apk")); !os.IsNotExist(err) {
		t.Fatal("the files of a removed download stay on disk")
	}
	if code, _ := s.call("PUT", "/api/v1/landing/downloads", []Download{{ID: "a", Name: "A", Product: "server"}}, nil); code != 400 {
		t.Fatalf("an unknown product: %d", code)
	}
}

// A service updated from a version without downloads gets the factory ones and keeps the rest of its state.
func TestDownloadsReachAnOlderState(t *testing.T) {
	s := newSite(t)
	p := filepath.Join(s.dir, stateFile)
	raw, _ := os.ReadFile(p)
	var old map[string]any
	_ = json.Unmarshal(raw, &old)
	delete(old, "downloads")
	content := old["content"].(map[string]any)
	delete(content, "downloads")
	content["brand"].(map[string]any)["name"] = "Mi Nodo"
	raw, _ = json.Marshal(old)
	_ = os.WriteFile(p, raw, 0o600)
	m := &Module{}
	if err := m.Setup(&module.Host{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: s.dir}); err != nil {
		t.Fatal(err)
	}
	if len(m.st.Downloads) != 6 || m.st.Content.Downloads.Title == "" || m.st.Content.Brand.Name != "Mi Nodo" || len(m.st.Plans) != 8 {
		t.Fatalf("%d downloads, %q, %q, %d plans", len(m.st.Downloads), m.st.Content.Downloads.Title, m.st.Content.Brand.Name, len(m.st.Plans))
	}
	for _, d := range m.st.Downloads {
		if strings.TrimSpace(d.Name) == "" || d.Releases == nil || d.Steps == nil {
			t.Fatalf("factory download: %+v", d)
		}
	}
}
