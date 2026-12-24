package radio

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The waiting audio: a list of files that plays while no booth is on the air, so the station never goes quiet.

const (
	// holdChunk is the play time of the waiting audio written at once.
	holdChunk = 100 * time.Millisecond
	holdFiles = 50        // files in a station's list
	holdTotal = 200 << 20 // and their size together
	// holdFirst is the file at radio-hold/<station>, where agents with a single waiting audio keep it: they still find
	// it if this one is rolled back. The rest are at radio-holds/<station>/<id>.
	holdFirst = "first"
	holdsDir  = "radio-holds"
)

// HoldFile is a file of the waiting audio.
type HoldFile struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
	Bytes   int     `json:"bytes"`
	Format  Format  `json:"format"`
}

// title is the file's name as listeners read it: without folder, extension or underscores.
func (f HoldFile) title() string {
	name := f.Name[strings.LastIndexAny(f.Name, `/\`)+1:]
	return strings.TrimSpace(strings.ReplaceAll(strings.TrimSuffix(name, filepath.Ext(name)), "_", " "))
}

func (m *Module) holdPath(station, file string) string {
	if file == holdFirst {
		return filepath.Join(m.dir, holdDir, station)
	}
	return filepath.Join(m.dir, holdsDir, station, file)
}

// adoptHoldsLocked lists the single waiting audio of the agents before the lists.
func (m *Module) adoptHoldsLocked() {
	for i := range m.st.Stations {
		s := &m.st.Stations[i]
		if s.Hold == "" || len(s.Holds) > 0 {
			continue
		}
		f := HoldFile{ID: holdFirst, Name: s.Hold}
		if data, err := os.ReadFile(m.holdPath(s.ID, holdFirst)); err == nil {
			if tr, err := parseTrack(data); err == nil {
				f.Seconds, f.Bytes, f.Format = tr.total.Seconds(), len(data), tr.b.format
			}
		}
		s.Holds = []HoldFile{f}
	}
}

// track is a waiting audio file cut into frames.
type track struct {
	b     batch
	total time.Duration
}

// parseTrack cuts an uploaded file into frames; it must be MP3, AAC (ADTS) or Ogg with at least a second of audio.
func parseTrack(data []byte) (*track, error) {
	fr := newFramer("")
	t := &track{}
	fr.push(data, t.b.add)
	t.b.format = fr.format
	switch fr.format {
	case FormatMP3, FormatAAC, FormatOgg:
	default:
		return nil, fmt.Errorf("%w: the waiting audio must be MP3, AAC (ADTS) or Ogg (Opus, Vorbis)", ErrInvalid)
	}
	for _, f := range t.b.frames {
		t.total += f.dur
	}
	if t.total < time.Second {
		return nil, fmt.Errorf("%w: the waiting audio is shorter than a second", ErrInvalid)
	}
	return t, nil
}

// holdRun plays a station's list. The list changes under it without a cut in the air.
type holdRun struct {
	cancel context.CancelFunc
	log    *slog.Logger
	path   func(file string) string

	mu      sync.Mutex
	files   []HoldFile
	shuffle bool
	titles  bool // each file is announced by its name
	at      int  // the file that plays; -1 before the first one
	gone    bool // it left the list
	bag     []string
	ended   bool // no file of the list could be read
}

// set changes the list; false when nothing plays it any more.
func (h *holdRun) set(s Station) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return false
	}
	cur := ""
	if h.at >= 0 && h.at < len(h.files) {
		cur = h.files[h.at].ID
	}
	h.files, h.titles = s.Holds, s.HoldTitle == "" && len(s.Holds) > 1
	if h.shuffle != s.HoldShuffle {
		h.shuffle, h.bag = s.HoldShuffle, nil
	}
	if cur == "" {
		return true
	}
	if i := h.index(cur); i >= 0 {
		h.at = i
	} else {
		h.at, h.gone = min(h.at, len(h.files))-1, true // the one that took its place is next
	}
	return true
}

func (h *holdRun) index(id string) int {
	return slices.IndexFunc(h.files, func(f HoldFile) bool { return f.ID == id })
}

// next moves on to the file that follows and says its name in the list.
func (h *holdRun) next() (HoldFile, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gone = false
	if len(h.files) == 0 {
		return HoldFile{}, false
	}
	if !h.shuffle {
		h.at = (h.at + 1) % len(h.files)
		return h.files[h.at], true
	}
	for {
		for len(h.bag) > 0 {
			i := h.index(h.bag[0])
			h.bag = h.bag[1:]
			if i >= 0 {
				h.at = i
				return h.files[i], true
			}
		}
		for _, i := range rand.Perm(len(h.files)) {
			h.bag = append(h.bag, h.files[i].ID)
		}
		if n := len(h.bag); n > 1 && h.at >= 0 && h.at < n && h.bag[0] == h.files[h.at].ID {
			h.bag[0], h.bag[n-1] = h.bag[n-1], h.bag[0] // never the same one twice in a row
		}
	}
}

// load is the next file that can be played, with its title; nil when none can.
func (h *holdRun) load(cur *track, curID string) (*track, string, string) {
	for range holdFiles {
		f, ok := h.next()
		if !ok {
			break
		}
		h.mu.Lock()
		title := ""
		if h.titles {
			title = f.title()
		}
		h.mu.Unlock()
		if cur != nil && f.ID == curID {
			return cur, curID, title
		}
		data, err := os.ReadFile(h.path(f.ID))
		if err == nil {
			var tr *track
			if tr, err = parseTrack(data); err == nil {
				return tr, f.ID, title
			}
		}
		h.log.Warn("waiting audio", "file", f.Name, "err", err)
	}
	return nil, "", ""
}

func (h *holdRun) skip() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gone
}

// run plays the list in a loop, at its own pace, whenever no input is on the air. It resumes where it stopped, like a
// radio that kept playing.
func (h *holdRun) run(ctx context.Context, mt *mount) {
	defer func() {
		h.mu.Lock()
		h.ended = true
		h.mu.Unlock()
	}()
	tr, id, title := h.load(nil, "")
	if tr == nil {
		return
	}
	f := &feeder{name: "hold", hold: true, priority: holdPriority, since: time.Now(), title: title}
	if !mt.addFeeder(f) {
		return
	}
	defer mt.removeFeeder(f)
	var (
		sub  batch
		next time.Time
		i    int
	)
	for {
		mt.mu.RLock()
		onAir, changed, closed := mt.active == f, mt.changed, mt.closed
		mt.mu.RUnlock()
		if closed || ctx.Err() != nil {
			return
		}
		if !onAir {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
			next = time.Time{}
			continue
		}
		if i >= len(tr.b.frames) || h.skip() {
			if tr, id, title = h.load(tr, id); tr == nil {
				return
			}
			i = 0
			mt.setTitle(f, title)
		}
		if next.IsZero() {
			next = time.Now()
		}
		sub.reset()
		sub.format = tr.b.format
		var d time.Duration
		for ; d < holdChunk && i < len(tr.b.frames); i++ {
			fr := tr.b.frames[i]
			sub.frames = append(sub.frames, frameRec{off: len(sub.buf), n: fr.n, dur: fr.dur, sync: fr.sync,
				header: fr.header, bos: fr.bos, rate: fr.rate, kbps: fr.kbps})
			sub.buf = append(sub.buf, tr.b.buf[fr.off:fr.off+fr.n]...)
			d += fr.dur
		}
		mt.writeBatch(f, &sub)
		next = next.Add(d)
		wait := time.Until(next)
		if wait < -time.Second {
			next = time.Now() // the host was asleep or overloaded: do not rush to catch up
			continue
		}
		if wait <= 0 {
			continue
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// syncHoldLocked makes what plays match the station's list; fresh starts it over.
func (m *Module) syncHoldLocked(s Station, mt *mount, fresh bool) {
	h := m.holds[s.ID]
	if h != nil && !fresh && len(s.Holds) > 0 && h.set(s) {
		return
	}
	m.stopHoldLocked(s.ID)
	if len(s.Holds) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	h = &holdRun{cancel: cancel, log: m.log.With("station", s.ID), at: -1, path: func(file string) string { return m.holdPath(s.ID, file) }}
	h.set(s)
	m.holds[s.ID] = h
	go h.run(ctx, mt)
}

func (m *Module) stopHoldLocked(id string) {
	if h := m.holds[id]; h != nil {
		h.cancel()
		delete(m.holds, id)
	}
}

// removeHolds deletes a station's waiting audio files.
func (m *Module) removeHolds(station string) {
	_ = os.Remove(m.holdPath(station, holdFirst))
	if err := os.RemoveAll(filepath.Join(m.dir, holdsDir, station)); err != nil {
		m.log.Warn("cannot delete the waiting audio", "station", station, "err", err)
	}
}

// ---- API ----

func (m *Module) holdRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("PUT "+base+"/stations/{id}/hold", r.Operator(m.putHold))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/hold", r.Operator(m.deleteHold))
	r.Mux.HandleFunc("POST "+base+"/stations/{id}/holds", r.Operator(m.addHold))
	r.Mux.HandleFunc("PUT "+base+"/stations/{id}/holds", r.Operator(m.orderHolds))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/holds/{file}", r.Operator(m.deleteHoldFile))
}

// readHold takes an audio as {"name": "espera.mp3", "data": "<base64>"}, like the panel's other uploads.
func readHold(w http.ResponseWriter, r *http.Request) (f HoldFile, data []byte, ok bool) {
	var body struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, holdMax/3*4+4096) {
		return f, nil, false
	}
	data, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil {
		fail(w, fmt.Errorf("%w: the file is not base64", ErrInvalid))
		return f, nil, false
	}
	if len(data) > holdMax {
		fail(w, fmt.Errorf("%w: a waiting audio is up to %d MiB", ErrInvalid, holdMax>>20))
		return f, nil, false
	}
	tr, err := parseTrack(data)
	if err != nil {
		fail(w, err)
		return f, nil, false
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > 200 {
		name = "audio"
	}
	return HoldFile{Name: name, Seconds: tr.total.Seconds(), Bytes: len(data), Format: tr.b.format}, data, true
}

func writeHold(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// putHold replaces the whole list with one audio.
func (m *Module) putHold(w http.ResponseWriter, r *http.Request) {
	f, data, ok := readHold(w, r)
	if !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	f.ID = holdFirst
	if err := writeHold(m.holdPath(s.ID, holdFirst), data); err != nil {
		fail(w, err)
		return
	}
	if err := m.saveHoldsLocked(s, []HoldFile{f}, true); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"hold": f.Name, "seconds": f.Seconds, "format": f.Format})
}

func (m *Module) deleteHold(w http.ResponseWriter, r *http.Request) {
	m.changeHolds(w, r, func(*Station) ([]HoldFile, error) { return nil, nil })
}

// addHold puts an audio at the end of the list.
func (m *Module) addHold(w http.ResponseWriter, r *http.Request) {
	f, data, ok := readHold(w, r)
	if !ok {
		return
	}
	m.changeHolds(w, r, func(s *Station) ([]HoldFile, error) {
		total := f.Bytes
		for _, x := range s.Holds {
			total += x.Bytes
		}
		switch {
		case len(s.Holds) >= holdFiles || total > holdTotal:
			return nil, fmt.Errorf("%w: the waiting audio is up to %d files and %d MiB", ErrInvalid, holdFiles, holdTotal>>20)
		case len(s.Holds) > 0 && s.Holds[0].Format != f.Format:
			// Most players stop when the format changes.
			return nil, fmt.Errorf("%w: the waiting audio is all in one format, and this list is %s", ErrInvalid, strings.ToUpper(string(s.Holds[0].Format)))
		}
		if f.ID = newKey(); len(s.Holds) == 0 {
			f.ID = holdFirst
		}
		return append(slices.Clone(s.Holds), f), writeHold(m.holdPath(s.ID, f.ID), data)
	})
}

// orderHolds puts the list in the order of {"order": [ids]}.
func (m *Module) orderHolds(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if !httpx.DecodeBody(w, r, &body) {
		return
	}
	m.changeHolds(w, r, func(s *Station) ([]HoldFile, error) {
		var out []HoldFile
		for _, id := range body.Order {
			i := slices.IndexFunc(s.Holds, func(f HoldFile) bool { return f.ID == id })
			if i < 0 || slices.Contains(out, s.Holds[i]) {
				break
			}
			out = append(out, s.Holds[i])
		}
		if len(out) != len(s.Holds) || len(out) != len(body.Order) {
			return nil, fmt.Errorf("%w: the list changed meanwhile: load it again", ErrInvalid)
		}
		return out, nil
	})
}

func (m *Module) deleteHoldFile(w http.ResponseWriter, r *http.Request) {
	m.changeHolds(w, r, func(s *Station) ([]HoldFile, error) {
		out := slices.DeleteFunc(slices.Clone(s.Holds), func(f HoldFile) bool { return f.ID == r.PathValue("file") })
		if len(out) == len(s.Holds) {
			return nil, ErrNotFound
		}
		return out, nil
	})
}

// changeHolds saves the list that change makes of a station's, and answers with it.
func (m *Module) changeHolds(w http.ResponseWriter, r *http.Request, change func(*Station) ([]HoldFile, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	list, err := change(s)
	if err == nil {
		err = m.saveHoldsLocked(s, list, false)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

// saveHoldsLocked keeps a new list, deletes the files that left it and plays it.
func (m *Module) saveHoldsLocked(s *Station, list []HoldFile, fresh bool) error {
	prev, prevHold := s.Holds, s.Hold
	s.Holds, s.Hold = list, ""
	keep := map[string]bool{}
	for _, f := range list {
		keep[f.ID] = true
		if f.ID == holdFirst {
			s.Hold = f.Name
		}
	}
	if err := m.save(); err != nil {
		s.Holds, s.Hold = prev, prevHold
		return err
	}
	if mt := m.mounts[s.ID]; mt != nil {
		m.syncHoldLocked(*s, mt, fresh)
	}
	for _, f := range prev {
		if !keep[f.ID] {
			_ = os.Remove(m.holdPath(s.ID, f.ID))
		}
	}
	return nil
}
