package booth

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodo/radioenc/playout"
)

func TestCartsEventsMicAPI(t *testing.T) {
	b, path := newBooth(t)
	s := NewWindowServer(b, ui)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client()
	do(t, c, "GET", srv.URL+"/enter?k="+s.key, "")
	jingle := filepath.Join(filepath.Dir(path), "cortina.mp3")
	_ = os.WriteFile(jingle, []byte("x"), 0o644)
	file, _ := json.Marshal(jingle)

	code, body := do(t, c, "PUT", srv.URL+"/api/carts", `{"pages":[{"name":"Cortinas","keys":[{"label":"Cortina","path":`+string(file)+`,"duck":true}]}]}`)
	var carts playout.CartsView
	_ = json.Unmarshal([]byte(body), &carts)
	if code != 200 || len(carts.Pages) != 1 || len(carts.Pages[0].Keys) != playout.CartKeys || !carts.Pages[0].Keys[0].Duck {
		t.Fatalf("carts: %d %s", code, body)
	}
	if code, _ := do(t, c, "PUT", srv.URL+"/api/carts", `{"pages":[{"keys":[{"path":"C:/no/hay.mp3"}]}]}`); code != 400 {
		t.Fatalf("a missing cart file: %d", code)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/carts/play", `{"page":0,"key":3}`); code != 400 {
		t.Fatalf("an empty key: %d", code)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/carts/stop", `{}`); code != 200 {
		t.Fatal("stop")
	}

	if code, _ := do(t, c, "PUT", srv.URL+"/api/events", `{"events":[{"time":"9:00","action":"stop"}]}`); code != 400 {
		t.Fatalf("a bad time: %d", code)
	}
	code, body = do(t, c, "PUT", srv.URL+"/api/events", `{"events":[{"name":"Cierre","time":"23:00","action":"stop","days":[5,6]}]}`)
	var ev playout.EventsView
	_ = json.Unmarshal([]byte(body), &ev)
	if code != 200 || len(ev.Events) != 1 || ev.Events[0].ID == "" || ev.Next == nil || ev.Next.Name != "Cierre" {
		t.Fatalf("events: %d %s", code, body)
	}

	if code, _ := do(t, c, "PUT", srv.URL+"/api/clocks", `{"clocks":[{"name":"Día","slots":[]}]}`); code != 400 {
		t.Fatalf("a clock without categories: %d", code)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/clocks", `{"clocks":[{"name":"Día","slots":["Rock","Baladas"]}]}`); code != 200 || !strings.Contains(body, `"now":"c`) {
		t.Fatalf("clocks: %d %s", code, body)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/monitor", `{"on":false,"device":"default","keepOnMic":true}`); code != 200 || !strings.Contains(body, `"keepOnMic":true`) {
		t.Fatalf("monitor: %d %s", code, body)
	}
	if b.Settings().Monitor == nil || !b.Settings().Monitor.KeepOnMic {
		t.Fatal("the monitor was not kept")
	}
	if code, body := do(t, c, "POST", srv.URL+"/api/mic", `{"on":true}`); code != 400 || !strings.Contains(body, "microphone") {
		t.Fatalf("a mic without a device: %d %s", code, body)
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/mic", ""); code != 200 || !strings.Contains(body, `"on":false`) {
		t.Fatalf("mic: %d %s", code, body)
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/auto/log", ""); code != 200 || !strings.Contains(body, `"days":[]`) {
		t.Fatalf("log days: %d %s", code, body)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/auto/log/..%2Fcabina", ""); code != 404 {
		t.Fatalf("a path as a day: %d", code)
	}
}
