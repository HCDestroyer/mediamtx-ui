package radio

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The recordings kept on the disk (record.go writes them): what there is, listening and downloading, deleting, and
// the cleanup of the old ones.

var (
	dayRe  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	fileRe = regexp.MustCompile(`^(\d{2}-\d{2}-\d{2})(_\d{1,3})?\.(mp3|aac|ogg|bin)$`)
)

// recordTokenTTL is how long the address of a recording works after its list was read: long enough to hear an hour
// and move around in it.
const recordTokenTTL = 12 * time.Hour

func (m *Module) setupRecordings() {
	m.recs = map[string]*recorder{}
	if m.recBlock == 0 {
		m.recBlock = time.Hour
	}
	if m.recRetry == 0 {
		m.recRetry = recordRetry
	}
	if m.recFree == nil {
		m.recFree = diskFree
	}
	m.recKey = make([]byte, 32)
	_, _ = rand.Read(m.recKey)
}

func (m *Module) recordRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("GET "+base+"/stations/{id}/recordings", r.Operator(m.listRecordings))
	r.Mux.HandleFunc("GET "+base+"/stations/{id}/recordings/{day}", r.Operator(m.listRecordingDay))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/recordings/{day}", r.Operator(m.deleteRecordings))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/recordings/{day}/{file}", r.Operator(m.deleteRecordings))
	// The panel's player and the browser's downloads cannot send the session: the address carries a signature.
	r.Mux.HandleFunc("GET "+base+"/recordings/{id}/{day}/{file}", m.serveRecording)
}

// recordState is how a station's recording is doing, nil when it does not record.
func (m *Module) recordState(id string) *recordState {
	m.mu.Lock()
	r := m.recs[id]
	m.mu.Unlock()
	if r == nil {
		return nil
	}
	st := r.state()
	return &st
}

// liveRecording is the file being written, "day/name", or "".
func (m *Module) liveRecording(id string) string {
	if st := m.recordState(id); st != nil {
		return st.File
	}
	return ""
}

// recordedFile is a file of a station's recordings.
type recordedFile struct {
	Name string `json:"name"`
	// Start is the server's time of day it begins at, "15:04:05".
	Start   string  `json:"start"`
	Seconds float64 `json:"seconds"`
	Bytes   int64   `json:"bytes"`
	// Live: it is being written now.
	Live bool `json:"live,omitempty"`

	end time.Time
}

type recordedDay struct {
	Day     string  `json:"day"`
	Files   int     `json:"files"`
	Seconds float64 `json:"seconds"`
	Bytes   int64   `json:"bytes"`
}

