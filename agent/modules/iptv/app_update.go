package iptv

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
)

// The Android app updates itself from the node, with no store: the operator uploads the new APK in the panel, Nodo
// reads its package and version from the APK itself, and every app with an older version offers it on the TV. Android
// installs it only when it is signed with the same key as the installed app, so a wrong file cannot replace it.

// maxAPK is the largest APK accepted.
const maxAPK = 64 << 20

// AppRelease is the APK the node offers.
type AppRelease struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	Uploaded    int64  `json:"uploaded"`
}

// AppUpdate is what a TV reads in its status: the newest app on the node, for it to compare with its own.
type AppUpdate struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName,omitempty"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	// URL is where the app downloads it, with its device token.
	URL string `json:"url"`
}

func (m *Module) appDir() string { return filepath.Join(m.dir, "iptv-app") }

// appRelease reads the offered release; nil when there is none.
func (m *Module) appRelease() *AppRelease {
	b, err := os.ReadFile(filepath.Join(m.appDir(), "release.json"))
	if err != nil {
		return nil
	}
	var r AppRelease
	if json.Unmarshal(b, &r) != nil || r.VersionCode <= 0 {
		return nil
	}
	return &r
}

// SetApp stores an APK as the release the TVs are offered, replacing the one before.
func (m *Module) SetApp(apk []byte) (AppRelease, error) {
	if len(apk) == 0 || len(apk) > maxAPK {
		return AppRelease{}, fmt.Errorf("%w: the APK is up to %d MB", ErrInvalid, maxAPK>>20)
	}
	info, err := readAPK(bytes.NewReader(apk), int64(len(apk)))
	if err != nil {
		return AppRelease{}, err
	}
	sum := sha256.Sum256(apk)
	rel := AppRelease{Package: info.Package, VersionCode: info.VersionCode, VersionName: info.VersionName, Size: int64(len(apk)),
		SHA256: hex.EncodeToString(sum[:]), Uploaded: time.Now().Unix()}
	if err := os.MkdirAll(m.appDir(), 0o750); err != nil {
		return AppRelease{}, err
	}
	meta, _ := json.Marshal(rel)
	// The APK first and the release last: a TV never reads a release whose file is not there yet.
	for _, f := range []struct {
		name string
		data []byte
	}{{"nodo-tv.apk", apk}, {"release.json", meta}} {
		tmp := filepath.Join(m.appDir(), "."+f.name)
		if err := os.WriteFile(tmp, f.data, 0o640); err != nil {
			return AppRelease{}, err
		}
		if err := os.Rename(tmp, filepath.Join(m.appDir(), f.name)); err != nil {
			return AppRelease{}, err
		}
	}
	return rel, nil
}

// DeleteApp stops offering an update; the TVs keep the version they have.
func (m *Module) DeleteApp() error {
	err := os.RemoveAll(m.appDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// appUpdate is the release as a TV sees it.
func (m *Module) appUpdate() *AppUpdate {
	r := m.appRelease()
	if r == nil {
		return nil
	}
	return &AppUpdate{Package: r.Package, VersionCode: r.VersionCode, VersionName: r.VersionName, Size: r.Size, SHA256: r.SHA256,
		URL: deviceAPI + "/app.apk"}
}

// getApp answers GET /api/v1/iptv/app: the release on offer, or {} when there is none.
func (m *Module) getApp(w http.ResponseWriter, _ *http.Request) {
	if r := m.appRelease(); r != nil {
		httpx.WriteJSON(w, http.StatusOK, r)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct{}{})
}

// putApp takes PUT /api/v1/iptv/app with {"data": the APK in base64 or as a data: URL}, like the panel's pictures.
func (m *Module) putApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, maxAPK*4/3+1024) {
		return
	}
	b64 := in.Data
	if i := strings.Index(b64, ";base64,"); strings.HasPrefix(b64, "data:") && i > 0 {
		b64 = b64[i+len(";base64,"):]
	}
	apk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		fail(w, fmt.Errorf("%w: the APK is not base64", ErrInvalid))
		return
	}
	rel, err := m.SetApp(apk)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

func (m *Module) deleteApp(w http.ResponseWriter, _ *http.Request) {
	if err := m.DeleteApp(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deviceApp answers GET /nodo/v1/app.apk: the APK, for a registered device only (pending ones too, so a TV can update
// before the operator enables it). Ranges are served, so a broken download resumes.
func (m *Module) deviceApp(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.device(w, r, bearer(r)); !ok {
		return
	}
	rel := m.appRelease()
	f, err := os.Open(filepath.Join(m.appDir(), "nodo-tv.apk"))
	if rel == nil || err != nil {
		problem(w, http.StatusNotFound, "sin_actualizacion", "the node offers no app update")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("ETag", `"`+rel.SHA256+`"`)
	http.ServeContent(w, r, "nodo-tv.apk", time.Unix(rel.Uploaded, 0), f)
}
