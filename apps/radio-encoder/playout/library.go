// Package playout is the booth's own broadcast automation: a library of the station's audio files, each one
// measured once (loudness, where the sound starts and ends, where the next song may come in), and a player of two
// decks that mixes one song into the next and gives the result to the engine as one more input ("auto"). The
// files are decoded by the booth's FFmpeg (LGPL, a separate program), so any format it reads plays.
package playout

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Track is an audio file of the library, with what was measured in it.
type Track struct {
	Path     string  `json:"path"`
	Title    string  `json:"title,omitempty"`
	Artist   string  `json:"artist,omitempty"`
	Album    string  `json:"album,omitempty"`
	Duration float64 `json:"duration"` // seconds
	Size     int64   `json:"size"`
	Mod      int64   `json:"mod"` // modification time, Unix seconds: a changed file is read again
	// Category is the first folder under the library's folder it is in (Rock in Música/Rock/…), or that folder's
	// own name for a file right in it. Given when the track is listed, not kept.
	Category string `json:"category,omitempty"`
	// Marks are the cue points set by hand, which win over the measured ones.
	Marks *Marks `json:"marks,omitempty"`
	Analysis
}

// Analysis is what the player needs to mix a track well; zero until it is measured.
type Analysis struct {
	Analyzed bool    `json:"analyzed,omitempty"`
	LUFS     float64 `json:"lufs,omitempty"`  // integrated loudness (ITU-R BS.1770)
	Peak     float64 `json:"peak,omitempty"`  // highest sample, dBFS
	CueIn    float64 `json:"cueIn,omitempty"` // seconds of silence at the start, skipped
	CueOut   float64 `json:"cueOut,omitempty"`
	Mix      float64 `json:"mix,omitempty"`  // where the next track starts, while this one fades out
	Gain     float64 `json:"gain,omitempty"` // dB that bring it to the station's loudness
}

// Name is how people know the track: «Artist - Title», or the file's name.
func (t Track) Name() string {
	switch {
	case t.Artist != "" && t.Title != "":
		return t.Artist + " - " + t.Title
	case t.Title != "":
		return t.Title
	}
	return strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
}

// points are the track's cue points, with defaults while it is not measured.
func (t Track) points() (in, out, mix float64) {
	if m := t.Marks; m != nil && m.Out > m.In {
		return m.In, m.Out, m.Mix
	}
	if t.Analyzed && t.CueOut > t.CueIn {
		return t.CueIn, t.CueOut, t.Mix
	}
	out = t.Duration
	if out <= 0 {
		out = 1e9 // unknown: until the file ends
	}
	return 0, out, out
}

// audioExt are the files the library takes.
var audioExt = map[string]bool{".mp3": true, ".m4a": true, ".aac": true, ".mp4": true, ".flac": true, ".ogg": true,
	".oga": true, ".opus": true, ".wav": true, ".aif": true, ".aiff": true}

// Library is the station's audio: the folders it comes from and what is known of each file, kept in a file so the
// next start does not read everything again.
type Library struct {
	path, ffmpeg string

	mu       sync.Mutex
	folders  []string
	tracks   map[string]Track
	scanning bool
	scanned  int // files looked at in the running scan
	scanErr  string
	saveSoon *time.Timer
	saving   sync.Mutex // one write of the file at a time
	closed   bool       // guarded by saving: the file is no longer this library's
}

// Close leaves the file as it is: a scan or a measure still going on writes nothing more.
func (l *Library) Close() {
	l.saving.Lock()
	defer l.saving.Unlock()
	l.closed = true
}

type libraryFile struct {
	Folders []string `json:"folders"`
	Tracks  []Track  `json:"tracks"`
}

// OpenLibrary loads the library kept at path; ffmpeg reads the files.
func OpenLibrary(path, ffmpeg string) (*Library, error) {
	l := &Library{path: path, ffmpeg: ffmpeg, tracks: map[string]Track{}}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var f libraryFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		l.folders = f.Folders
		for _, t := range f.Tracks {
			l.tracks[t.Path] = t
		}
	}
	return l, nil
}

// LibraryStatus is the library as the page shows it.
type LibraryStatus struct {
	Folders  []string `json:"folders"`
	Total    int      `json:"total"`
	Analyzed int      `json:"analyzed"`
	Scanning bool     `json:"scanning"`
	Scanned  int      `json:"scanned"`
	Error    string   `json:"error,omitempty"`
	Tracks   []Track  `json:"tracks"` // the page asked for, sorted by name
	Matches  int      `json:"matches"`
	// Categories are every category with how many tracks it has, by name.
	Categories []Category `json:"categories"`
}

