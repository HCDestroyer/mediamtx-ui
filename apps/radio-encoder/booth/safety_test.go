package booth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/radioenc/engine"
)

func TestDamagedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cabina.json")
	b, err := Open(path, "ffmpeg", "test")
	if err != nil {
		t.Fatal(err)
	}
	set := Settings{}
	set.Input, set.Station.Name = "tone", "Radio Uno"
	set.Outputs = []engine.Output{{Name: "main", URL: "icecast://source:secret-1@127.0.0.1:1/live", Codec: "mp3", Kbps: 128}}
	b.mu.Lock()
	err = b.save(set)
	b.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path, "ffmpeg", "test"); err != nil { // a start keeps its copy
		t.Fatal(err)
	}
	_ = os.WriteFile(path, make([]byte, 400), 0o600) // what a power cut leaves
	b, err = Open(path, "ffmpeg", "test")
	if err != nil || b.Settings().Station.Name != "Radio Uno" {
		t.Fatalf("%v %+v", err, b)
	}
}

func TestBackupWithADamagedFile(t *testing.T) {
	b, path := newBooth(t)
	dir := filepath.Dir(path)
	p, lib := b.Auto()
	p.Close()
	good, err := b.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auto.json"), make([]byte, 300), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err := b.Backup()
	if err != nil || len(v.Damaged) != 1 || v.Damaged[0] != "auto.json" {
		t.Fatalf("%v %v", err, v.Damaged)
	}
	_ = lib
	raw, _ := json.Marshal(good)
	if err := b.Restore(raw); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "auto.json.bad")); len(kept) != 300 {
		t.Fatal("the damaged file was not put aside")
	}
}

func TestOffTheAirWithAFullDisk(t *testing.T) {
	b, path := newBooth(t)
	withOutput(t, b)
	if err := b.SetOnAir(true); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o755); err != nil { // nothing can take its place
		t.Fatal(err)
	}
	if err := b.SetOnAir(false); err == nil {
		t.Error("saved?")
	}
	if b.State().OnAir {
		t.Fatal("still on the air")
	}
	_ = os.RemoveAll(path)
}

func TestPasswordChangedFromOutside(t *testing.T) {
	b, path := newBooth(t)
	if err := b.SetPassword("the first one"); err != nil {
		t.Fatal(err)
	}
	other, err := Open(path, "", "test") // the password command
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPassword("the second one"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetTitle("algo"); err != nil { // the running booth saves
		t.Fatal(err)
	}
	if !b.checkPassword("the second one") || b.checkPassword("the first one") {
		t.Fatal("the new password was undone")
	}
}

func TestLoginBurst(t *testing.T) {
	b, _ := newBooth(t)
	if err := b.SetPassword("una clave larga"); err != nil {
		t.Fatal(err)
	}
	s := NewCloudServer(b, ui)
	ask := func(peer, forwarded, password string) int {
		r := httptest.NewRequest("POST", "http://booth/api/login", strings.NewReader(`{"password":"`+password+`"}`))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = peer
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	codes := map[int]int{}
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := ask("127.0.0.1:9", "10.0.0.1, 192.0.2.1", "nope")
			mu.Lock()
			codes[c]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[http.StatusUnauthorized] != loginFails || codes[http.StatusTooManyRequests] != 100-loginFails {
		t.Fatalf("%v", codes)
	}
	if c := ask("127.0.0.1:9", "10.0.0.1, 192.0.2.2", "una clave larga"); c != 200 {
		t.Errorf("another person behind the proxy: %d", c)
	}
	if c := ask("192.0.2.1:9", "192.0.2.7", "una clave larga"); c != 429 {
		t.Errorf("who says to be another: %d", c)
	}
}

func TestCloudReadsOnlyLists(t *testing.T) {
	b, path := newBooth(t)
	p, _ := b.Auto()
	if _, err := p.ImportList(path); err == nil {
		t.Fatal("the settings were read as a list")
	}
	if err := b.SetPassword("una clave larga"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewCloudServer(b, ui))
	defer srv.Close()
	c := client()
	do(t, c, "POST", srv.URL+"/api/login", `{"password":"una clave larga"}`)
	if code, _ := do(t, c, "PUT", srv.URL+"/api/settings", `{"input":"tone","titleFile":"/etc/passwd"}`); code != 400 {
		t.Fatalf("title file: %d", code)
	}
	// A copy that somebody changed goes through the same rule.
	for file, want := range map[string]int{"/etc/passwd": 400, "/srv/radio/Ahora.TXT": 200, "": 200} {
		copied := `{"kind":"nodo-radio-cabina","settings":{"input":"tone","titleFile":"` + file + `"}}`
		if code, body := do(t, c, "POST", srv.URL+"/api/backup", copied); code != want || b.Settings().TitleFile != file && want == 200 {
			t.Fatalf("a copy with the title file %q: %d %s", file, code, body)
		}
	}
}

func TestThePasswordCommandEndsTheSessions(t *testing.T) {
	b, path := newBooth(t)
	if err := b.SetPassword("the first one"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewCloudServer(b, ui))
	defer srv.Close()
	c := client()
	if code, _ := do(t, c, "POST", srv.URL+"/api/login", `{"password":"the first one"}`); code != 200 {
		t.Fatalf("sign in: %d", code)
	}
	if err := b.SetTitle("algo"); err != nil { // the settings change all the time
		t.Fatal(err)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", ""); code != 200 {
		t.Fatalf("signed in: %d", code)
	}
	time.Sleep(20 * time.Millisecond) // the command is another program: later than the last save
	other, err := Open(path, "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPassword("the second one"); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", ""); code != 401 {
		t.Fatalf("the old session after the command: %d", code)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/login", `{"password":"the second one"}`); code != 200 {
		t.Fatalf("sign in again: %d", code)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/state", ""); code != 200 {
		t.Fatalf("with the new password: %d", code)
	}
}
