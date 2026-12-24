package radio

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The booth program (apps/radio-encoder) learns of a new version from its own server, with no store: the operator
// uploads the installer in the panel, Nodo reads its version from the file itself, and every older booth says so and
// offers to download it. The person at the booth runs it: nothing installs by itself.

const (
	cabinaDir = "radio-cabina"
	cabinaMax = 64 << 20
	// cabinaPath is where booths ask on the radio port, with their input's password like /nodo/check.
	cabinaPath = "/nodo/cabina"
)

// cabinaRelease is the installer the server offers.
type cabinaRelease struct {
	Version  string `json:"version"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Uploaded int64  `json:"uploaded"`
}

var cabinaVersion = regexp.MustCompile(`^\d{1,5}\.\d{1,5}\.\d{1,5}$`)

func (m *Module) cabinaFile(name string) string { return filepath.Join(m.dir, cabinaDir, name) }

// cabina is the release on offer; nil when there is none.
func (m *Module) cabina() *cabinaRelease {
	b, err := os.ReadFile(m.cabinaFile("release.json"))
	var r cabinaRelease
	if err != nil || json.Unmarshal(b, &r) != nil || !cabinaVersion.MatchString(r.Version) {
		return nil
	}
	return &r
}

// installerVersion reads the version of a booth installer from the file's own version resource.
func installerVersion(exe []byte) (string, error) {
	bad := fmt.Errorf("%w: that is not a Nodo Radio Cabina installer (nodo-radio-cabina-<version>-setup.exe)", ErrInvalid)
	f, err := pe.NewFile(bytes.NewReader(exe))
	if err != nil {
		return "", bad
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		return "", bad
	}
	rsrc, err := s.Data()
	if err != nil {
		return "", bad
	}
	version := resourceString(rsrc, "ProductVersion")
	if !strings.HasPrefix(resourceString(rsrc, "FileDescription"), "Instalador de Nodo Radio Cabina") || !cabinaVersion.MatchString(version) {
		return "", bad
	}
	return version, nil
}

// resourceString is a value of a VERSIONINFO resource: its name in UTF-16, zeros up to a multiple of 4, the value.
func resourceString(rsrc []byte, key string) string {
	var k []byte
	for _, u := range utf16.Encode([]rune(key + "\x00")) {
		k = append(k, byte(u), byte(u>>8))
	}
	i := bytes.Index(rsrc, k)
	if i < 0 {
		return ""
	}
	var out []uint16
	for i += len(k); i+1 < len(rsrc) && len(out) < 200; i += 2 {
		u := uint16(rsrc[i]) | uint16(rsrc[i+1])<<8
		if u == 0 && len(out) > 0 {
			break
		}
		if u != 0 {
			out = append(out, u)
		}
	}
	return string(utf16.Decode(out))
}

// ---- for the booths ----

// boothInput is whose password a booth's question carries; it answers the wrong ones, which count like a source's.
func (s *server) boothInput(c net.Conn, req *http.Request) (Station, Input, bool) {
	ip := clientIP(c, req.Header)
	if s.m.banned(ip) {
		respond(c, http.StatusTooManyRequests, "text/plain", nil, "too many wrong passwords, wait a minute\n")
		return Station{}, Input{}, false
	}
	id := strings.TrimPrefix(req.URL.Query().Get("mount"), "/")
	_, pass, _ := req.BasicAuth()
	st, in, _, ok := s.m.byPassword(id, pass)
	if ok {
		return st, in, true
	}
	if _, _, exists := s.m.lookup(id); !exists && id != "" { // without a station the password was tried on them all
		respond(c, http.StatusNotFound, "text/plain", nil, "no such station\n")
		return st, in, false
	}
	s.m.failed(ip)
	respond(c, http.StatusUnauthorized, "text/plain", http.Header{"WWW-Authenticate": {`Basic realm="Icecast2 Server"`}}, "wrong password\n")
	return st, in, false
}

// cabina answers GET /nodo/cabina (the release on offer, {} without one) and /nodo/cabina/setup.exe.
func (s *server) cabina(c net.Conn, req *http.Request, file string) {
	if file != "" && file != "/setup.exe" {
		respond(c, http.StatusNotFound, "text/plain", nil, "not found\n")
		return
	}
	if _, _, ok := s.boothInput(c, req); !ok {
		return
	}
	rel := s.m.cabina()
	if file == "" {
		body := []byte("{}")
		if rel != nil {
			body, _ = json.Marshal(rel)
		}
		respondBytes(c, http.StatusOK, "application/json", nil, body)
		return
	}
	data, err := os.ReadFile(s.m.cabinaFile("setup.exe"))
	if rel == nil || err != nil {
		respond(c, http.StatusNotFound, "text/plain", nil, "no installer\n")
		return
	}
	respondBytes(c, http.StatusOK, "application/octet-stream", nil, data)
}

// ---- API ----

func (m *Module) cabinaRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/cabina", r.Admin(m.getCabina))
	r.Mux.HandleFunc("PUT "+base+"/cabina", r.Admin(m.putCabina))
	r.Mux.HandleFunc("DELETE "+base+"/cabina", r.Admin(m.deleteCabina))
}

func (m *Module) getCabina(w http.ResponseWriter, _ *http.Request) {
	if r := m.cabina(); r != nil {
		httpx.WriteJSON(w, http.StatusOK, r)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct{}{})
}

// putCabina takes the installer as {"data": "<base64>"}.
func (m *Module) putCabina(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, cabinaMax/3*4+4096) {
		return
	}
	exe, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil || len(exe) > cabinaMax {
		fail(w, fmt.Errorf("%w: the installer is base64, up to %d MiB", ErrInvalid, cabinaMax>>20))
		return
	}
	version, err := installerVersion(exe)
	if err != nil {
		fail(w, err)
		return
	}
	sum := sha256.Sum256(exe)
	rel := cabinaRelease{Version: version, Size: int64(len(exe)), SHA256: hex.EncodeToString(sum[:]), Uploaded: time.Now().Unix()}
	meta, _ := json.Marshal(rel)
	m.mu.Lock()
	defer m.mu.Unlock()
	// The installer first and the release last: a booth never reads a release whose file is not there yet.
	if err := errors.Join(writeHold(m.cabinaFile("setup.exe"), exe), writeHold(m.cabinaFile("release.json"), meta)); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

func (m *Module) deleteCabina(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.RemoveAll(filepath.Join(m.dir, cabinaDir)); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
