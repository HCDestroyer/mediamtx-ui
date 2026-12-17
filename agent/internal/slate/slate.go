// Package slate makes the "waiting screen" a service plays while none of its inputs delivers anything: a short
// looping MPEG-TS built once with FFmpeg (a card with the channel name and a text, an uploaded picture or an uploaded
// video, the last two with the name and the text over them unless hidden) and kept in the data directory. Nothing here runs unless the user turned the slate on.
package slate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultAfter is how long every input must have been down before the slate takes over.
	DefaultAfter = 10
	MinAfter     = 3
	MaxAfter     = 300
	// MaxName is the longest channel name drawn on the card (longer ones would run off the picture).
	MaxName = 32
	// MaxText bounds the text under the channel name.
	MaxText = 60
	// DefaultText is shown when the user did not write one.
	DefaultText = "Sin señal"

	// Duration is the length of the looping clip.
	Duration = 10 * time.Second

	Inherit = "inherit"
	On      = "on"
	Off     = "off"
)

// Channel is the slate settings of one service. A nil or empty Mode follows the agent's default.
type Channel struct {
	// Mode is "" or "inherit" (use the agent's default), "on" (this service's own slate) or "off".
	Mode string `json:"mode,omitempty"`
	// Title is the big line of the card; empty means the channel's name.
	Title string `json:"title,omitempty"`
	// Text is the line under the title; empty means the agent's text, then DefaultText.
	Text string `json:"text,omitempty"`
	// Background is one of Backgrounds; empty means the agent's (its picture included), then BgDark. Ignored when
	// Image is set.
	Background string `json:"background,omitempty"`
	// Image is the id of an uploaded picture or video (see IsVideoID); empty draws the card.
	Image string `json:"image,omitempty"`
	// HideText shows the picture alone, without the title and the text over it (a picture that carries its own
	// words). Only used with Image.
	HideText bool `json:"hideText,omitempty"`
	// AfterSec is how long every input must have been down; 0 means DefaultAfter.
	AfterSec int `json:"afterSec,omitempty"`
}

// Settings is the agent-wide default, applied to every service that follows it. Off unless Enabled.
type Settings struct {
	Enabled    bool   `json:"enabled"`
	Text       string `json:"text,omitempty"`
	Background string `json:"background,omitempty"`
	Image      string `json:"image,omitempty"`
	// HideText shows the picture alone, without the title and the text over it. Only used with Image.
	HideText bool `json:"hideText,omitempty"`
	AfterSec int  `json:"afterSec,omitempty"`
}

// Spec is what to play for one service, with every default resolved.
type Spec struct {
	Name       string // the title drawn on the card: the channel's own title, or its name
	Text       string
	Background string
	Image      string
	// HideText draws the picture alone; always false without Image.
	HideText bool
	AfterSec int
}

// After is the wait before the slate takes over.
func (s Spec) After() time.Duration { return time.Duration(s.AfterSec) * time.Second }

var (
	imageRe = regexp.MustCompile(`^[0-9a-f]{16}\.(png|jpg|mp4|mts)$`)
	// ErrImage is returned for a picture that is not accepted.
	ErrImage = errors.New("invalid image")
	// ErrInUse is returned when a picture cannot be deleted because the agent's default slate uses it.
	ErrInUse = errors.New("the picture is the agent's default slate")
)

// IsImageID reports whether id has the shape of an uploaded picture's or video's id.
func IsImageID(id string) bool { return imageRe.MatchString(id) }

// ValidateText checks the card text.
func ValidateText(t string) error {
	if utf8.RuneCountInString(t) > MaxText {
		return fmt.Errorf("the slate text is limited to %d characters", MaxText)
	}
	if !utf8.ValidString(t) {
		return fmt.Errorf("the slate text is not valid UTF-8")
	}
	for _, r := range t {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("the slate text cannot contain control characters")
		}
	}
	return nil
}

func validateCommon(text, background, image string, after int) error {
	if err := ValidateText(text); err != nil {
		return err
	}
	if !ValidBackground(background) {
		return fmt.Errorf("the slate background must be one of %v", Backgrounds)
	}
	if image != "" && !IsImageID(image) {
		return fmt.Errorf("the slate image id is not valid")
	}
	if after != 0 && (after < MinAfter || after > MaxAfter) {
		return fmt.Errorf("the slate delay must be between %d and %d seconds", MinAfter, MaxAfter)
	}
	return nil
}

