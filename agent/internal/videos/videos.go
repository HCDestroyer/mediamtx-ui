// Package videos keeps the videos that channels play in a loop. A file of any common kind is uploaded in pieces, FFmpeg
// turns it once into an MPEG-TS of constant rate (smaller, in a quality the user chooses) and the original goes away.
// What is left plays through a plain file:// input, so on air it costs what reading a file costs.
package videos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"nodo/agent/internal/host"
)

const (
	// MaxBytes is the largest file accepted.
	MaxBytes = 8 << 30
	// MaxPiece is the largest piece of an upload in one request.
	MaxPiece = 16 << 20
	// maxVideos bounds the list; the disk is what really limits.
	maxVideos = 60
	maxName   = 80
	// spareMB stays free on the disk whatever is uploaded: the services write there too.
	spareMB = 1024
	// abandoned is how long an upload may stand still before it is forgotten.
	abandoned = 2 * time.Hour
	// stalled is how long a conversion may stand still before it is given up: the others are waiting.
	stalled = 3 * time.Minute
)

// The states of a video.
const (
	Uploading  = "uploading"
	Queued     = "queued"
	Converting = "converting"
	Ready      = "ready"
	Failed     = "failed"
)

// Why a video failed: the panel has a sentence for each.
const (
	WhyNoVideo = "no-video"    // nothing in it can be seen
	WhyRead    = "unreadable"  // FFmpeg could not decode it
	WhySpace   = "no-space"    // it would not fit once converted
	WhyLost    = "interrupted" // its original is gone
)

