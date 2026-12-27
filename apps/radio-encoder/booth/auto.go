package booth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/keep"
	"nodo/radioenc/playout"
)

// AutoInput is the input id of the booth's automation.
const AutoInput = "auto"

// startAuto opens the library and the player, kept next to the settings. b.mu is held.
func (b *Booth) startAuto() {
	dir := filepath.Dir(b.path)
	path := filepath.Join(dir, "library.json")
	lib, err := playout.OpenLibrary(path, b.ffmpeg)
	if errors.Is(err, keep.ErrDamaged) { // it stays in library.json.bad
		log.Printf("library: %v (starting empty)", err)
		_ = keep.Remove(path)
		lib, err = playout.OpenLibrary(path, b.ffmpeg)
	}
	if err != nil {
		log.Printf("library: %v (starting empty)", err)
		lib, _ = playout.OpenLibrary(filepath.Join(dir, "library-new.json"), b.ffmpeg)
	}
	b.lib = lib
	b.auto = playout.NewPlayer(b.ctx, lib, b.ffmpeg, filepath.Join(dir, "auto.json"), b.autoTitle)
	b.auto.SetLive(b.live)
	b.auto.OnMicSound(b.listenMic(b.auto))
	b.player.Store(b.auto)
	ctx, cancel := context.WithCancel(b.ctx)
	b.autoStop = cancel
	go keepScanned(ctx, lib)
}

// scanEvery is how often the library looks for new, changed and deleted files by itself.
const scanEvery = 10 * time.Minute

// keepScanned reads the folders now (files changed while the booth was closed) and then every scanEvery.
func keepScanned(ctx context.Context, lib *playout.Library) {
	t := time.NewTicker(scanEvery)
	defer t.Stop()
	for {
		lib.Scan(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// openInput opens the engine's input: the automation, or a capture device.
func (b *Booth) openInput(id string) (capture.Source, error) {
	b.hearsAuto.Store(id == AutoInput)
	if id == AutoInput {
		p := b.player.Load()
		if p == nil {
			return nil, errors.New("the automation is not running")
		}
		return &voiceOver{Source: p.Source(), v: b.voice}, nil
	}
	src, err := capture.Open(id)
	if err != nil {
		return nil, err
	}
	return &voiceOver{Source: src, v: b.voice}, nil
}

// live says whether the automation is what some output has on the air.
func (b *Booth) live() bool {
	b.mu.Lock()
	e, on := b.eng, b.set.Input == AutoInput
	b.mu.Unlock()
	return e != nil && on && e.Live()
}

// autoTitle sends the song the automation starts as «now playing», while the automation is the input; with "" (a
// spot, a jingle) the title written by hand goes back. A fixed title stays.
func (b *Booth) autoTitle(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.song = name
	if b.eng != nil && b.set.Input == AutoInput && !b.set.TitleFixed {
		b.eng.SetTitle(b.ctx, b.titleNow())
	}
}

// Auto is the automation's player and library (nil before Start).
func (b *Booth) Auto() (*playout.Player, *playout.Library) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.auto, b.lib
}

// autoAPI answers the automation's and the library's routes; false for any other path.
func (s *Server) autoAPI(w http.ResponseWriter, r *http.Request) bool {
	known := false
	for _, prefix := range []string{"/api/auto", "/api/library", "/api/carts", "/api/mic", "/api/events", "/api/clocks", "/api/lists", "/api/ads", "/api/ident", "/api/time", "/api/relays"} {
		known = known || strings.HasPrefix(r.URL.Path, prefix)
	}
	if !known {
		return false
	}
	p, lib := s.b.Auto()
	if p == nil {
		http.Error(w, "the automation is not running", http.StatusServiceUnavailable)
		return true
	}
	fail := func(err error) {
		code := http.StatusBadRequest
		if errors.Is(err, playout.ErrNoItem) || errors.Is(err, playout.ErrNoTrack) || errors.Is(err, playout.ErrNoList) || errors.Is(err, playout.ErrNoStation) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
	}
	if s.b.extraAPI(w, r, p, fail) || listsAPI(w, r, p, fail) {
		return true
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/auto":
		writeJSON(w, p.Status())
	case "POST /api/auto":
		var v struct{ Action, Mode string }
		if !readJSON(w, r, &v) {
			return true
		}
		switch v.Action {
		case "play":
			p.Play()
		case "stop":
			p.Stop()
		case "next":
			p.Next()
		case "after": // at the end of the song on the air; again takes it back
			p.StopAfter(!p.Status().StopAfter)
		case "time":
			p.SayTime()
		case "mode":
			if err := p.SetMode(v.Mode); err != nil {
				fail(err)
				return true
			}
		default:
			http.Error(w, "the action is play, stop, after, next, time or mode", http.StatusBadRequest)
			return true
		}
		writeJSON(w, p.Status())
	case "POST /api/auto/queue":
		var v struct {
			Path string `json:"path"`
			At   *int   `json:"at"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		at := -1
		if v.At != nil {
			at = *v.At
		}
		if _, err := p.Add(v.Path, at); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Status())
	case "PUT /api/auto/queue":
		var v struct {
			ID string `json:"id"`
			To int    `json:"to"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.Move(v.ID, v.To); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Status())
	case "DELETE /api/auto/queue":
		var v struct {
			ID string `json:"id"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := p.Remove(v.ID); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, p.Status())
	case "GET /api/library":
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit <= 0 || limit > 500 {
			limit = 100
		}
		writeJSON(w, lib.Status(q.Get("q"), q.Get("cat"), max(offset, 0), limit))
	case "PUT /api/library":
		var v struct {
			Folders []string `json:"folders"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := lib.SetFolders(v.Folders); err != nil {
			fail(err)
			return true
		}
		go lib.Scan(s.b.ctx, true)
		writeJSON(w, lib.Status("", "", 0, 0))
	case "POST /api/library/categories", "DELETE /api/library/categories":
		var v struct {
			Name string `json:"name"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		change := lib.AddCategory
		if r.Method == http.MethodDelete {
			change = lib.RemoveCategory
		}
		if err := change(v.Name); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, lib.Status("", "", 0, 1))
	case "PUT /api/library/category":
		var v struct {
			Name   string   `json:"name"`
			Add    []string `json:"add"`
			Remove []string `json:"remove"`
		}
		if !readJSON(w, r, &v) {
			return true
		}
		if err := lib.PutInCategory(v.Name, v.Add, v.Remove); err != nil {
			fail(err)
			return true
		}
		writeJSON(w, lib.Status("", "", 0, 1))
	case "POST /api/library/scan":
		go lib.Scan(s.b.ctx, true)
		writeJSON(w, map[string]bool{"ok": true})
	default:
		http.NotFound(w, r)
	}
	return true
}
