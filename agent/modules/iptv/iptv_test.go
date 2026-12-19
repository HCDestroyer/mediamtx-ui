package iptv

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/module"
)

// fakeStreams stands in for the core: three channels, a TS stream that sends one chunk and then waits for the
// viewer to leave (when hold is set), and an HLS playlist with one segment.
type fakeStreams struct {
	mu      sync.Mutex
	hold    bool
	started chan string
	guide   map[string][2]*module.Programme // now and next, by service
	sched   map[string][]module.Programme   // the days ahead from the signal, by service
	signals map[string]bool                 // running channels and whether they get their source
}

func (f *fakeStreams) Signals() map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for k, v := range f.signals {
		out[k] = v
	}
	return out
}

func (f *fakeStreams) Schedule(id string) []module.Programme {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sched[id]
}

func (f *fakeStreams) NowNext(id string) (now, next *module.Programme) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.guide[id]
	return g[0], g[1]
}

func (f *fakeStreams) Channels() []module.Channel {
	return []module.Channel{
		{ID: "canal-local", Name: "Canal Local HD", Number: 2, Running: true, Audio: []string{"spa", "eng"}, Subtitles: []string{"spa"}},
		{ID: "noticias", Name: "Noticias 24", Number: 3, Running: true},
		{ID: "oculto", Name: "Prueba", Running: true, Hidden: true},
	}
}

func (f *fakeStreams) ServeTS(w http.ResponseWriter, r *http.Request, id, user string) {
	w.Header().Set("Content-Type", "video/mp2t")
	_, _ = w.Write([]byte("TS:" + id + ":" + user))
	_ = http.NewResponseController(w).Flush()
	f.mu.Lock()
	hold := f.hold
	f.mu.Unlock()
	if f.started != nil {
		f.started <- id
	}
	if hold {
		<-r.Context().Done()
	}
}

func (f *fakeStreams) Outputs(string) ([]string, error)       { return nil, nil }
func (f *fakeStreams) SetOutputs(string, []string, int) error { return nil }
func (f *fakeStreams) LCN(string) int                         { return 0 }
func (f *fakeStreams) ServiceID(string) int                   { return 0 }

func (f *fakeStreams) ServeHLS(w http.ResponseWriter, r *http.Request, name, user, query string) {
	if strings.HasSuffix(name, ".m3u8") {
		id := strings.TrimSuffix(name, ".m3u8")
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:2,\n" + id + "/7.ts\n"))
		return
	}
	_, _ = w.Write([]byte("SEG:" + name))
}

