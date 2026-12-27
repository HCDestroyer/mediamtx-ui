package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
	"nodo/agent/internal/videos"
)

func TestVideosAPI(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	accounts, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("vera", "viewer password", auth.RoleViewer)
	store, err := videos.Open(context.Background(), t.TempDir(), "ffmpeg", log)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	slates, err := slate.Open(t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Available(); err != nil {
		t.Skip(err)
	}
	mgr := service.NewManager(context.Background(), media.Config{}, log, nopStore{})
	defer mgr.StopAll()
	srv := httptest.NewServer(New(Config{Token: token, Accounts: accounts, Limiter: auth.NewLimiter(3, time.Hour, time.Hour), Slate: slates, Videos: store}, mgr))
	defer srv.Close()
	bearer := "Bearer " + token

	file := filepath.Join(t.TempDir(), "v.mkv")
	if b, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=2", "-c:v", "libx264", file).CombinedOutput(); err != nil {
		t.Skipf("%v %s", err, b)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	add := func() videos.Video {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"name": "v.mkv", "quality": "normal", "size": len(data)})
		res, text := do(t, srv, "POST", "/api/v1/videos", bearer, string(body))
		var v videos.Video
		if res.StatusCode != http.StatusCreated || json.Unmarshal([]byte(text), &v) != nil {
			t.Fatalf("%d %s", res.StatusCode, text)
		}
		for _, p := range []struct {
			path string
			data []byte
			want int
		}{{"/data?offset=0", data[:1000], 200}, {"/data?offset=0", data[:1000], 409}, {"/data?offset=x", nil, 400}, {"/data?offset=1000", data[1000:], 200}} {
			req, _ := http.NewRequest("PUT", srv.URL+"/api/v1/videos/"+v.ID+p.path, bytes.NewReader(p.data))
			req.Header.Set("Authorization", bearer)
			res, err := http.DefaultClient.Do(req)
			if err != nil || res.StatusCode != p.want {
				t.Fatalf("%s: %v %v", p.path, err, res)
			}
			res.Body.Close()
		}
		for end := time.Now().Add(30 * time.Second); v.State != videos.Ready; time.Sleep(50 * time.Millisecond) {
			if v, err = store.Get(v.ID); err != nil || v.State == videos.Failed || time.Now().After(end) {
				t.Fatalf("%v %+v", err, v)
			}
		}
		return v
	}
	v := add()
	if res, _ := do(t, srv, "GET", "/api/v1/videos", "", ""); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anybody sees them: %d", res.StatusCode)
	}
	if res, text := do(t, srv, "GET", "/api/v1/videos/"+v.ID+"/poster", bearer, ""); res.StatusCode != 200 || !strings.Contains(text, "image/jpeg") {
		t.Errorf("%d %s", res.StatusCode, text)
	}

	// A channel that plays it keeps it.
	view, err := mgr.Create(service.Service{ID: "promo", Name: "Promo", Inputs: []service.Input{{URL: v.URL}}, Profile: stabilizer.Profile{ServiceID: 101, PMTPID: 4096, Streams: []stabilizer.OutStream{{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if res, text := do(t, srv, "DELETE", "/api/v1/videos/"+v.ID, bearer, ""); res.StatusCode != http.StatusConflict || !strings.Contains(text, "Promo") {
		t.Errorf("%d %s", res.StatusCode, text)
	}
	if res, _ := do(t, srv, "POST", "/api/v1/slate/images", bearer, `{"video":"`+v.ID+`"}`); res.StatusCode != http.StatusConflict {
		t.Errorf("the waiting screen took it from the channel: %d", res.StatusCode)
	}
	if err := mgr.Delete(view.Service.ID); err != nil {
		t.Fatal(err)
	}

	// The waiting screen takes it, and it leaves the list.
	res, text := do(t, srv, "POST", "/api/v1/slate/images", bearer, `{"video":"`+v.ID+`"}`)
	if res.StatusCode != http.StatusCreated || !strings.Contains(text, ".mts") {
		t.Fatalf("%d %s", res.StatusCode, text)
	}
	if len(store.List()) != 0 {
		t.Error("it is still in the list")
	}
	v = add()
	if res, _ := do(t, srv, "DELETE", "/api/v1/videos/"+v.ID, bearer, ""); res.StatusCode != http.StatusNoContent {
		t.Errorf("%d", res.StatusCode)
	}
	if res, _ := do(t, srv, "DELETE", "/api/v1/videos/"+v.ID, bearer, ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("%d", res.StatusCode)
	}
}
