package booth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nodo/radioenc/engine"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.3.0", "0.2.9", true}, {"0.10.0", "0.9.9", true}, {"1.0.0", "1.0.0", false}, {"0.2.0", "0.3.0", false}, {"1.0.0", "dev", false}, {"x", "0.1.0", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%s, %s)", c.a, c.b)
		}
	}
}

func TestUpdate(t *testing.T) {
	exe := []byte("the installer")
	sum := sha256.Sum256(exe)
	var damaged atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); pass != "secret-1" || r.URL.Query().Get("mount") != "live" {
			http.Error(w, "wrong password", 401)
			return
		}
		w.Header().Set("Server", "Nodo Radio")
		switch r.URL.Path {
		case "/nodo/cabina":
			_ = json.NewEncoder(w).Encode(engine.Release{Version: "0.3.0", Size: int64(len(exe)), SHA256: hex.EncodeToString(sum[:])})
		case "/nodo/cabina/setup.exe":
			if damaged.Load() {
				_, _ = w.Write([]byte("something else"[:len(exe)]))
				return
			}
			_, _ = w.Write(exe)
		}
	}))
	defer srv.Close()
	other := httptest.NewServer(http.NotFoundHandler()) // an Icecast of another kind
	defer other.Close()

	b, err := Open(filepath.Join(t.TempDir(), "cabina.json"), "ffmpeg", "0.2.0")
	if err != nil {
		t.Fatal(err)
	}
	b.Start(t.Context())
	defer b.Close()
	b.CheckUpdate(t.Context())
	if v := b.Update(); v.Latest != "" || v.Error != "" || v.CanDownload {
		t.Fatalf("without outputs: %+v", v)
	}
	set := b.Settings()
	set.Outputs = []engine.Output{
		{Name: "a", URL: strings.Replace(other.URL, "http://", "icecast://source:x@", 1) + "/live", Codec: "mp3", Kbps: 128},
		{Name: "b", URL: strings.Replace(srv.URL, "http://", "icecast://source:secret-1@", 1) + "/live", Codec: "mp3", Kbps: 128},
	}
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	b.CheckUpdate(t.Context())
	if v := b.Update(); v.Latest != "0.3.0" || v.Checked == "" || v.Error != "" {
		t.Fatalf("check: %+v", v)
	}
	if b.DownloadUpdate() == nil {
		t.Fatal("a cloud booth downloaded a Windows installer")
	}
	h := &fakeHost{dir: t.TempDir()}
	b.SetHost(h)
	fetch := func() UpdateView {
		t.Helper()
		if err := b.DownloadUpdate(); err != nil {
			t.Fatal(err)
		}
		for range 200 {
			if v := b.Update(); !v.Downloading {
				return v
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("still downloading")
		return UpdateView{}
	}
	damaged.Store(true)
	if v := fetch(); v.File != "" || !strings.Contains(v.Error, "damaged") {
		t.Fatalf("a damaged one: %+v", v)
	}
	if left, _ := os.ReadDir(h.dir); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	damaged.Store(false)
	v := fetch()
	if got, err := os.ReadFile(v.File); err != nil || string(got) != string(exe) || filepath.Dir(v.File) != h.dir || h.marked == "" {
		t.Fatalf("download: %v %+v", err, v)
	}
	if err := b.showUpdate(); err != nil || h.shown != v.File {
		t.Fatalf("show: %v %s", err, h.shown)
	}
	b.CheckUpdate(t.Context())
	if b.Update().File != v.File {
		t.Fatal("asking again forgot the installer")
	}
}
