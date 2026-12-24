package booth

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodo/radioenc/engine"
	"nodo/radioenc/playout"
)

func TestBackup(t *testing.T) {
	b, path := newBooth(t)
	dir := filepath.Dir(path)
	srv := httptest.NewServer(NewWindowServer(b, ui))
	defer srv.Close()
	s := NewWindowServer(b, ui)
	srv.Config.Handler = s
	c := client()
	do(t, c, "GET", s.Enter(strings.TrimPrefix(srv.URL, "http://")), "")

	set := b.Settings()
	set.Input = "tone"
	set.Station.Name = "Radio Uno"
	set.Outputs = []engine.Output{{Name: "main", URL: "icecast://source:secret-1@127.0.0.1:1/live", Codec: "mp3", Kbps: 128}}
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.set.Login = &Login{}
	b.set.Window = &WindowSettings{}
	b.mu.Unlock()
	p, lib := b.Auto()
	music := t.TempDir()
	if err := lib.SetFolders([]string{music}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetClocks([]playout.Clock{{Name: "Día", Slots: []string{"Éxitos"}}}); err != nil {
		t.Fatal(err)
	}
	code, copied := do(t, c, "GET", srv.URL+"/api/backup", "")
	if code != 200 || !strings.Contains(copied, "secret-1") || !strings.Contains(copied, "clocks.json") {
		t.Fatalf("backup: %d %s", code, copied)
	}
	var v Backup
	if err := json.Unmarshal([]byte(copied), &v); err != nil || v.Settings.Login != nil || v.Settings.Tunnel != nil || v.Settings.Window != nil || v.Settings.OnAir {
		t.Fatalf("what belongs to this computer went with it: %v %+v", err, v.Settings)
	}

	// Later everything changes; the copy brings it back, and what there was stays in cabina-antes.json.
	set.Station.Name = "Radio Dos"
	if err := b.Apply(set); err != nil {
		t.Fatal(err)
	}
	_ = p.SetClocks(nil)
	_ = lib.SetFolders(nil)
	if err := p.SetMode(playout.ModeAssisted); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{}`, `[]`, `{"kind":"nodo-radio-cabina","settings":{"outputs":[{"url":"ftp://x"}]}}`,
		`{"kind":"nodo-radio-cabina","settings":{},"files":{"clocks.json":"x"}}`} {
		if code, body := do(t, c, "POST", srv.URL+"/api/backup", bad); code != 400 {
			t.Fatalf("%s: %d %s", bad, code, body)
		}
	}
	if got := b.Settings().Station.Name; got != "Radio Dos" {
		t.Fatalf("a bad copy changed something: %s", got)
	}
	if err := b.SetOnAir(true); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/backup", copied); code != 409 {
		t.Fatalf("on the air: %d", code)
	}
	if err := b.SetOnAir(false); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, c, "POST", srv.URL+"/api/backup", copied); code != 200 {
		t.Fatalf("restore: %d %s", code, body)
	}
	got := b.Settings()
	if got.Station.Name != "Radio Uno" || len(got.Outputs) != 1 || got.Login == nil || got.Window == nil {
		t.Fatalf("restored: %+v", got.Station)
	}
	np, nlib := b.Auto()
	if np == p || nlib == lib {
		t.Fatal("the automation is still the old one")
	}
	if cl := np.Clocks().Clocks; len(cl) != 1 || cl[0].Name != "Día" {
		t.Fatalf("clocks: %+v", cl)
	}
	if f := nlib.Status("", "", 0, 0).Folders; len(f) != 1 || f[0] != music {
		t.Fatalf("folders: %v", f)
	}
	before, err := os.ReadFile(filepath.Join(dir, backupBefore))
	if err != nil || !strings.Contains(string(before), "Radio Dos") {
		t.Fatalf("the one before: %v", err)
	}
	// The old library writes nothing more over the restored file.
	_ = lib.SetFolders([]string{t.TempDir()})
	if raw, _ := os.ReadFile(filepath.Join(dir, "library.json")); !strings.Contains(string(raw), filepath.Base(music)) {
		t.Fatalf("library.json: %s", raw)
	}
	if err := b.Restore(before); err != nil || b.Settings().Station.Name != "Radio Dos" {
		t.Fatalf("back again: %v", err)
	}
}
