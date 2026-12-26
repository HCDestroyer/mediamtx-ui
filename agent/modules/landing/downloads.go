package landing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"nodo/agent/internal/httpx"
)

// The apps people download from the landing: one entry per app and kind of device, each with its published versions.
// The installers live in <data>/landing-downloads and are served from the service itself.

const (
	downloadDir  = "landing-downloads"
	downloadMax  = 400 << 20
	maxDownloads = 30
	maxReleases  = 20
	maxSteps     = 10
)

var (
	versionRe  = regexp.MustCompile(`^[0-9][0-9A-Za-z.+-]{0,30}$`)
	fileNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,100}\.(apk|exe|msi|ipk|wgt|zip|dmg|deb)$`)
	badNameRe  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	products   = []string{"play", "radio", "enlace", "estudio"}
)

// installerMagic are the first bytes of each kind of installer: a wrong file is refused before it is published.
var installerMagic = map[string][]byte{
	".apk": []byte("PK\x03\x04"), ".wgt": []byte("PK\x03\x04"), ".zip": []byte("PK\x03\x04"), ".exe": []byte("MZ"),
	".msi": []byte("\xd0\xcf\x11\xe0"), ".ipk": []byte("!<arch>\n"), ".deb": []byte("!<arch>\n"),
}

// Release is a published version of a download; File is its name in landing-downloads and in the link.
type Release struct {
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	At      int64  `json:"at"`
}

// Download is an app for a kind of device. Without releases the landing offers to ask for it.
type Download struct {
	ID       string    `json:"id"`
	Product  string    `json:"product"` // play | radio | enlace | estudio
	Icon     string    `json:"icon"`
	Name     string    `json:"name"`
	Text     string    `json:"text"`
	Steps    []string  `json:"steps"`
	Note     string    `json:"note"`
	Active   bool      `json:"active"`
	Releases []Release `json:"releases"` // the newest first
}

func normalizeDownloads(list []Download) []Download {
	for i := range list {
		if list[i].Steps == nil {
			list[i].Steps = []string{}
		}
		if list[i].Releases == nil {
			list[i].Releases = []Release{}
		}
	}
	return list
}

// cleanDownloads checks and trims the list the panel sends. The releases are never taken from it: they only change
// with the files.
func cleanDownloads(in []Download, current []Download) ([]Download, error) {
	if len(in) > maxDownloads {
		return nil, tooMany("downloads", maxDownloads)
	}
	out := make([]Download, 0, len(in))
	for _, d := range in {
		d.ID = strings.TrimSpace(d.ID)
		if !idRe.MatchString(d.ID) {
			return nil, fmt.Errorf("%w: the download id %q is 1 to 40 lower case letters, digits or dashes", ErrInvalid, d.ID)
		}
		if downloadIndex(out, d.ID) >= 0 {
			return nil, fmt.Errorf("%w: two downloads with the id %q", ErrInvalid, d.ID)
		}
		if !slices.Contains(products, d.Product) {
			return nil, fmt.Errorf("%w: the product of %q is play, radio, enlace or estudio", ErrInvalid, d.ID)
		}
		d.Icon = strings.ToLower(strings.TrimSpace(d.Icon))
		if !iconRe.MatchString(d.Icon) {
			return nil, fmt.Errorf("%w: %q is not an icon", ErrInvalid, d.Icon)
		}
		if d.Name = cleanText(d.Name, 80); d.Name == "" {
			return nil, fmt.Errorf("%w: the download %q has no name", ErrInvalid, d.ID)
		}
		d.Text, d.Note = cleanText(d.Text, 300), cleanText(d.Note, 300)
		var err error
		if d.Steps, err = cleanList(d.Steps, maxSteps, 300, "steps per download"); err != nil {
			return nil, err
		}
		d.Releases = nil
		if i := downloadIndex(current, d.ID); i >= 0 {
			d.Releases = current[i].Releases
		}
		out = append(out, d)
	}
	return normalizeDownloads(out), nil
}

func downloadIndex(list []Download, id string) int {
	return slices.IndexFunc(list, func(d Download) bool { return d.ID == id })
}

func (m *Module) downloadPath(file string) string { return filepath.Join(m.dir, downloadDir, file) }

// publicDownloads are the active ones. The caller holds mu.
func (m *Module) publicDownloads() []Download {
	out := []Download{}
	for _, d := range m.st.Downloads {
		if d.Active {
			out = append(out, d)
		}
	}
	return out
}

// serveDownload answers GET /sitio/descargas/{name}: an installer by its file name, or the newest one of a download by
// its id (a link that stays the same between versions).
func (m *Module) serveDownload(w http.ResponseWriter, r *http.Request) {
	name, file, latest := r.PathValue("name"), "", ""
	m.mu.Lock()
	for _, d := range m.st.Downloads {
		if !d.Active {
			continue
		}
		if d.ID == name && len(d.Releases) > 0 {
			latest = d.Releases[0].File
		}
		for _, rel := range d.Releases {
			if rel.File == name {
				file = rel.File
			}
		}
	}
	m.mu.Unlock()
	if latest != "" {
		w.Header().Set("Cache-Control", "no-cache")
		http.Redirect(w, r, "/sitio/descargas/"+latest, http.StatusFound)
		return
	}
	if file == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(m.downloadPath(file))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	if filepath.Ext(file) == ".apk" {
		h.Set("Content-Type", "application/vnd.android.package-archive") // Android offers to install it
	}
	h.Set("Content-Disposition", `attachment; filename="`+file+`"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "public, no-cache") // the same version may be uploaded again
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ---- the panel ----

func (m *Module) getDownloads(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.st.Downloads)
}

