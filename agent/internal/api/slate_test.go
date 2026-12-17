package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
	"nodo/agent/internal/slate"
)

func newSlateServer(t *testing.T) (*httptest.Server, *auth.Store, *service.Manager) {
	t.Helper()
	accounts, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store, err := slate.Open(t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	mgr := service.NewManager(ctx, media.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nopStore{})
	mgr.SetSlates(store)
	srv := httptest.NewServer(New(Config{Token: token, Info: Info{Version: "test"}, Accounts: accounts, Limiter: auth.NewLimiter(3, time.Hour, time.Hour), Slate: store}, mgr))
	t.Cleanup(func() { srv.Close(); mgr.StopAll(); cancel() })
	return srv, accounts, mgr
}

func upload(t *testing.T, srv *httptest.Server, authz string, data []byte) (*http.Response, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(data)})
	return do(t, srv, "POST", "/api/v1/slate/images", authz, string(body))
}

func smallPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 36))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSlateAPIRolesAndPictures(t *testing.T) {
	srv, accounts, _ := newSlateServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	admin, op, viewer := login(t, srv, "admin", "correct horse"), login(t, srv, "olga", "operator password"), login(t, srv, "vera", "viewer password!")

	// Everyone signed in can read the settings; they start switched off.
	resp, body := do(t, srv, "GET", "/api/v1/slate", viewer, "")
	var v slateView
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &v) != nil || v.Default.Enabled || len(v.Images) != 0 {
		t.Fatalf("view: %d %s", resp.StatusCode, body)
	}
	// Only an administrator changes the default.
	if resp, _ := do(t, srv, "PUT", "/api/v1/slate", op, `{"enabled":true}`); resp.StatusCode != 403 {
		t.Fatalf("an operator changing the default: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "PUT", "/api/v1/slate", admin, `{"enabled":true,"text":"Pronto","afterSec":20}`); resp.StatusCode != 200 {
		t.Fatalf("the admin changing the default: %d", resp.StatusCode)
	}
	for _, bad := range []string{`{"afterSec":1}`, `{"text":"` + strings.Repeat("x", 80) + `"}`, `{"image":"../../etc/passwd"}`, `{"image":"0123456789abcdef.png"}`, `{"bogus":1}`} {
		if resp, _ := do(t, srv, "PUT", "/api/v1/slate", admin, bad); resp.StatusCode < 400 {
			t.Errorf("%s accepted: %d", bad, resp.StatusCode)
		}
	}
	if _, body := do(t, srv, "GET", "/api/v1/slate", admin, ""); !strings.Contains(body, `"text":"Pronto"`) {
		t.Fatalf("a refused change must leave the saved default alone: %s", body)
	}

	// Pictures: a viewer cannot upload, an operator can, anything that is not a PNG/JPEG is refused by its bytes.
	if resp, _ := upload(t, srv, viewer, smallPNG(t)); resp.StatusCode != 403 {
		t.Fatalf("a viewer uploading: %d", resp.StatusCode)
	}
	resp, body = upload(t, srv, op, smallPNG(t))
	var up struct{ ID string }
	if resp.StatusCode != 201 || json.Unmarshal([]byte(body), &up) != nil || !slate.IsImageID(up.ID) {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	for name, data := range map[string][]byte{
		"svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html":   []byte("<html><script>alert(1)</script></html>"),
		"empty":  nil,
		"oversz": append(smallPNG(t), make([]byte, slate.MaxImageBytes)...),
	} {
		if resp, _ := upload(t, srv, op, data); resp.StatusCode < 400 {
			t.Errorf("%s accepted: %d", name, resp.StatusCode)
		}
	}

	// It is served back as JSON for the panel's thumbnail.
	resp, body = do(t, srv, "GET", "/api/v1/slate/images/"+up.ID, viewer, "")
	var back struct{ ContentType, Data string }
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &back) != nil || back.ContentType != "image/png" || back.Data == "" {
		t.Fatalf("image: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/slate/images", op, `{"data":"%%%not base64"}`); resp.StatusCode != 400 {
		t.Fatalf("bad base64: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "GET", "/api/v1/slate/images/..%2F..%2Fetc%2Fpasswd", viewer, ""); resp.StatusCode != 404 {
		t.Fatalf("a path as id: %d", resp.StatusCode)
	}

	// A picture in use cannot be deleted: not by the default, not by a service.
	if resp, _ := do(t, srv, "PUT", "/api/v1/slate", admin, `{"enabled":true,"image":"`+up.ID+`"}`); resp.StatusCode != 200 {
		t.Fatalf("default with picture: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/slate/images/"+up.ID, op, ""); resp.StatusCode != 409 {
		t.Fatalf("deleting the default's picture: %d", resp.StatusCode)
	}
	_, _ = do(t, srv, "PUT", "/api/v1/slate", admin, `{}`)
	svc := strings.Replace(goodService, `"enabled": false,`, `"enabled": false, "slate": {"mode":"on","image":"`+up.ID+`"},`, 1)
	if resp, body := do(t, srv, "POST", "/api/v1/services", op, svc); resp.StatusCode != 201 {
		t.Fatalf("service with slate: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/slate/images/"+up.ID, op, ""); resp.StatusCode != 409 {
		t.Fatalf("deleting a service's picture: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/services/deportes-hd", op, ""); resp.StatusCode != 204 {
		t.Fatalf("delete service: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "DELETE", "/api/v1/slate/images/"+up.ID, op, ""); resp.StatusCode != 204 {
		t.Fatalf("deleting an unused picture: %d", resp.StatusCode)
	}
}

func TestSlateRoutesAbsentWithoutStore(t *testing.T) {
	srv := newServer(t)
	if resp, _ := do(t, srv, "GET", "/api/v1/slate", "Bearer "+token, ""); resp.StatusCode != 404 {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

// The panel's preview is drawn by the agent: a small PNG of exactly the card the channel would carry.
func TestSlatePreview(t *testing.T) {
	srv, accounts, _ := newSlateServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	op, viewer := login(t, srv, "olga", "operator password"), login(t, srv, "vera", "viewer password!")
	if resp, _ := do(t, srv, "POST", "/api/v1/slate/preview", viewer, `{}`); resp.StatusCode != 403 {
		t.Fatalf("a viewer edits no channel: %d", resp.StatusCode)
	}
	resp, body := do(t, srv, "POST", "/api/v1/slate/preview", op, `{"title":"Deportes HD","text":"Volvemos","background":"bars"}`)
	var out struct{ ContentType, Data string }
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &out) != nil || out.ContentType != "image/png" {
		t.Fatalf("%d %.200s", resp.StatusCode, body)
	}
	raw, _ := base64.StdEncoding.DecodeString(out.Data)
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || img.Bounds().Dx() != slate.PreviewWidth || img.Bounds().Dy() != slate.PreviewHeight {
		t.Fatalf("%v %v", err, img)
	}
	for _, bad := range []string{`{"background":"plaid"}`, `{"title":"` + strings.Repeat("x", 40) + `"}`, `{"text":"a\nb"}`} {
		if resp, _ := do(t, srv, "POST", "/api/v1/slate/preview", op, bad); resp.StatusCode != 422 {
			t.Errorf("%s: %d", bad, resp.StatusCode)
		}
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/slate/preview", "", `{}`); resp.StatusCode != 401 {
		t.Fatalf("without signing in: %d", resp.StatusCode)
	}
	// With a picture: drawn with the text over it, or alone; a picture that does not exist is a 404.
	pic := image.NewRGBA(image.Rect(0, 0, 64, 36))
	var pb bytes.Buffer
	_ = png.Encode(&pb, pic)
	resp, body = do(t, srv, "POST", "/api/v1/slate/images", op, `{"data":"`+base64.StdEncoding.EncodeToString(pb.Bytes())+`"}`)
	var up struct{ ID string }
	if resp.StatusCode != 201 || json.Unmarshal([]byte(body), &up) != nil {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	for _, hide := range []string{"false", "true"} {
		if resp, body := do(t, srv, "POST", "/api/v1/slate/preview", op, `{"title":"Deportes HD","image":"`+up.ID+`","hideText":`+hide+`}`); resp.StatusCode != 200 {
			t.Fatalf("picture, hideText %s: %d %s", hide, resp.StatusCode, body)
		}
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/slate/preview", op, `{"image":"0123456789abcdef.png"}`); resp.StatusCode != 404 {
		t.Fatalf("missing picture: %d", resp.StatusCode)
	}
}

func TestProbeRoute(t *testing.T) {
	srv, accounts, _ := newSlateServer(t)
	_ = accounts.Create("admin", "correct horse")
	_ = accounts.Add("olga", "operator password", auth.RoleOperator)
	_ = accounts.Add("vera", "viewer password!", auth.RoleViewer)
	op, viewer := login(t, srv, "olga", "operator password"), login(t, srv, "vera", "viewer password!")
	if resp, _ := do(t, srv, "POST", "/api/v1/probe", viewer, `{"url":"udp://239.1.1.1:1234"}`); resp.StatusCode != 403 {
		t.Fatalf("a viewer cannot open inputs: %d", resp.StatusCode)
	}
	if resp, _ := do(t, srv, "POST", "/api/v1/probe", op, `{}`); resp.StatusCode != 400 {
		t.Fatalf("empty body: %d", resp.StatusCode)
	}
	for _, bad := range []string{`{"url":"nope"}`, `{"url":"dvb://0#freq=11000"}`} {
		if resp, body := do(t, srv, "POST", "/api/v1/probe", op, bad); resp.StatusCode != 422 {
			t.Errorf("%s: %d %s", bad, resp.StatusCode, body)
		}
	}
}