// Validate checks a service's slate settings.
func (c *Channel) Validate() error {
	if c == nil {
		return nil
	}
	switch c.Mode {
	case "", Inherit, On, Off:
	default:
		return fmt.Errorf("the slate mode must be %q, %q or %q", Inherit, On, Off)
	}
	if utf8.RuneCountInString(c.Title) > MaxName {
		return fmt.Errorf("the slate title is limited to %d characters", MaxName)
	}
	if err := ValidateText(c.Title); err != nil {
		return err
	}
	return validateCommon(c.Text, c.Background, c.Image, c.AfterSec)
}

// Validate checks the default settings.
func (s Settings) Validate() error { return validateCommon(s.Text, s.Background, s.Image, s.AfterSec) }

// Resolve says whether a service has a slate and what it shows. name is the service's name.
func Resolve(c *Channel, def Settings, name string) (Spec, bool) {
	mode := ""
	if c != nil {
		mode = c.Mode
	}
	var sp Spec
	switch mode {
	case Off:
		return Spec{}, false
	case On:
		sp = Spec{Text: c.Text, Background: c.Background, Image: c.Image, HideText: c.HideText, AfterSec: c.AfterSec}
		// The text and the background are universal: a channel that leaves them empty takes the agent's, and the
		// agent's background may be its picture.
		if strings.TrimSpace(sp.Text) == "" {
			sp.Text = def.Text
		}
		if sp.Background == "" && sp.Image == "" {
			sp.Background, sp.Image, sp.HideText = def.Background, def.Image, def.HideText
		}
	default:
		if !def.Enabled {
			return Spec{}, false
		}
		sp = Spec{Text: def.Text, Background: def.Background, Image: def.Image, HideText: def.HideText, AfterSec: def.AfterSec}
	}
	if c != nil && strings.TrimSpace(c.Title) != "" {
		name = c.Title // a channel may title its card itself, whether it follows the default or not
	}
	sp.Name = strings.TrimSpace(name)
	if r := []rune(sp.Name); len(r) > MaxName {
		sp.Name = string(r[:MaxName])
	}
	if strings.TrimSpace(sp.Text) == "" {
		sp.Text = DefaultText
	}
	if sp.AfterSec == 0 {
		sp.AfterSec = DefaultAfter
	}
	if sp.Background == "" {
		sp.Background = BgDark
	}
	if sp.Image != "" {
		sp.Background = "" // the picture replaces the background; the title and the text go over it
	} else {
		sp.HideText = false
	}
	return sp, true
}

// Key identifies the clip a spec produces; equal keys share one cached file.
func (s Spec) Key() string {
	h := sha256.New()
	fmt.Fprintf(h, "v%d\x00%s\x00%s\x00%s\x00%s\x00%t", encoderVersion, s.Name, s.Text, s.Image, s.Background, s.HideText)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Store keeps the default settings, the uploaded pictures and the built clips under <data>/slate*.
type Store struct {
	dir    string // <data>/slates
	file   string // <data>/slate.json
	ffmpeg string

	mu  sync.Mutex
	def Settings

	build   sync.Mutex // one encode at a time: it is a rare, short job and must not compete with the streams
	jobsMu  sync.Mutex
	jobs    map[string]*job
	failed  map[string]failure
	capOnce sync.Once
	caps    capabilities
}

type failure struct {
	err error
	at  time.Time
}

// retryAfter is how long a failed build is remembered before it may be tried again.
const retryAfter = 30 * time.Second

// Open reads the saved default (if any) and forgets clips nobody asked for in two weeks.
func Open(dataDir, ffmpeg string) (*Store, error) {
	s := &Store{dir: filepath.Join(dataDir, "slates"), file: filepath.Join(dataDir, "slate.json"), ffmpeg: ffmpeg, jobs: map[string]*job{}, failed: map[string]failure{}}
	b, err := os.ReadFile(s.file)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s.def); err != nil {
			return nil, fmt.Errorf("%s: %w", s.file, err)
		}
	}
	s.prune(14 * 24 * time.Hour)
	return s, nil
}

// Default returns the agent-wide default.
func (s *Store) Default() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.def
}

// SetDefault validates and saves the default. The picture it names must exist.
func (s *Store) SetDefault(d Settings) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if d.Image != "" {
		if _, err := s.ImagePath(d.Image); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.file, b, 0o600); err != nil {
		return err
	}
	s.def = d
	return nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// prune removes built clips and temporary files that have not been used for max.
func (s *Store) prune(max time.Duration) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".ts") && !strings.HasPrefix(n, ".tmp-") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > max {
			os.Remove(filepath.Join(s.dir, n))
		}
	}
}