func (m *Module) putDownloads(w http.ResponseWriter, r *http.Request) {
	var in []Download
	if !httpx.DecodeBodyMax(w, r, &in, contentBody) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.st.Downloads
	next, err := cleanDownloads(in, old)
	if err != nil {
		fail(w, err)
		return
	}
	m.st.Downloads = next
	if err := m.save(); err != nil {
		m.st.Downloads = old
		fail(w, err)
		return
	}
	for _, d := range old {
		if downloadIndex(next, d.ID) < 0 {
			for _, rel := range d.Releases {
				_ = os.Remove(m.downloadPath(rel.File))
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, next)
}

// installerName is the safe file name of an upload; "" when it is not a kind of installer the landing gives.
func installerName(raw string) string {
	raw = raw[strings.LastIndexAny(raw, `/\`)+1:]
	name := strings.Trim(badNameRe.ReplaceAllString(strings.TrimSpace(raw), "-"), "-.")
	if ext := filepath.Ext(name); ext != "" {
		name = strings.TrimSuffix(name, ext) + strings.ToLower(ext)
	}
	if !fileNameRe.MatchString(name) {
		return ""
	}
	return name
}

// postRelease answers POST /api/v1/landing/downloads/{id}/files?version=&name=: the installer is the raw body. It
// becomes the newest version; the same version again replaces its file.
func (m *Module) postRelease(w http.ResponseWriter, r *http.Request) {
	id, version, name := r.PathValue("id"), strings.TrimSpace(r.URL.Query().Get("version")), installerName(r.URL.Query().Get("name"))
	if !versionRe.MatchString(version) {
		fail(w, fmt.Errorf("%w: the version is like 1.2.3", ErrInvalid))
		return
	}
	if name == "" {
		fail(w, fmt.Errorf("%w: the file is an APK, EXE, MSI, IPK, WGT, ZIP, DMG or DEB", ErrInvalid))
		return
	}
	if err := m.canPublish(id, version, name); err != nil {
		fail(w, err)
		return
	}
	tmp, size, sum, err := m.receive(w, r, filepath.Ext(name))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "the file is larger than 400 MB")
			return
		}
		fail(w, err)
		return
	}
	defer os.Remove(tmp) // gone already once renamed
	m.mu.Lock()
	defer m.mu.Unlock()
	// The list may have changed while the file arrived.
	if err := m.checkPublish(id, version, name); err != nil {
		fail(w, err)
		return
	}
	d := &m.st.Downloads[downloadIndex(m.st.Downloads, id)]
	if err := os.Rename(tmp, m.downloadPath(name)); err != nil {
		fail(w, err)
		return
	}
	next := []Release{{Version: version, File: name, Size: size, SHA256: sum, At: m.now().Unix()}}
	for _, rel := range d.Releases {
		if rel.Version != version {
			next = append(next, rel)
		} else if rel.File != name {
			_ = os.Remove(m.downloadPath(rel.File))
		}
	}
	d.Releases = next
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, *d)
}

func (m *Module) canPublish(id, version, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checkPublish(id, version, name)
}

// checkPublish says whether a file may become a version of a download. The caller holds mu.
func (m *Module) checkPublish(id, version, name string) error {
	i := downloadIndex(m.st.Downloads, id)
	if i < 0 {
		return fmt.Errorf("%w: no such download", ErrNotFound)
	}
	known := false
	for j, d := range m.st.Downloads {
		for _, rel := range d.Releases {
			if rel.File == name && (j != i || rel.Version != version) {
				return fmt.Errorf("%w: %s is already the file of %s %s; name it with its version", ErrInvalid, name, d.Name, rel.Version)
			}
			known = known || (j == i && rel.Version == version)
		}
	}
	if !known && len(m.st.Downloads[i].Releases) >= maxReleases {
		return fmt.Errorf("%w: at most %d versions; delete an old one first", ErrInvalid, maxReleases)
	}
	return nil
}

// receive writes the body to a temporary file next to the others, checking that it is what its extension says.
func (m *Module) receive(w http.ResponseWriter, r *http.Request, ext string) (tmp string, size int64, sum string, err error) {
	f, err := os.CreateTemp(filepath.Join(m.dir, downloadDir), ".upload-*")
	if err != nil {
		return "", 0, "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	body := http.MaxBytesReader(w, r.Body, downloadMax)
	head := make([]byte, 8)
	n, _ := io.ReadFull(body, head)
	head = head[:n]
	if magic := installerMagic[ext]; n == 0 || !bytes.HasPrefix(head, magic) {
		return "", 0, "", fmt.Errorf("%w: the file is not a valid %s", ErrInvalid, strings.ToUpper(strings.TrimPrefix(ext, ".")))
	}
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(f, h), io.MultiReader(bytes.NewReader(head), body))
	if err != nil {
		return "", 0, "", err
	}
	return f.Name(), size, hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Module) deleteRelease(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := downloadIndex(m.st.Downloads, r.PathValue("id"))
	if i < 0 {
		fail(w, fmt.Errorf("%w: no such download", ErrNotFound))
		return
	}
	d := &m.st.Downloads[i]
	j := slices.IndexFunc(d.Releases, func(rel Release) bool { return rel.Version == r.PathValue("version") })
	if j < 0 {
		fail(w, fmt.Errorf("%w: no such version", ErrNotFound))
		return
	}
	file := d.Releases[j].File
	d.Releases = append(append([]Release{}, d.Releases[:j]...), d.Releases[j+1:]...)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	_ = os.Remove(m.downloadPath(file))
	httpx.WriteJSON(w, http.StatusOK, *d)
}