var (
	ErrNotFound = errors.New("no such video")
	ErrInvalid  = errors.New("invalid video")
	ErrTooBig   = fmt.Errorf("a video is limited to %d GB", MaxBytes>>30)
	ErrFormat   = errors.New("this kind of file is not a video Nodo can read")
	ErrSpace    = errors.New("there is not enough free disk space")
	ErrFull     = fmt.Errorf("there are already %d videos; delete one first", maxVideos)
	// ErrOffset: the piece does not follow what is already here. Received says where to go on.
	ErrOffset = errors.New("this piece does not follow the last one")
	ErrState  = errors.New("the video is not in a state for that")

	idRe = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// Video is one of the list.
type Video struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Quality string `json:"quality"`
	// MaxSec keeps only the beginning (a waiting screen); 0 keeps it whole.
	MaxSec int `json:"maxSec,omitempty"`
	// Size is that of the file as it was uploaded, and Received how much of it has come.
	Size     int64 `json:"size"`
	Received int64 `json:"received"`
	// Percent of the conversion; 0 also when it is not known.
	Percent int    `json:"percent,omitempty"`
	Why     string `json:"why,omitempty"`
	// What it became.
	FinalSize   int64   `json:"finalSize,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
	Width       int     `json:"width,omitempty"`
	Height      int     `json:"height,omitempty"`
	Kbps        int     `json:"kbps,omitempty"`
	At          int64   `json:"at"`
	// URL is the input address that plays it; only when it is ready.
	URL string `json:"url,omitempty"`
	// format is the FFmpeg demuxer, decided by the first bytes.
	Format string `json:"format,omitempty"`
}

// Store keeps the videos under <data>/videos.
type Store struct {
	dir    string
	ffmpeg string
	log    *slog.Logger

	mu     sync.Mutex
	list   []*Video
	moved  map[string]time.Time // when an upload last grew
	busy   map[string]bool      // a piece is being written
	cancel context.CancelFunc   // of the conversion under way
	now    string               // its id

	wake chan struct{}
	done chan struct{}
	stop context.CancelFunc

	capOnce sync.Once
	caps    codecs
	freeMB  func(string) (uint64, bool)
	stalled time.Duration
}

// Open reads the list, forgets half uploads and goes on with the conversions that a restart cut.
func Open(ctx context.Context, dataDir, ffmpeg string, log *slog.Logger) (*Store, error) {
	dir, err := filepath.Abs(filepath.Join(dataDir, "videos"))
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, ffmpeg: ffmpeg, log: log, moved: map[string]time.Time{}, busy: map[string]bool{}, wake: make(chan struct{}, 1), done: make(chan struct{}), freeMB: host.DiskFreeMB, stalled: stalled}
	b, err := os.ReadFile(s.stateFile())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.list); err != nil { // a cut of power, perhaps: the channels start all the same
			log.Error("the list of videos is damaged: it was set aside and a new one begins", "file", s.stateFile(), "error", err)
			s.list = nil
			_ = os.Rename(s.stateFile(), s.stateFile()+".damaged")
		}
	}
	s.recover()
	ctx, s.stop = context.WithCancel(ctx)
	go s.work(ctx)
	return s, nil
}

// Close stops the conversion under way; it starts again with the agent.
func (s *Store) Close() {
	s.stop()
	<-s.done
}

func (s *Store) stateFile() string           { return filepath.Join(s.dir, "videos.json") }
func (s *Store) original(id string) string   { return filepath.Join(s.dir, id+".orig") }
func (s *Store) unfinished(id string) string { return filepath.Join(s.dir, id+".part") }
func (s *Store) poster(id string) string     { return filepath.Join(s.dir, id+".jpg") }

// Path is the file that plays.
func (s *Store) Path(id string) string { return filepath.Join(s.dir, id+".ts") }

func (s *Store) recover() {
	s.list = slices.DeleteFunc(s.list, func(v *Video) bool { return v == nil || !idRe.MatchString(v.ID) || v.State == Uploading })
	keep := map[string]bool{filepath.Base(s.stateFile()): true}
	for _, v := range s.list {
		if v.State == Converting {
			v.State, v.Percent = Queued, 0
		}
		if v.State == Queued {
			if _, err := os.Stat(s.original(v.ID)); err != nil {
				v.State, v.Why = Failed, WhyLost
			} else {
				keep[filepath.Base(s.original(v.ID))] = true
			}
		}
		if _, err := os.Stat(s.Path(v.ID)); v.State == Ready && err != nil {
			v.State, v.Why = Failed, WhyLost
		}
		if v.State == Ready {
			keep[filepath.Base(s.Path(v.ID))], keep[filepath.Base(s.poster(v.ID))] = true, true
		}
	}
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if n := e.Name(); !keep[n] && halfMade.MatchString(n) {
			_ = os.Remove(filepath.Join(s.dir, n))
		}
	}
	if len(s.list) > 0 {
		_ = s.saveLocked()
	}
}

// halfMade are the files this package leaves half way. Anything else stays: a converted video that is not in the list may
// still be playing in a channel, if the list was lost.
var halfMade = regexp.MustCompile(`^([0-9a-f]{12}\.(orig|part)|\.tmp-.*)$`)

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, ".tmp-list")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.stateFile())
}

func (s *Store) findLocked(id string) *Video {
	i := slices.IndexFunc(s.list, func(v *Video) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return s.list[i]
}

func (s *Store) viewLocked(v *Video) Video {
	c := *v
	c.Format = ""
	if c.State == Ready {
		p := filepath.ToSlash(s.Path(c.ID))
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		c.URL = fmt.Sprintf("file://%s#rate=%d", p, c.Kbps)
	}
	return c
}

// List gives them all, the newest first.
func (s *Store) List() []Video {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Video, 0, len(s.list))
	for i := len(s.list) - 1; i >= 0; i-- {
		out = append(out, s.viewLocked(s.list[i]))
	}
	return out
}

// Get gives one.
func (s *Store) Get(id string) (Video, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.findLocked(id); v != nil {
		return s.viewLocked(v), nil
	}
	return Video{}, ErrNotFound
}

// FreeMB is the room left for videos, without what must stay free; false when the system does not say.
func (s *Store) FreeMB() (uint64, bool) {
	at := s.dir
	if _, err := os.Stat(at); err != nil {
		at = filepath.Dir(at)
	}
	free, ok := s.freeMB(at)
	return free - min(free, spareMB), ok
}

func cleanName(name string) string {
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return ' '
		}
		return r
	}, name)), " ")
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName])
	}
	if name == "" {
		name = "Video"
	}
	return name
}

// Create announces an upload: what follows are its pieces.
func (s *Store) Create(name, quality string, size int64, maxSec int) (Video, error) {
	if err := s.Available(); err != nil {
		return Video{}, err
	}
	if _, ok := qualities[quality]; !ok || size <= 0 || maxSec < 0 {
		return Video{}, ErrInvalid
	}
	if size > MaxBytes {
		return Video{}, ErrTooBig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgetLocked()
	if len(s.list) >= maxVideos {
		return Video{}, ErrFull
	}
	var coming int64 // what other uploads still have to bring
	for _, v := range s.list {
		if v.State == Uploading {
			coming += v.Size - v.Received
		}
	}
	if free, ok := s.FreeMB(); ok && uint64(size+coming)>>20 >= free {
		return Video{}, ErrSpace
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return Video{}, err
	}
	v := &Video{ID: hex.EncodeToString(b), Name: cleanName(name), State: Uploading, Quality: quality, MaxSec: maxSec, Size: size, At: time.Now().Unix()}
	s.list = append(s.list, v)
	s.moved[v.ID] = time.Now()
	if err := s.saveLocked(); err != nil {
		s.list = s.list[:len(s.list)-1]
		return Video{}, err
	}
	return s.viewLocked(v), nil
}

// forgetLocked drops the uploads that nobody goes on with.
func (s *Store) forgetLocked() {
	s.list = slices.DeleteFunc(s.list, func(v *Video) bool {
		if v.State != Uploading || s.busy[v.ID] || time.Since(s.moved[v.ID]) < abandoned {
			return false
		}
		delete(s.moved, v.ID)
		_ = os.Remove(s.original(v.ID))
		return true
	})
}

// Write adds a piece that starts at an offset. The last one sends the video to be converted. What came of a piece that
// was cut counts: Received tells where to go on.
func (s *Store) Write(id string, offset int64, r io.Reader) (Video, error) {
	s.mu.Lock()
	v := s.findLocked(id)
	if v == nil {
		s.mu.Unlock()
		return Video{}, ErrNotFound
	}
	if v.State != Uploading || s.busy[id] {
		defer s.mu.Unlock()
		return s.viewLocked(v), ErrState
	}
	if offset != v.Received {
		defer s.mu.Unlock()
		return s.viewLocked(v), ErrOffset
	}
	left := v.Size - v.Received
	s.busy[id] = true
	s.mu.Unlock()

	n, format, err := s.append(id, offset, left, r)

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
	if s.findLocked(id) == nil { // deleted meanwhile
		_ = os.Remove(s.original(id))
		return Video{}, ErrNotFound
	}
	v.Received += n
	s.moved[id] = time.Now()
	if format != "" {
		v.Format = format
	}
	if errors.Is(err, ErrFormat) { // nothing to go on with
		s.removeLocked(id)
		return Video{}, err
	}
	if errors.Is(err, syscall.ENOSPC) { // it would keep the disk full for the channels too
		s.removeLocked(id)
		return Video{}, ErrSpace
	}
	if err != nil {
		return s.viewLocked(v), err
	}
	if v.Received == v.Size {
		v.State = Queued
		delete(s.moved, id)
		if err := s.saveLocked(); err != nil {
			return s.viewLocked(v), err
		}
		s.poke()
	}
	return s.viewLocked(v), nil
}

func (s *Store) append(id string, offset, left int64, r io.Reader) (n int64, format string, err error) {
	f, err := os.OpenFile(s.original(id), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return 0, "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return 0, "", err
	}
	n, err = io.Copy(f, io.LimitReader(r, left))
	if err == nil && n == left {
		if extra, _ := io.CopyN(io.Discard, r, 1); extra > 0 {
			return 0, "", fmt.Errorf("%w: it brings more than it said", ErrInvalid)
		}
	}
	if offset < headBytes && (offset+n >= headBytes || n == left) { // now its beginning is here
		b := make([]byte, headBytes)
		got, _ := f.ReadAt(b, 0)
		if format = sniff(b[:got]); format == unknown {
			return n, "", ErrFormat
		}
	}
	return n, format, err
}

// Delete takes a video away, also while it uploads or converts. Whoever calls it looks whether a channel plays it.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findLocked(id) == nil {
		return ErrNotFound
	}
	if s.now == id && s.cancel != nil {
		s.cancel() // the worker takes its files away when FFmpeg lets go of them
	}
	return s.removeLocked(id)
}

func (s *Store) removeLocked(id string) error {
	s.list = slices.DeleteFunc(s.list, func(v *Video) bool { return v.ID == id })
	delete(s.moved, id)
	for _, p := range []string{s.original(id), s.Path(id), s.poster(id)} {
		_ = os.Remove(p)
	}
	return s.saveLocked()
}

// Poster is a picture of the video, a JPEG.
func (s *Store) Poster(id string) ([]byte, error) {
	if _, err := s.Get(id); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(s.poster(id))
	if err != nil {
		return nil, ErrNotFound
	}
	return b, nil
}

func (s *Store) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
