package booth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/radioenc/engine"
)

const (
	updateFirst = time.Minute // after the start, so the booth's own connections come first
	updateEvery = 6 * time.Hour
)

// UpdateView is what the page shows of the program's versions.
type UpdateView struct {
	Version string `json:"version"`          // this one
	Latest  string `json:"latest,omitempty"` // the newest a server offers, if it is newer
	Size    int64  `json:"size,omitempty"`
	Checked string `json:"checked,omitempty"` // when it last asked (RFC 3339)
	Error   string `json:"error,omitempty"`
	// CanDownload: this is the window, on the computer the installer is for.
	CanDownload bool   `json:"canDownload"`
	Downloading bool   `json:"downloading,omitempty"`
	Got         int64  `json:"got,omitempty"`
	File        string `json:"file,omitempty"` // the installer, once downloaded and checked
}

// updater asks the booth's servers for a newer program and brings its installer. It never runs it.
type updater struct {
	mu      sync.Mutex
	view    UpdateView
	release engine.Release
	from    engine.Output
	asking  sync.Mutex
}

var versionRe = regexp.MustCompile(`^(\d{1,5})\.(\d{1,5})\.(\d{1,5})$`)

// newer says whether version a comes after b. What is not a version (a build under development) is never older.
func newer(a, b string) bool {
	x, y := versionRe.FindStringSubmatch(a), versionRe.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

func (b *Booth) watchUpdates(ctx context.Context) {
	t := time.NewTimer(updateFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			b.CheckUpdate(ctx)
			t.Reset(updateEvery)
		}
	}
}

// Update says what is known of the program's versions.
func (b *Booth) Update() UpdateView {
	b.mu.Lock()
	h := b.host
	b.mu.Unlock()
	b.upd.mu.Lock()
	defer b.upd.mu.Unlock()
	v := b.upd.view
	v.Version, v.CanDownload = b.version, h != nil
	return v
}

// CheckUpdate asks every server the booth sends to, and keeps the newest version among them.
func (b *Booth) CheckUpdate(ctx context.Context) {
	b.upd.asking.Lock()
	defer b.upd.asking.Unlock()
	var best engine.Release
	var from engine.Output
	var failed error
	answered := false
	for _, o := range b.Settings().Outputs {
		if o.Disabled {
			continue
		}
		r, err := engine.LatestRelease(ctx, o)
		if err != nil {
			failed = err
			continue
		}
		answered = true
		if newer(r.Version, b.version) && (best.Version == "" || newer(r.Version, best.Version)) {
			best, from = r, o
		}
	}
	u := &b.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if failed != nil && !answered {
		u.view.Error = failed.Error() // what was known stays
		return
	}
	u.view.Error, u.view.Checked = "", time.Now().Format(time.RFC3339)
	if best.SHA256 != u.release.SHA256 {
		u.view.File = ""
	}
	u.release, u.from = best, from
	u.view.Latest, u.view.Size = best.Version, best.Size
}

// DownloadUpdate brings the installer to the computer's downloads folder, in the background.
func (b *Booth) DownloadUpdate() error {
	b.mu.Lock()
	h, ctx := b.host, b.ctx
	b.mu.Unlock()
	if h == nil {
		return errors.New("this booth has no window")
	}
	u := &b.upd
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.release.Version == "" {
		return errors.New("there is no newer version")
	}
	if u.view.Downloading {
		return nil
	}
	u.view.Downloading, u.view.Got, u.view.Error, u.view.File = true, 0, "", ""
	go func(r engine.Release, from engine.Output) {
		file, err := b.fetch(ctx, r, from, h)
		u.mu.Lock()
		defer u.mu.Unlock()
		u.view.Downloading = false
		if err != nil {
			u.view.Error = err.Error()
			return
		}
		u.view.File = file
	}(u.release, u.from)
	return nil
}

func (b *Booth) fetch(ctx context.Context, r engine.Release, from engine.Output, h Host) (string, error) {
	dir := h.Downloads()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "nodo-radio-cabina-"+r.Version+"-setup.exe") // Version has only digits and dots
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	defer os.Remove(part) // gone once renamed
	sum := sha256.New()
	err = engine.DownloadRelease(ctx, from, io.MultiWriter(f, sum, progress{&b.upd, r.Size}))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), r.SHA256) {
		return "", errors.New("the installer came damaged, try again")
	}
	h.MarkDownloaded(part)
	return path, os.Rename(part, path)
}

// progress counts the bytes that came, and stops a file longer than it said.
type progress struct {
	u    *updater
	size int64
}

func (p progress) Write(b []byte) (int, error) {
	p.u.mu.Lock()
	defer p.u.mu.Unlock()
	if p.u.view.Got += int64(len(b)); p.u.view.Got > p.size {
		return 0, errors.New("the installer came damaged, try again")
	}
	return len(b), nil
}

// updateAPI answers the program's versions; false for any other path.
func (s *Server) updateAPI(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/update":
	case "POST /api/update":
		var v struct{ Action string }
		if !readJSON(w, r, &v) {
			return true
		}
		var err error
		switch v.Action {
		case "check":
			s.b.CheckUpdate(r.Context())
		case "download":
			err = s.b.DownloadUpdate()
		case "show":
			err = s.b.showUpdate()
		default:
			err = errors.New("the action is check, download or show")
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
	default:
		return false
	}
	writeJSON(w, s.b.Update())
	return true
}

// showUpdate opens the folder with the installer chosen: running it is up to the person.
func (b *Booth) showUpdate() error {
	b.mu.Lock()
	h := b.host
	b.mu.Unlock()
	file := b.Update().File
	if h == nil || file == "" {
		return errors.New("there is no installer yet")
	}
	return h.ShowFile(file)
}