// recordingDays are the days with recordings of a station, newest first.
func recordingDays(dir string) []string {
	entries, _ := os.ReadDir(dir) // none yet: no days
	var out []string
	for i := len(entries) - 1; i >= 0; i-- {
		if e := entries[i]; e.IsDir() && dayRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// recordingFiles are the files of a day, oldest first; live is the one being written.
func recordingFiles(dir, day, live string) []recordedFile {
	entries, _ := os.ReadDir(filepath.Join(dir, day))
	out := []recordedFile{}
	for _, e := range entries {
		g := fileRe.FindStringSubmatch(e.Name())
		if g == nil {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		start, err := time.ParseInLocation(dayLayout+" "+timeLayout, day+" "+g[1], time.Local)
		if err != nil {
			continue
		}
		f := recordedFile{Name: e.Name(), Start: start.Format(time.TimeOnly), Bytes: info.Size(), end: info.ModTime(),
			Live: day+"/"+e.Name() == live}
		f.Seconds = max(0, f.end.Sub(start).Seconds())
		out = append(out, f)
	}
	return out
}

type recordingsView struct {
	Days  []recordedDay `json:"days"`
	Bytes int64         `json:"bytes"`
	// Free is the free space of the disk; absent when it is unknown. Reserve is what recording leaves alone.
	Free    *uint64 `json:"free,omitempty"`
	Reserve uint64  `json:"reserve"`
	// Token goes in the address of a recording (?t=) and works until Until.
	Token string    `json:"token"`
	Until time.Time `json:"until"`
}

func (m *Module) hasStation(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, s := m.stationLocked(id)
	return s != nil
}

func (m *Module) listRecordings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !m.hasStation(id) {
		fail(w, ErrNotFound)
		return
	}
	dir := m.recordPath(id)
	v := recordingsView{Days: []recordedDay{}, Reserve: recordMinFree, Until: time.Now().Add(recordTokenTTL)}
	for _, day := range recordingDays(dir) {
		d := recordedDay{Day: day}
		for _, f := range recordingFiles(dir, day, "") {
			d.Files++
			d.Seconds += f.Seconds
			d.Bytes += f.Bytes
		}
		if d.Files > 0 {
			v.Days = append(v.Days, d)
			v.Bytes += d.Bytes
		}
	}
	if free, ok := m.recFree(dir); ok {
		v.Free = &free
	}
	v.Token = m.recordToken(id, v.Until)
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (m *Module) listRecordingDay(w http.ResponseWriter, r *http.Request) {
	id, day := r.PathValue("id"), r.PathValue("day")
	if !m.hasStation(id) || !dayRe.MatchString(day) {
		fail(w, ErrNotFound)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, recordingFiles(m.recordPath(id), day, m.liveRecording(id)))
}

// deleteRecordings deletes one file, or a whole day but for the file being written.
func (m *Module) deleteRecordings(w http.ResponseWriter, r *http.Request) {
	id, day, name := r.PathValue("id"), r.PathValue("day"), r.PathValue("file")
	if !m.hasStation(id) || !dayRe.MatchString(day) || (name != "" && !fileRe.MatchString(name)) {
		fail(w, ErrNotFound)
		return
	}
	dir := m.recordPath(id)
	found, deleted := 0, 0
	for _, f := range recordingFiles(dir, day, m.liveRecording(id)) {
		if name != "" && f.Name != name {
			continue
		}
		found++
		if f.Live {
			if name != "" {
				fail(w, fmt.Errorf("%w: that recording is still being written", ErrInvalid))
				return
			}
			continue
		}
		if err := os.Remove(filepath.Join(dir, day, f.Name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(w, err)
			return
		}
		deleted++
	}
	if found == 0 {
		fail(w, ErrNotFound)
		return
	}
	dropEmptyDay(dir, day)
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"deleted": deleted})
}

// dropEmptyDay removes a day's folder when nothing is left in it. Today's stays: the recorder may be about to use it.
func dropEmptyDay(dir, day string) {
	if day != time.Now().Format(dayLayout) {
		_ = os.Remove(filepath.Join(dir, day)) // fails when it is not empty
	}
}

// ---- listening and downloading ----

func (m *Module) recordMAC(id, until string) string {
	h := hmac.New(sha256.New, m.recKey)
	h.Write([]byte("recordings\n" + id + "\n" + until))
	return hex.EncodeToString(h.Sum(nil))
}

// recordToken lets whoever has it read the recordings of a station until a time.
func (m *Module) recordToken(id string, until time.Time) string {
	u := strconv.FormatInt(until.Unix(), 10)
	return u + "." + m.recordMAC(id, u)
}

func (m *Module) recordTokenOK(id, token string) bool {
	until, mac, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(m.recordMAC(id, until))) {
		return false
	}
	u, err := strconv.ParseInt(until, 10, 64)
	return err == nil && time.Now().Unix() < u
}

// serveRecording plays a recording, by parts when the player asks, or downloads it (?dl=1).
func (m *Module) serveRecording(w http.ResponseWriter, r *http.Request) {
	id, day, name := r.PathValue("id"), r.PathValue("day"), r.PathValue("file")
	if !m.recordTokenOK(id, r.URL.Query().Get("t")) {
		httpx.WriteError(w, http.StatusForbidden, "the address of the recording expired: open the list again")
		return
	}
	if !m.hasStation(id) || !dayRe.MatchString(day) || !fileRe.MatchString(name) {
		fail(w, ErrNotFound)
		return
	}
	f, err := os.Open(filepath.Join(m.recordPath(id), day, name))
	if err != nil {
		fail(w, ErrNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	ctype := Format(strings.TrimPrefix(filepath.Ext(name), ".")).ContentType("")
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if r.URL.Query().Get("dl") != "" {
		h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s_%s"`, id, day, name))
	}
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// ---- cleanup ----

func (m *Module) runJanitor(ctx context.Context) {
	t := time.NewTicker(janitorEvery)
	defer t.Stop()
	for {
		m.cleanRecordings(time.Now())
		m.cleanStats(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// cleanRecordings deletes what is older than each station keeps, and the oldest over its limit in GB. A station that
// stopped recording still loses its old files.
func (m *Module) cleanRecordings(now time.Time) {
	for _, s := range m.stationsSorted() {
		n, bytes := expireRecordings(m.recordPath(s.ID), m.liveRecording(s.ID), now.AddDate(0, 0, -s.Record.days()),
			int64(s.Record.MaxGB)<<30)
		if n > 0 {
			m.log.Info("old recordings deleted", "station", s.ID, "files", n, "bytes", bytes)
		}
	}
}

// expireRecordings deletes the files that ended before oldest and, with a limit, the oldest ones over it. The file
// being written stays.
func expireRecordings(dir, live string, oldest time.Time, limit int64) (files int, bytes int64) {
	type entry struct {
		day string
		recordedFile
	}
	var all []entry
	var total int64
	days := recordingDays(dir)
	sort.Strings(days)
	for _, day := range days {
		for _, f := range recordingFiles(dir, day, live) {
			all = append(all, entry{day, f})
			total += f.Bytes
		}
	}
	for _, f := range all {
		if f.Live || (!f.end.Before(oldest) && (limit <= 0 || total <= limit)) {
			continue
		}
		if os.Remove(filepath.Join(dir, f.day, f.Name)) == nil {
			files++
			bytes += f.Bytes
			total -= f.Bytes
		}
	}
	for _, day := range days {
		dropEmptyDay(dir, day)
	}
	return files, bytes
}
