package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tarball(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"nodo-agent_v9.9.9_linux_amd64/install.sh": "#!/bin/sh", "nodo-agent_v9.9.9_linux_amd64/nodo-agent": content} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func releaseServer(t *testing.T, tgz []byte, sum string) *httptest.Server {
	t.Helper()
	file := "nodo-agent_v9.9.9_linux_amd64.tar.gz"
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/tag/v9.9.9", http.StatusFound) })
	mux.HandleFunc("/tag/v9.9.9", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/download/v9.9.9/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "%s  %s\n", sum, file) })
	mux.HandleFunc("/download/v9.9.9/"+file, func(w http.ResponseWriter, r *http.Request) { w.Write(tgz) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateDownloadsVerifiesAndReplaces(t *testing.T) {
	tgz := tarball(t, "NEW BINARY")
	h := sha256.Sum256(tgz)
	srv := releaseServer(t, tgz, hex.EncodeToString(h[:]))
	c := srv.Client()
	if v, err := latestVersion(c, srv.URL); err != nil || v != "v9.9.9" {
		t.Fatalf("latest = %q, %v", v, err)
	}
	bin, err := fetchBinary(c, srv.URL, "v9.9.9", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(bin)
	dst := filepath.Join(t.TempDir(), "nodo-agent")
	if err := os.WriteFile(dst, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(dst, bin); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != "NEW BINARY" {
		t.Fatalf("binary = %q", got)
	}
	if st, _ := os.Stat(dst); st.Mode()&0o111 == 0 {
		t.Fatal("not executable")
	}
}

func TestUpdateRefusesATamperedDownload(t *testing.T) {
	tgz := tarball(t, "NEW BINARY")
	srv := releaseServer(t, tgz, strings.Repeat("0", 64))
	if _, err := fetchBinary(srv.Client(), srv.URL, "v9.9.9", "amd64"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v", err)
	}
}

func TestChecksumFor(t *testing.T) {
	list := "aa  ./other.tar.gz\nBB *wanted.tar.gz\n"
	if s, err := checksumFor(list, "wanted.tar.gz"); err != nil || s != "bb" {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := checksumFor(list, "missing.tar.gz"); err == nil {
		t.Fatal("expected error")
	}
}

func TestBackupAndRestoreData(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "services.json"), []byte("one"), 0o600)
	os.WriteFile(filepath.Join(d, "softcam.json"), []byte("cam"), 0o600)
	for i := 0; i < 5; i++ {
		if _, err := backupData(d, "v0.0."+string(rune('0'+i))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * time.Millisecond)
	}
	all, _ := filepath.Glob(filepath.Join(d, "backups", "*"))
	if len(all) != keepBackups {
		t.Fatalf("kept %d backups, want %d", len(all), keepBackups)
	}
	os.WriteFile(filepath.Join(d, "services.json"), []byte("broken"), 0o600)
	if err := restoreData(latestBackup(d), d); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "services.json")); string(b) != "one" {
		t.Fatalf("restored %q", b)
	}
}

func TestUpdatesDownloadTheirOwnEdition(t *testing.T) {
	defer func(e Edition) { edition = e }(edition)
	for _, c := range []struct{ name, want string }{{"full", "nodo-agent"}, {"", "nodo-agent"}, {"site", "nodo-agent-site"}} {
		edition = Edition{Name: c.name}
		if got := assetPrefix(); got != c.want {
			t.Errorf("edition %q: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUpdateSendsTheServiceEditionToItsPackage(t *testing.T) {
	old := edition
	edition = Edition{Name: "service", NoMediaMTX: true}
	defer func() { edition = old }()
	var out bytes.Buffer
	err := runUpdate([]string{"-check"}, &out)
	if err == nil || !strings.Contains(err.Error(), "install.sh") {
		t.Fatalf("service update: %v", err)
	}
}

func TestUpdateRefusesAPlainHTTPMirrorUnlessAccepted(t *testing.T) {
	for _, c := range []struct {
		base     string
		insecure bool
		ok       bool
	}{
		{defaultReleases, false, true},
		{"https://mirror.example/nodo", false, true},
		{"http://127.0.0.1:8080/nodo", false, true},
		{"http://[::1]:8080", false, true},
		{"http://localhost:8080", false, true},
		{"http://192.0.2.10/nodo", false, false},
		{"http://192.0.2.10/nodo", true, true},
		{"HTTP://mirror.example/nodo", false, false},
		{"http://127.0.0.1.mirror.example/nodo", false, false},
		{"ftp://mirror.example", true, false},
		{"mirror.example/nodo", true, false},
	} {
		if err := checkMirror(c.base, c.insecure); (err == nil) != c.ok {
			t.Errorf("checkMirror(%q, %v) = %v", c.base, c.insecure, err)
		}
	}
	defer func(e Edition) { edition = e }(edition)
	edition = Edition{Name: "full"}
	// Refused before anything is asked of the mirror, and the message carries the command that accepts it.
	err := runUpdate([]string{"-check", "-base", "http://192.0.2.10/nodo"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "update -base http://192.0.2.10/nodo -insecure-base") {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateDoesNotFollowARedirectToPlainHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://192.0.2.10/tag/v9.9.9", http.StatusFound)
	}))
	defer srv.Close()
	if _, err := latestVersion(updateClient(false), srv.URL); err == nil || !strings.Contains(err.Error(), "plain http") {
		t.Fatalf("err = %v", err)
	}
}