func newModule(t *testing.T) (*Module, *fakeStreams) {
	t.Helper()
	dir := t.TempDir()
	m := &Module{}
	if err := m.Setup(&module.Host{Ctx: context.Background(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DataDir: dir}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	f := &fakeStreams{}
	if err := m.Start(f); err != nil {
		t.Fatal(err)
	}
	// Tests run the alert checks on their own clock: let the one at start, on the real clock, finish first.
	select {
	case <-m.alerts.startedCh():
	case <-time.After(10 * time.Second):
		t.Fatal("the alert check at start did not finish")
	}
	return m, f
}

// seed makes a category, a bouquet with the two visible channels and the hidden one, a package and a subscriber.
func seed(t *testing.T, m *Module, screens int) Subscriber {
	t.Helper()
	cat, err := m.store.PutCategory(Category{Name: "Locales"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.SetChannelMeta(ChannelMeta{ServiceID: "canal-local", CategoryID: cat.ID, Logo: "https://example.com/l.png"}); err != nil {
		t.Fatal(err)
	}
	b, err := m.store.PutBouquet(Bouquet{Name: "Básico", Channels: []string{"canal-local", "noticias", "oculto"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.store.PutPackage(Package{Name: "Hogar", Screens: screens, Bouquets: []int64{b.ID}, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := m.store.CreateSubscriber(Subscriber{Username: "abonado-1", Password: "clave-segura", PackageID: p.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func get(t *testing.T, h http.Handler, path, ip string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = ip + ":40000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestStoreRules(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 2)
	if _, err := m.store.CreateSubscriber(Subscriber{Username: "AB", Password: "clave-segura"}, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short user accepted: %v", err)
	}
	if _, err := m.store.CreateSubscriber(Subscriber{Username: "abonado-1", Password: "otra-clave1"}, true); !errors.Is(err, ErrExists) {
		t.Fatalf("taken user: %v", err)
	}
	if _, err := m.store.Login("abonado-1", "mala-clave"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("wrong password: %v", err)
	}
	got, err := m.store.Login("ABONADO-1", "clave-segura")
	if err != nil || got.ID != sub.ID {
		t.Fatalf("login: %v %+v", err, got)
	}
	acc, err := m.store.AccessOf(got)
	if err != nil || acc.Screens != 2 || len(acc.Channels) != 3 {
		t.Fatalf("access: %v %+v", err, acc)
	}
	bqs, _ := m.store.Bouquets()
	if err := m.store.DeleteBouquet(bqs[0].ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("bouquet in use deleted: %v", err)
	}
	// A password change forgets the cached login at once.
	if err := m.store.SetPassword(sub.ID, "", "clave-nueva1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.store.Login("abonado-1", "clave-segura"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("old password still works: %v", err)
	}
	// An older Argos version changes nothing.
	got.Version = 5
	got, err = m.store.UpdateSubscriber(got)
	if err != nil {
		t.Fatal(err)
	}
	got.Version, got.State = 4, StateCut
	if _, err := m.store.UpdateSubscriber(got); !errors.Is(err, ErrStaleUpdate) {
		t.Fatalf("stale update applied: %v", err)
	}
}

func TestXtreamAPI(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 2)
	h := m.Handler()

	w := get(t, h, "/player_api.php?username=abonado-1&password=mala", "10.0.0.5")
	if !strings.Contains(w.Body.String(), `"auth":0`) {
		t.Fatalf("bad login: %s", w.Body.String())
	}
	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura", "10.0.0.5")
	var info struct {
		UserInfo map[string]any `json:"user_info"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.UserInfo["status"] != "Active" || info.UserInfo["max_connections"] != "2" {
		t.Fatalf("user_info: %v", info.UserInfo)
	}

	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_live_streams", "10.0.0.5")
	var streams []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &streams); err != nil {
		t.Fatal(err)
	}
	if len(streams) != 2 { // the hidden service never appears
		t.Fatalf("streams: %s", w.Body.String())
	}
	if streams[0]["name"] != "Canal Local HD" || streams[0]["stream_icon"] != "https://example.com/l.png" || streams[0]["num"].(float64) != 2 {
		t.Fatalf("first stream: %v", streams[0])
	}
	sid := int(streams[0]["stream_id"].(float64))

	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_live_categories", "10.0.0.5")
	if !strings.Contains(w.Body.String(), `"category_name":"Locales"`) || !strings.Contains(w.Body.String(), `"category_name":"Canales"`) {
		t.Fatalf("categories: %s", w.Body.String())
	}

	w = get(t, h, "/get.php?username=abonado-1&password=clave-segura&type=m3u_plus&output=ts", "10.0.0.5")
	if !strings.Contains(w.Body.String(), "/live/abonado-1/clave-segura/") || !strings.Contains(w.Body.String(), `group-title="Locales"`) {
		t.Fatalf("m3u: %s", w.Body.String())
	}

	w = get(t, h, "/xmltv.php?username=abonado-1&password=clave-segura", "10.0.0.5")
	if !strings.Contains(w.Body.String(), `<channel id="canal-local">`) {
		t.Fatalf("xmltv: %s", w.Body.String())
	}

	w = get(t, h, "/live/abonado-1/clave-segura/"+itoa(sid)+".ts", "10.0.0.5")
	if w.Body.String() != "TS:canal-local:abonado-1" {
		t.Fatalf("ts: %d %s", w.Code, w.Body.String())
	}
	w = get(t, h, "/abonado-1/clave-segura/"+itoa(sid), "10.0.0.5")
	if w.Body.String() != "TS:canal-local:abonado-1" {
		t.Fatalf("short ts: %d %s", w.Code, w.Body.String())
	}

	// HLS: the playlist's links carry the stream id, never the service id.
	w = get(t, h, "/live/abonado-1/clave-segura/"+itoa(sid)+".m3u8", "10.0.0.5")
	if !strings.Contains(w.Body.String(), itoa(sid)+"/7.ts") || strings.Contains(w.Body.String(), "canal-local") {
		t.Fatalf("hls playlist: %s", w.Body.String())
	}
	w = get(t, h, "/live/abonado-1/clave-segura/"+itoa(sid)+"/7.ts", "10.0.0.5")
	if w.Body.String() != "SEG:canal-local/7.ts" {
		t.Fatalf("hls segment: %s", w.Body.String())
	}
	// A stream id outside the lineup is unknown.
	if w = get(t, h, "/live/abonado-1/clave-segura/999.ts", "10.0.0.5"); w.Code != http.StatusNotFound {
		t.Fatalf("unknown stream: %d", w.Code)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestCutSubscriberCannotWatch(t *testing.T) {
	m, _ := newModule(t)
	sub := seed(t, m, 1)
	sub.State = StateCut
	if _, err := m.store.UpdateSubscriber(sub); err != nil {
		t.Fatal(err)
	}
	h := m.Handler()
	w := get(t, h, "/player_api.php?username=abonado-1&password=clave-segura", "10.0.0.5")
	if !strings.Contains(w.Body.String(), `"status":"Disabled"`) {
		t.Fatalf("status: %s", w.Body.String())
	}
	w = get(t, h, "/player_api.php?username=abonado-1&password=clave-segura&action=get_live_streams", "10.0.0.5")
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("streams of a cut subscriber: %s", w.Body.String())
	}
	if w = get(t, h, "/live/abonado-1/clave-segura/1.ts", "10.0.0.5"); w.Code != http.StatusForbidden {
		t.Fatalf("cut subscriber watched: %d", w.Code)
	}
}

func TestScreensLimit(t *testing.T) {
	m, f := newModule(t)
	seed(t, m, 1)
	f.mu.Lock()
	f.hold = true
	f.started = make(chan string, 4)
	f.mu.Unlock()
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()

	metas, _ := m.store.ChannelMetas([]string{"canal-local", "noticias"})
	first := srv.URL + "/live/abonado-1/clave-segura/" + itoa(int(metas["canal-local"].StreamID)) + ".ts"
	resp, err := http.Get(first)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	<-f.started

	// From the same address (a TV changing channel) the new stream takes the place of the old one.
	second := srv.URL + "/live/abonado-1/clave-segura/" + itoa(int(metas["noticias"].StreamID)) + ".ts"
	resp2, err := http.Get(second)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("zapping refused: %d", resp2.StatusCode)
	}
	<-f.started
	if _, err := io.ReadAll(resp.Body); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Logf("first stream ended: %v", err)
	}
	if n := m.screens.count(mustSub(t, m).ID); n != 1 {
		t.Fatalf("streams after zapping: %d", n)
	}

	// From another address the limit holds.
	r := httptest.NewRequest(http.MethodGet, "/live/abonado-1/clave-segura/"+itoa(int(metas["canal-local"].StreamID))+".ts", nil)
	r.RemoteAddr = "10.9.9.9:1234"
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { m.Handler().ServeHTTP(w, r); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("second address was let in")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("second address: %d", w.Code)
	}
}

func mustSub(t *testing.T, m *Module) Subscriber {
	t.Helper()
	s, err := m.store.Login("abonado-1", "clave-segura")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const dump = "-- MySQL dump\n" +
	"CREATE TABLE `streams_categories` (\n  `id` int NOT NULL,\n  `category_type` varchar(255),\n  `category_name` varchar(255),\n  `parent_id` int,\n  `cat_order` int,\n  PRIMARY KEY (`id`)\n);\n" +
	"INSERT INTO `streams_categories` VALUES (7,'live','Noticias',0,1),(8,'movie','Películas',0,2);\n" +
	"CREATE TABLE `streams` (\n  `id` int NOT NULL,\n  `type` int,\n  `category_id` text,\n  `stream_display_name` text,\n  `stream_icon` text,\n  `epg_channel_id` varchar(255)\n);\n" +
	"INSERT INTO `streams` VALUES (501,1,'[7]','NOTICIAS 24 FHD','http://logos/n.png','n24.gt'),(502,1,'[7]','Canal que no existe','',NULL),(600,2,'[8]','Una película','',NULL);\n" +
	"CREATE TABLE `bouquets` (\n  `id` int NOT NULL,\n  `bouquet_name` varchar(255),\n  `bouquet_channels` text,\n  `bouquet_order` int\n);\n" +
	"INSERT INTO `bouquets` VALUES (3,'Full','[501,502]',1);\n" +
	"CREATE TABLE `lines` (\n  `id` int NOT NULL,\n  `username` varchar(255),\n  `password` varchar(255),\n  `exp_date` int,\n  `admin_enabled` int,\n  `enabled` int,\n  `admin_notes` text,\n  `bouquet` text,\n  `max_connections` int\n);\n" +
	"INSERT INTO `lines` VALUES (1,'Cliente1','p4ss\\'word',1999999999,1,1,'nota','[3]',2),(2,'cortado','x',0,1,0,'','[3]',1),(3,'con espacio','x',0,1,1,'','[]',1);\n"

func TestImportDump(t *testing.T) {
	m, _ := newModule(t)
	dry, err := m.Import(ImportRequest{Data: dump, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.Lines != 2 || dry.LinesSkipped != 1 || dry.ChannelsMatched != 1 || len(dry.Unmatched) != 1 {
		t.Fatalf("dry run: %+v", dry)
	}
	if subs, _ := m.store.Subscribers(SubscriberFilter{}); len(subs) != 0 {
		t.Fatal("dry run wrote subscribers")
	}
	rep, err := m.Import(ImportRequest{Data: dump})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Lines != 2 || rep.Matches["501"] != "noticias" {
		t.Fatalf("import: %+v", rep)
	}
	// The old password, stream id and category id keep working.
	sub, err := m.store.Login("cliente1", "p4ss'word")
	if err != nil {
		t.Fatalf("migrated login: %v", err)
	}
	if sub.Screens != 2 || sub.ExpiresAt != 1999999999 || len(sub.Bouquets) != 1 || sub.Bouquets[0] != 3 {
		t.Fatalf("migrated line: %+v", sub)
	}
	metas, _ := m.store.ChannelMetas([]string{"noticias"})
	if metas["noticias"].StreamID != 501 || metas["noticias"].CategoryID != 7 || metas["noticias"].Logo != "http://logos/n.png" {
		t.Fatalf("migrated channel: %+v", metas["noticias"])
	}
	cut, err := m.store.Login("cortado", "x")
	if err != nil || cut.State != StateCut {
		t.Fatalf("disabled line: %v %+v", err, cut)
	}
	w := get(t, m.Handler(), "/live/cliente1/p4ss'word/501.ts", "10.0.0.8")
	if w.Body.String() != "TS:noticias:cliente1" {
		t.Fatalf("migrated stream: %d %s", w.Code, w.Body.String())
	}
}

func TestImportCSV(t *testing.T) {
	m, _ := newModule(t)
	if _, err := m.store.PutBouquet(Bouquet{ID: 4, Name: "Deportes"}); err != nil {
		t.Fatal(err)
	}
	csvData := "username,password,exp_date,max_connections,bouquets,enabled,notes\nana,secreto,0,3,4;9,1,vip\nluis,otro,0,1,,0,\n"
	rep, err := m.Import(ImportRequest{Data: csvData})
	if err != nil || rep.Lines != 2 {
		t.Fatalf("csv: %v %+v", err, rep)
	}
	ana, err := m.store.Login("ana", "secreto")
	if err != nil || ana.Screens != 3 || len(ana.Bouquets) != 1 || ana.Note != "vip" {
		t.Fatalf("ana: %v %+v", err, ana)
	}
}

func TestNormName(t *testing.T) {
	for in, want := range map[string]string{"NOTICIAS 24 FHD": "noticias24", "Canal Local HD": "canallocal", "Teleantioquia | SD": "teleantioquia", "Cañón 4K": "canon"} {
		if got := normName(in); got != want {
			t.Errorf("normName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestXtreamAcceptsAForm(t *testing.T) {
	m, _ := newModule(t)
	seed(t, m, 2)
	h := m.Handler()
	post := func(path, form string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.RemoteAddr = "10.0.0.6:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post("/player_api.php", "username=abonado-1&password=clave-segura"); !strings.Contains(w.Body.String(), `"auth":1`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := post("/player_api.php", "username=abonado-1&password=clave-segura&action=get_live_categories"); !strings.HasPrefix(w.Body.String(), "[{") {
		t.Fatalf("%s", w.Body.String())
	}
	if w := post("/get.php", "username=abonado-1&password=clave-segura&type=m3u_plus"); !strings.HasPrefix(w.Body.String(), "#EXTM3U") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestCreateColumnsOnOneLine(t *testing.T) {
	name, cols := createColumns("CREATE TABLE IF NOT EXISTS `streams` (`id` int NOT NULL AUTO_INCREMENT,`price` decimal(10,2) DEFAULT '0,5'," +
		"`stream_display_name` text COMMENT 'name, as shown',PRIMARY KEY (`id`),KEY `k` (`id`,`price`)) ENGINE=InnoDB")
	if name != "streams" || strings.Join(cols, ",") != "id,price,stream_display_name" {
		t.Fatalf("one line: %q %v", name, cols)
	}
	_, cols = createColumns("CREATE TABLE `streams_categories` (\n  `id` int NOT NULL,\n  `category_type` varchar(255),\n  `category_name` varchar(255),\n" +
		"  `parent_id` int,\n  `cat_order` int,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB;")
	if strings.Join(cols, ",") != "id,category_type,category_name,parent_id,cat_order" {
		t.Fatalf("mysqldump layout: %v", cols)
	}
}

func TestImportWarnsAboutRowsWithoutColumns(t *testing.T) {
	m, _ := newModule(t)
	data := "INSERT INTO `streams` VALUES (1,1,'[7]','Canal','',NULL);\n" +
		"CREATE TABLE `lines` (\n  `id` int,\n  `username` varchar(255),\n  `password` varchar(255)\n);\nINSERT INTO `lines` VALUES (1,'ana','clave');\n"
	rep, err := m.Import(ImportRequest{Data: data, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Lines != 1 || len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], "table streams") {
		t.Fatalf("warning: %+v", rep)
	}
	// Nothing readable at all: the error says why.
	if _, err := m.Import(ImportRequest{Data: "INSERT INTO `lines` VALUES (1,'ana','clave');\n", DryRun: true}); err == nil || !strings.Contains(err.Error(), "column list") {
		t.Fatalf("no columns: %v", err)
	}
}