// Category is a category of the library and how many tracks it holds.
type Category struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// inside says whether path is dir or something under it.
func inside(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

// categoryOf is the category of the file at path among the library's folders.
func categoryOf(path string, folders []string) string {
	for _, root := range folders {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if first, _, deeper := strings.Cut(rel, string(filepath.Separator)); deeper {
			return first
		}
		return filepath.Base(root)
	}
	return ""
}

// Status lists the tracks of category cat (any with "") whose name or path holds q (all with q ""), from offset,
// at most limit.
func (l *Library) Status(q, cat string, offset, limit int) LibraryStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := LibraryStatus{Folders: append([]string{}, l.folders...), Total: len(l.tracks), Scanning: l.scanning,
		Scanned: l.scanned, Error: l.scanErr, Tracks: []Track{}, Categories: []Category{}}
	q = strings.ToLower(strings.TrimSpace(q))
	var match []Track
	count := map[string]int{}
	for _, t := range l.tracks {
		if t.Analyzed {
			st.Analyzed++
		}
		t.Category = categoryOf(t.Path, l.folders)
		count[t.Category]++
		if (cat == "" || strings.EqualFold(t.Category, cat)) &&
			(q == "" || strings.Contains(strings.ToLower(t.Name()+" "+t.Album+" "+t.Path), q)) {
			match = append(match, t)
		}
	}
	for name, n := range count {
		if name != "" {
			st.Categories = append(st.Categories, Category{Name: name, Count: n})
		}
	}
	sort.Slice(st.Categories, func(i, j int) bool {
		return strings.ToLower(st.Categories[i].Name) < strings.ToLower(st.Categories[j].Name)
	})
	sort.Slice(match, func(i, j int) bool {
		a, b := strings.ToLower(match[i].Name()), strings.ToLower(match[j].Name())
		return a < b || a == b && match[i].Path < match[j].Path
	})
	st.Matches = len(match)
	if offset < len(match) {
		st.Tracks = match[offset:min(len(match), offset+max(limit, 1))]
	}
	return st
}

// Track is one track by its path.
func (l *Library) Track(path string) (Track, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.tracks[path]
	if ok {
		t.Category = categoryOf(path, l.folders)
	}
	return t, ok
}

// All is every track, in no order.
func (l *Library) All() []Track {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Track, 0, len(l.tracks))
	for _, t := range l.tracks {
		t.Category = categoryOf(t.Path, l.folders)
		out = append(out, t)
	}
	return out
}

// SetFolders changes the folders the library comes from; Scan reads them.
func (l *Library) SetFolders(folders []string) error {
	var clean []string
	seen := map[string]bool{}
	known := map[string]bool{} // a folder already there stays, also while its disk is away
	l.mu.Lock()
	for _, f := range l.folders {
		known[f] = true
	}
	l.mu.Unlock()
	for _, f := range folders {
		f = strings.TrimSpace(f)
		if f == "" || seen[strings.ToLower(f)] {
			continue
		}
		if st, err := os.Stat(f); !known[filepath.Clean(f)] && (err != nil || !st.IsDir()) {
			return errors.New("no folder at " + f)
		}
		seen[strings.ToLower(f)] = true
		clean = append(clean, filepath.Clean(f))
	}
	l.mu.Lock()
	l.folders = clean
	l.mu.Unlock()
	return l.save()
}

