package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/dvb"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/service"
	"nodo/agent/internal/softcam"
	descramblemod "nodo/agent/modules/descramble"
	dvbmod "nodo/agent/modules/dvb"
)

func TestImportAstraConfigReceiversAndServers(t *testing.T) {
	st, _ := softcam.OpenStore(t.TempDir())
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	reg := dvb.NewRegistry(ctx, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), func([]dvb.Adapter) error { return nil })
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist,
		Modules: []module.Module{descramblemod.New(st, &softcam.Holder{}), dvbmod.New(reg)}}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	auth := "Bearer " + token
	doc := `{"dvb_tune":[
	 {"id":"11050","adapter":7,"type":"S2","tp":"11050:V:30000","lnb":"9750:10600:11700","enable":true},
	 {"id":"11090","adapter":3,"frequency":11090,"polarization":"V","symbolrate":30000,"lnb":"9750"},
	 {"id":"bad","adapter":1}],
	 "softcam":[{"id":"new","type":"newcamd","host":"cam.example","port":59002,"user":"u1","pass":"secreto-xyz","key":"0102030405060708091011121314"}]}`
	resp, out := do(t, srv, "POST", "/api/v1/import/astra-config?dryRun=1", auth, doc)
	if resp.StatusCode != 200 || strings.Contains(out, "secreto-xyz") || strings.Contains(out, "0102030405060708091011121314") {
		t.Fatalf("dry run: %d %s", resp.StatusCode, out)
	}
	if len(reg.List()) != 0 || len(st.Public()) != 0 {
		t.Fatal("a dry run saved something")
	}
	resp, out = do(t, srv, "POST", "/api/v1/import/astra-config", auth, doc)
	if resp.StatusCode != 200 || !strings.Contains(out, `"receiversCreated":2`) || !strings.Contains(out, `"serversCreated":1`) || strings.Contains(out, "secreto-xyz") {
		t.Fatalf("import: %d %s", resp.StatusCode, out)
	}
	if len(reg.List()) != 2 || len(st.Public()) != 1 {
		t.Fatalf("saved %d receivers, %d servers", len(reg.List()), len(st.Public()))
	}
	// Second run: nothing is overwritten.
	_, out = do(t, srv, "POST", "/api/v1/import/astra-config", auth, doc)
	if !strings.Contains(out, `"receiversCreated":0`) || !strings.Contains(out, `"serversCreated":0`) {
		t.Fatalf("second run: %s", out)
	}
	if srv := st.Servers(); len(srv) != 1 || srv[0].Password != "secreto-xyz" {
		t.Fatal("the saved server lost its password")
	}
}

func TestServicesImportKnowsTheReceiversOfTheSameFile(t *testing.T) {
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := dvb.NewRegistry(ctx, nil, log, func([]dvb.Adapter) error { return nil })
	mgr := service.NewManager(ctx, media.Config{DVB: reg}, log, nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist, Modules: []module.Module{dvbmod.New(reg)}}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	doc := `{"dvb_tune":[{"id":"11050","adapter":7,"type":"S2","frequency":"11050","polarization":"V","symbolrate":"27900","modulation":"PSK8","fec":"2/3"}],
	 "make_stream":[{"id":"a","name":"A","type":"spts","input":["dvb://11050#pnr=100"],"output":["udp://239.255.9.9:1234"],"map":"pmt=1000, audio=1001, video=1009","set_pnr":"100"}]}`
	_, out := do(t, srv, "POST", "/api/v1/services/import/astra?dryRun=1", "Bearer "+token, doc)
	if !strings.Contains(out, `"status":"ok"`) || strings.Contains(out, "unknown DVB receiver") {
		t.Fatalf("the service should be importable: %s", out)
	}
	_, out = do(t, srv, "POST", "/api/v1/import/astra-config?dryRun=1", "Bearer "+token, doc)
	if !strings.Contains(out, `"receiversCreated":0`) || strings.Contains(out, `"status":"error"`) {
		t.Fatalf("PSK8 must be understood: %s", out)
	}
}

func TestAstraConfigWithoutReceiversAnswersEmptyLists(t *testing.T) {
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	_, out := do(t, srv, "POST", "/api/v1/import/astra-config?dryRun=1", "Bearer "+token, `{"make_stream":[],"dvb_tune":[],"softcam":[]}`)
	if strings.Contains(out, "null") {
		t.Fatalf("lists must be [] and not null (the panel iterates them): %s", out)
	}
}

func TestCPUProfileAnswersATextReport(t *testing.T) {
	hist, _ := audit.Open("")
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	srv := httptest.NewServer(New(Config{Token: token, Audit: hist}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	stop := make(chan struct{})
	go func() { // something to sample
		for x := 0; ; x++ {
			select {
			case <-stop:
				return
			default:
				_ = strings.Repeat("x", 100+x%7)
			}
		}
	}()
	defer close(stop)
	resp, out := do(t, srv, "GET", "/api/v1/debug/cpu?seconds=1", "Bearer "+token, "")
	if resp.StatusCode != 200 || !strings.Contains(out, "== flat") {
		t.Fatalf("%d %s", resp.StatusCode, out)
	}
}
