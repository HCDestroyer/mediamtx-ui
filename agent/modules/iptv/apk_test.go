package iptv

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"os"
	"testing"
)

func TestReadManifest(t *testing.T) {
	data, err := os.ReadFile("testdata/AndroidManifest.bin") // from Nodo TV 0.6.0's own APK
	if err != nil {
		t.Fatal(err)
	}
	info, err := readManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	if info.Package != "com.nodo.tv.debug" || info.VersionCode != 6 || info.VersionName != "0.6.0-debug" {
		t.Fatalf("got %+v", info)
	}
	// The same manifest inside a zip, as an APK carries it.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("AndroidManifest.xml")
	_, _ = w.Write(data)
	_ = z.Close()
	if got, err := readAPK(bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil || got != info {
		t.Fatalf("from the zip: %+v %v", got, err)
	}
	if _, err := readAPK(bytes.NewReader([]byte("not a zip")), 9); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a non-APK is refused, got %v", err)
	}
	for _, cut := range []int{0, 7, 100, len(data) / 2} {
		if _, err := readManifest(data[:cut]); err == nil {
			t.Fatalf("a manifest cut at %d bytes should be refused", cut)
		}
	}
}

func TestAppUpdateIsOfferedToTheTVs(t *testing.T) {
	m, _ := newModule(t)
	a := &app{t: t, h: m.Handler(), ip: "10.20.0.7"}
	st := a.status(a.do(http.MethodPost, "/nodo/v1/equipos", Registration{MAC: "aa-bb-cc-00-00-09", Kind: "android_tv", Tests: map[string]bool{"hls": true}}))
	a.token = st.Token
	if st.App != nil {
		t.Fatalf("no update uploaded, got %+v", st.App)
	}
	if w := a.do(http.MethodGet, "/nodo/v1/app.apk", nil); w.Code != http.StatusNotFound {
		t.Fatalf("download with nothing uploaded: %d", w.Code)
	}

	manifest, err := os.ReadFile("testdata/AndroidManifest.bin")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("AndroidManifest.xml")
	_, _ = w.Write(manifest)
	w, _ = z.Create("classes.dex")
	_, _ = w.Write(bytes.Repeat([]byte("dex"), 1000))
	_ = z.Close()
	if _, err := m.SetApp([]byte("PK not really")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a broken APK is refused, got %v", err)
	}
	rel, err := m.SetApp(buf.Bytes())
	if err != nil || rel.VersionCode != 6 || rel.Size != int64(buf.Len()) || len(rel.SHA256) != 64 {
		t.Fatalf("%+v %v", rel, err)
	}

	st = a.status(a.do(http.MethodGet, "/nodo/v1/equipo", nil))
	if st.App == nil || st.App.VersionCode != 6 || st.App.Package != "com.nodo.tv.debug" || st.App.URL != "/nodo/v1/app.apk" || st.App.SHA256 != rel.SHA256 {
		t.Fatalf("a waiting TV is offered the update too: %+v", st.App)
	}
	got := a.do(http.MethodGet, "/nodo/v1/app.apk", nil)
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), buf.Bytes()) || got.Header().Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("download: %d %d bytes", got.Code, got.Body.Len())
	}
	// Without a device token there is nothing to download.
	a.token = "nope"
	if w := a.do(http.MethodGet, "/nodo/v1/app.apk", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("download without a device: %d", w.Code)
	}
	if err := m.DeleteApp(); err != nil || m.appUpdate() != nil {
		t.Fatalf("delete: %v", err)
	}
}