// Scan looks through the folders: new and changed files are read (their tags and length), missing ones leave the
// library, with their marks. A folder that cannot be read now (a network drive that is down, a disk unplugged)
// keeps its tracks, and so does one that comes out empty, unless the operator asked for the scan (byHand). It runs
// until done or ctx ends; a second call while one runs does nothing.
func (l *Library) Scan(ctx context.Context, byHand bool) {
	l.mu.Lock()
	if l.scanning {
		l.mu.Unlock()
		return
	}
	l.scanning, l.scanned, l.scanErr = true, 0, ""
	folders := append([]string{}, l.folders...)
	l.mu.Unlock()
	changed := byHand
	defer func() {
		l.mu.Lock()
		l.scanning = false
		l.mu.Unlock()
		if changed {
			_ = l.save()
		}
	}()
	found := map[string]bool{}
	var unread []string // folders that could not be read now
	var todo []Track
	for _, root := range folders {
		before := len(found)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				unread = append(unread, p)
				if p == root {
					return err
				}
				return nil
			}
			if d.IsDir() || !audioExt[strings.ToLower(filepath.Ext(p))] {
				return nil
			}
			found[p] = true
			info, err := d.Info()
			if err != nil {
				return nil
			}
			l.mu.Lock()
			old, ok := l.tracks[p]
			l.mu.Unlock()
			if !ok || old.Size != info.Size() || old.Mod != info.ModTime().Unix() {
				todo = append(todo, Track{Path: p, Size: info.Size(), Mod: info.ModTime().Unix()})
			}
			return nil
		})
		if err != nil && ctx.Err() == nil {
			l.mu.Lock()
			l.scanErr = err.Error()
			l.mu.Unlock()
		}
		if len(found) == before && !byHand {
			unread = append(unread, root) // an unmounted disk can look like an empty folder
		}
	}
	if ctx.Err() != nil {
		return
	}
	l.mu.Lock()
	for p := range l.tracks {
		if !found[p] && !slices.ContainsFunc(unread, func(dir string) bool { return inside(p, dir) }) {
			delete(l.tracks, p)
			changed = true
		}
	}
	l.mu.Unlock()
	changed = changed || len(todo) > 0
	// Read the files four at a time: FFmpeg only opens each one.
	jobs := make(chan Track)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				if err := probe(ctx, l.ffmpeg, &t); err == nil {
					l.mu.Lock()
					if old := l.tracks[t.Path]; math.Abs(old.Duration-t.Duration) < 0.5 {
						t.Marks = old.Marks // only its tags changed: the marks still fit
					}
					l.tracks[t.Path] = t
					l.mu.Unlock()
				}
				l.mu.Lock()
				l.scanned++
				l.mu.Unlock()
			}
		}()
	}
	for _, t := range todo {
		if ctx.Err() != nil {
			break
		}
		jobs <- t
	}
	close(jobs)
	wg.Wait()
}

// setAnalysis keeps what was measured in a track.
func (l *Library) setAnalysis(path string, a Analysis) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.tracks[path]
	if !ok {
		return
	}
	t.Analysis = a
	l.tracks[path] = t
	if l.saveSoon == nil {
		l.saveSoon = time.AfterFunc(5*time.Second, func() {
			l.mu.Lock()
			l.saveSoon = nil
			l.mu.Unlock()
			_ = l.save()
		})
	}
}

func (l *Library) save() error {
	l.saving.Lock()
	defer l.saving.Unlock()
	if l.closed {
		return nil
	}
	l.mu.Lock()
	f := libraryFile{Folders: l.folders, Tracks: make([]Track, 0, len(l.tracks))}
	for _, t := range l.tracks {
		f.Tracks = append(f.Tracks, t)
	}
	l.mu.Unlock()
	sort.Slice(f.Tracks, func(i, j int) bool { return f.Tracks[i].Path < f.Tracks[j].Path })
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}

var (
	durationRe = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)
	tagRe      = regexp.MustCompile(`^\s{4,}(\w+)\s*: (.*)$`)
)

// probe reads a file's length and tags from what FFmpeg says about it.
func probe(ctx context.Context, ffmpeg string, t *Track) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-nostdin", "-i", t.Path)
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run() // without an output FFmpeg ends in an error, after describing the file
	return parseProbe(stderr.Bytes(), t)
}

func parseProbe(out []byte, t *Track) error {
	m := durationRe.FindSubmatch(out)
	if m == nil {
		return errors.New("not an audio file FFmpeg can read")
	}
	h, _ := strconv.Atoi(string(m[1]))
	mi, _ := strconv.Atoi(string(m[2]))
	s, _ := strconv.ParseFloat(string(m[3]), 64)
	t.Duration = float64(h*3600+mi*60) + s
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "Output #") || strings.HasPrefix(line, "Stream mapping") {
			break
		}
		tm := tagRe.FindStringSubmatch(line)
		if tm == nil {
			continue
		}
		v := strings.TrimSpace(tm[2])
		switch strings.ToLower(tm[1]) {
		case "title":
			if t.Title == "" {
				t.Title = v
			}
		case "artist":
			if t.Artist == "" {
				t.Artist = v
			}
		case "album":
			if t.Album == "" {
				t.Album = v
			}
		}
	}
	return nil
}
