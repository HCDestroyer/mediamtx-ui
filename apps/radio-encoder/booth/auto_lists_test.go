package booth

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodo/radioenc/playout"
)

func TestListsAndAdsAPI(t *testing.T) {
	b, path := newBooth(t)
	s := NewWindowServer(b, ui)
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := client()
	if code, _ := do(t, c, "GET", srv.URL+"/api/ads", ""); code != 401 {
		t.Fatalf("without entering: %d", code)
	}
	do(t, c, "GET", srv.URL+"/enter?k="+s.key, "")
	spot := filepath.Join(filepath.Dir(path), "cuña.mp3")
	_ = os.WriteFile(spot, []byte("x"), 0o644)
	file, _ := json.Marshal(spot)

	code, body := do(t, c, "PUT", srv.URL+"/api/lists", `{"name":"Tarde: 1/2","paths":[`+string(file)+`]}`)
	var l struct{ Lists []playout.ListView }
	_ = json.Unmarshal([]byte(body), &l)
	if code != 200 || len(l.Lists) != 1 || l.Lists[0].ID == "" || len(l.Lists[0].Tracks) != 1 {
		t.Fatalf("lists: %d %s", code, body)
	}
	id := l.Lists[0].ID
	if code, body := do(t, c, "GET", srv.URL+"/api/lists/file?id="+id, ""); code != 200 || !strings.Contains(body, "cuña.mp3") {
		t.Fatalf("file: %d %s", code, body)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/lists/queue", `{"id":"`+id+`"}`); code != 404 { // its file is no audio
		t.Fatalf("queue: %d", code)
	}
	if code, _ := do(t, c, "DELETE", srv.URL+"/api/lists", `{"id":"l0"}`); code != 404 {
		t.Fatalf("delete one that is not there: %d", code)
	}
	if code, body := do(t, c, "PUT", srv.URL+"/api/lists", `{"name":"La cola","queue":true}`); code != 200 || !strings.Contains(body, `"La cola"`) {
		t.Fatalf("the queue as a list: %d %s", code, body)
	}
	if code, body := do(t, c, "DELETE", srv.URL+"/api/lists", `{"id":"`+id+`"}`); code != 200 || strings.Contains(body, "Tarde") {
		t.Fatalf("delete: %d %s", code, body)
	}
	if code, _ := do(t, c, "DELETE", srv.URL+"/api/auto/queue/all", `{}`); code != 200 {
		t.Fatalf("clear the queue: %d", code)
	}

	if code, _ := do(t, c, "PUT", srv.URL+"/api/ads", `{"spots":[{"name":"x"}]}`); code != 400 {
		t.Fatalf("a spot without its advertiser: %d", code)
	}
	code, body = do(t, c, "PUT", srv.URL+"/api/ads", `{"spots":[{"id":"a","advertiser":"Café Uno","path":`+string(file)+`}],"breaks":[{"id":"b","name":"Tanda","times":["10:00"],"spots":["a"]}]}`)
	var v playout.AdsView
	_ = json.Unmarshal([]byte(body), &v)
	if code != 200 || len(v.Running) != 1 || v.Next == nil || v.Next.Name != "Tanda" {
		t.Fatalf("ads: %d %s", code, body)
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/events", ""); code != 200 || !strings.Contains(body, `"Tanda"`) {
		t.Fatalf("the break is the next event: %d %s", code, body)
	}
	if code, _ := do(t, c, "POST", srv.URL+"/api/ads/play", `{"id":"b"}`); code != 400 { // its file is no audio
		t.Fatalf("play: %d", code)
	}
	today := time.Now().Format(time.DateOnly)
	if code, body := do(t, c, "GET", srv.URL+"/api/ads/report?from="+today+"&to="+today, ""); code != 200 || !strings.Contains(body, `"plays":[]`) {
		t.Fatalf("report: %d %s", code, body)
	}
	if code, body := do(t, c, "GET", srv.URL+"/api/ads/report.csv?from="+today+"&to="+today+"&advertiser=Caf%C3%A9", ""); code != 200 || !strings.Contains(body, "Anunciante") {
		t.Fatalf("csv: %d %s", code, body)
	}
	if code, _ := do(t, c, "GET", srv.URL+"/api/ads/report?from=ayer&to="+today, ""); code != 400 {
		t.Fatalf("bad dates: %d", code)
	}
}
