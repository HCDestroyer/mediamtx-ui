package booth

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/radioenc/playout"
)

func TestAutomationAPI(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	music := filepath.Join(dir, "music")
	_ = os.MkdirAll(music, 0o755)
	for _, name := range []string{"uno", "dos"} {
		out := filepath.Join(music, name+".mp3")
		cmd := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=frequency=500:duration=20",
			"-af", "volume=4", "-ac", "2", "-metadata", "artist=Artista", "-metadata", "title=Tema "+name, "-c:a", "libmp3lame", out)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("cannot make the test audio: %v %s", err, b)
		}
	}
	b, err := Open(filepath.Join(dir, "cabina.json"), ff, "test")
	if err != nil {
		t.Fatal(err)
	}
	b.Start(t.Context())
	t.Cleanup(b.Close)
	s := NewWindowServer(b, ui)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client()
	do(t, c, "GET", srv.URL+"/enter?k="+s.key, "")

	if code, body := do(t, c, "PUT", srv.URL+"/api/library", `{"folders":["`+filepath.ToSlash(filepath.Join(dir, "nada"))+`"]}`); code != 400 {
		t.Fatalf("a missing folder: %d %s", code, body)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/library", `{"folders":["`+filepath.ToSlash(music)+`"]}`); code != 200 {
		t.Fatalf("folders: %d %s", code, body)
	}
	var lib playout.LibraryStatus
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		_, body := do(t, c, "GET", srv.URL+"/api/library?q=tema", "")
		_ = json.Unmarshal([]byte(body), &lib)
		if lib.Total == 2 && !lib.Scanning {
			break
		}
	}
	if lib.Total != 2 || len(lib.Tracks) != 2 {
		t.Fatalf("library %+v", lib)
	}

	// The waveform, a piece to listen to and the marks by hand, only for the library's own files.
	first := lib.Tracks[0].Path
	esc := url.QueryEscape(first)
	code, body := do(t, c, "GET", srv.URL+"/api/library/wave?path="+esc, "")
	var wave playout.Wave
	_ = json.Unmarshal([]byte(body), &wave)
	if code != 200 || wave.Length < 19.9 || len(wave.Peaks) < 990 || !wave.Track.Analyzed {
		t.Fatalf("wave: %d, %.1f s, %d peaks", code, wave.Length, len(wave.Peaks))
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/library/preview?from=2&len=1&path="+esc, ""); code != 200 || len(body) != 44+48000*4 || body[:4] != "RIFF" {
		t.Fatalf("preview: %d, %d bytes", code, len(body))
	}
	other := url.QueryEscape(filepath.Join(dir, "cabina.json"))
	for _, u := range []string{"wave?path=" + other, "preview?len=1&path=" + other} {
		if code, _ := do(t, c, "GET", srv.URL+"/api/library/"+u, ""); code != 404 {
			t.Fatalf("a file outside the library: %s %d", u, code)
		}
	}
	put := func(marks string) (int, string) {
		p, _ := json.Marshal(first)
		return do(t, c, "PUT", srv.URL+"/api/library/marks", `{"path":`+string(p)+`,"marks":`+marks+`}`)
	}
	if code, _ := put(`{"in":5,"mix":4,"out":10}`); code != 400 {
		t.Fatalf("marks out of order: %d", code)
	}
	if code, body := put(`{"in":1,"mix":15,"out":18,"trim":-2}`); code != 200 || !strings.Contains(body, `"mix":15`) {
		t.Fatalf("marks: %d %s", code, body)
	}
	if code, body := put(`null`); code != 200 || strings.Contains(body, `"marks"`) {
		t.Fatalf("marks taken out: %d %s", code, body)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/auto", `{"action":"mode","mode":"assisted"}`); code != 200 {
		t.Fatal("mode")
	}
	path, _ := json.Marshal(lib.Tracks[1].Path)
	if code, body := do(t, c, "POST", srv.URL+"/api/auto/queue", `{"path":`+string(path)+`}`); code != 200 {
		t.Fatalf("queue: %d %s", code, body)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/auto/queue", `{"path":"C:/fuera.mp3"}`); code != 404 {
		t.Fatalf("a file outside the library: %d", code)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/settings", `{"input":"auto","outputs":[]}`); code != 200 {
		t.Fatalf("input: %d %s", code, body)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/auto", `{"action":"play"}`); code != 200 {
		t.Fatal("play")
	}
	var st State
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		_, body := do(t, c, "GET", srv.URL+"/api/state", "")
		_ = json.Unmarshal([]byte(body), &st)
		if st.Status.Input.Running && st.Status.Title == lib.Tracks[1].Name() && st.Status.Input.Captured > time.Second {
			break
		}
	}
	if !st.Status.Input.Running || st.Status.Input.Name != "Automatización" || st.Status.Title != lib.Tracks[1].Name() {
		t.Fatalf("the engine with the automation: %+v", st.Status)
	}
	var auto playout.Status
	_, body = do(t, c, "GET", srv.URL+"/api/auto", "")
	_ = json.Unmarshal([]byte(body), &auto)
	if auto.Now == nil || auto.Now.Track.Path != lib.Tracks[1].Path || auto.Mode != playout.ModeAssisted || len(auto.Log) != 1 {
		t.Fatalf("auto %s", body)
	}
	if code, _ := do(t, c, "DELETE", srv.URL+"/api/auto/queue", `{"id":"q999"}`); code != 404 {
		t.Fatal("remove a missing item")
	}
	if code, body := do(t, c, "POST", srv.URL+"/api/auto", `{"action":"fly"}`); code != 400 || !strings.Contains(body, "play") {
		t.Fatalf("a wrong action: %d", code)
	}
}
