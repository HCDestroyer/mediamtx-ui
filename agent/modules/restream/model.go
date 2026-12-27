package restream

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"nodo/agent/internal/slate"
)

var (
	// ErrInvalid is a request the operator can fix.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound is a broadcast or destination that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrInUse is a destination that a broadcast still sends to.
	ErrInUse = errors.New("in use")
)

const (
	maxDestinations = 100
	maxBroadcasts   = 100
	maxTargets      = 30
	maxSlots        = 30

	clipCard = "card"
)

// Destination is a place to send video to: a channel on a platform, or any RTMP or SRT server.
type Destination struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Platform is the panel's id of the platform ("youtube", "twitch"... or "custom"); the server only keeps it.
	Platform string `json:"platform"`
	// URL is the server's address, without the stream key for RTMP.
	URL string `json:"url"`
	// Key is the stream key. It never leaves the server: the API only says whether there is one.
	Key string `json:"key,omitempty"`
	// Account is the connected account it publishes with; then the platform gives the address and the key each time.
	Account string `json:"account,omitempty"`
	// Crosspost are other Facebook pages that show the same live video.
	Crosspost []CrossPage `json:"crosspost,omitempty"`
	// Stream is the YouTube entry point made for this destination, used again every time.
	Stream string `json:"stream,omitempty"`
	// Owner is the person of the panel who made it, and Shared the others who may send to it.
	Owner  string   `json:"owner,omitempty"`
	Shared []string `json:"shared,omitempty"`
}

// CrossPage is a Facebook page that shows the live video of another.
type CrossPage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Post also publishes it on that page; without it, the page finds it among the videos it may use.
	Post bool `json:"post,omitempty"`
}

// same says whether a connection open for one destination serves for the other.
func (d Destination) same(o Destination) bool {
	return d.URL == o.URL && d.Key == o.Key && d.Account == o.Account
}

// Source is the channel a broadcast sends.
type Source struct {
	// Kind is "service" (a channel of Nodo, by id) or "path" (a MediaMTX path, by name).
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Target is a destination of a broadcast. Off keeps it in the list without sending to it.
type Target struct {
	ID  string `json:"id"`
	Off bool   `json:"off,omitempty"`
	// Quality is its own, when it is not the broadcast's.
	Quality *Quality `json:"quality,omitempty"`
	// Title and Description are its own, when they are not the broadcast's.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// Backup is what goes out while the channel fails.
type Backup struct {
	// Source is another channel, kept ready.
	Source Source `json:"source"`
	// Clip is what plays when there is no channel at all: "card" for a card with Text, or an uploaded picture or video.
	Clip string `json:"clip,omitempty"`
	Text string `json:"text,omitempty"`
}

// Who can see a live video on the platforms.
const (
	privacyPublic   = "public"
	privacyUnlisted = "unlisted"
	privacyPrivate  = "private"
)

// Quality modes.
const (
	ModeAuto   = "auto"   // copies the video when platforms take it as it is, converts it otherwise
	ModeEncode = "encode" // always converts
	ModeCopy   = "copy"   // never converts the video
)

// Quality is how the video is sent. Zero values are chosen from the source.
type Quality struct {
	Mode string `json:"mode"`
	// Height of the picture (its width in a vertical one), never more than the source's.
	Height int `json:"height,omitempty"`
	Kbps   int `json:"kbps,omitempty"`
	FPS    int `json:"fps,omitempty"`
	// Vertical makes a 9:16 picture: the channel in the middle, over itself enlarged and blurred.
	Vertical bool `json:"vertical,omitempty"`
	// AudioTrack is which of the channel's audio tracks goes out, from 0.
	AudioTrack int `json:"audioTrack,omitempty"`
	// GPU encodes with an NVIDIA card instead of the processor.
	GPU bool `json:"gpu,omitempty"`
}

// Slot is a time the broadcast goes out on its own: some days of the week, or one date.
type Slot struct {
	// Days of the week, 0 is Sunday. Empty when Date is set.
	Days []int `json:"days,omitempty"`
	// Date is one day, 2006-01-02.
	Date string `json:"date,omitempty"`
	// From and To are 15:04 in the server's time; a To that is not after From is the next day.
	From string `json:"from"`
	To   string `json:"to"`
}

// Broadcast sends one channel to several destinations at once.
type Broadcast struct {
	ID string `json:"id"`
	// Owner is the person of the panel who made it.
	Owner   string   `json:"owner,omitempty"`
	Name    string   `json:"name"`
	Source  Source   `json:"source"`
	Targets []Target `json:"targets"`
	Quality Quality  `json:"quality"`
	Backup  Backup   `json:"backup"`
	// Title, Description and Privacy go to the platforms with a connected account.
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Privacy     string `json:"privacy,omitempty"`
	Schedule    []Slot `json:"schedule,omitempty"`
	// Live is the operator's wish: it stays on until they stop it, also after the server restarts.
	Live bool `json:"live,omitempty"`
	// SkipUntil leaves out the slot in progress: the operator stopped it before its end.
	SkipUntil *time.Time `json:"skipUntil,omitempty"`
}

type state struct {
	Destinations []Destination `json:"destinations"`
	Broadcasts   []Broadcast   `json:"broadcasts"`
	Apps         Apps          `json:"apps"`
	Accounts     []Account     `json:"accounts,omitempty"`
	Posts        []Post        `json:"posts,omitempty"`
	Studios      []Studio      `json:"studios,omitempty"`
}

// qualityOf is the quality of a destination of the broadcast.
func (b Broadcast) qualityOf(t Target) Quality {
	if t.Quality != nil {
		return *t.Quality
	}
	return b.Quality
}

// words are the title and the description a destination gets.
func (b Broadcast) words(dest string) (title, description string) {
	title, description = b.Title, b.Description
	for _, t := range b.Targets {
		if t.ID == dest {
			if t.Title != "" {
				title = t.Title
			}
			if t.Description != "" {
				description = t.Description
			}
		}
	}
	if title == "" {
		title = b.Name
	}
	return title, description
}

var (
	idRe       = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	platformRe = regexp.MustCompile(`^[a-z0-9-]{1,30}$`)
	pathRe     = regexp.MustCompile(`^[A-Za-z0-9_.~-]+(/[A-Za-z0-9_.~-]+)*$`)
	serviceRe  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	pageRe     = regexp.MustCompile(`^\d{1,32}$`)
	clockRe    = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > 80 || strings.ContainsFunc(s, isControl) {
		return s, invalid("the name goes from 1 to 80 characters")
	}
	return s, nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// blank reports a character that would end an address in FFmpeg's RTMP and SRT options.
func blank(r rune) bool { return r <= 0x20 || r == 0x7f || r == 0xa0 }

// rtmp says whether the destination takes a stream key after its address.
func (d Destination) rtmp() bool {
	low := strings.ToLower(d.URL)
	return strings.HasPrefix(low, "rtmp://") || strings.HasPrefix(low, "rtmps://")
}

func (d *Destination) clean() error {
	var err error
	if d.Name, err = cleanName(d.Name); err != nil {
		return err
	}
	if !platformRe.MatchString(d.Platform) {
		return invalid("unknown platform")
	}
	d.URL, d.Key = strings.TrimSpace(d.URL), strings.TrimSpace(d.Key)
	if d.Account != "" {
		d.URL, d.Key = "", ""
		if len(d.Crosspost) > 50 || slices.ContainsFunc(d.Crosspost, func(p CrossPage) bool { return !pageRe.MatchString(p.ID) || len(p.Name) > 200 }) {
			return invalid("the pages to crosspost to are not valid")
		}
		return nil
	}
	d.Crosspost, d.Stream = nil, ""
	if len(d.URL) > 500 || len(d.Key) > 500 || strings.ContainsFunc(d.URL, blank) || strings.ContainsFunc(d.Key, blank) {
		return invalid("the address and the key have no spaces and up to 500 characters")
	}
	u, err := url.Parse(d.URL)
	if err != nil || u.Hostname() == "" {
		return invalid("the address of the server is not valid")
	}
	switch strings.ToLower(u.Scheme) {
	case "rtmp", "rtmps":
		if strings.Trim(u.Path, "/") == "" {
			return invalid("an RTMP address needs its application, like rtmp://server/live")
		}
	case "srt":
		if u.Port() == "" {
			return invalid("an SRT address needs its port, like srt://server:9000")
		}
		d.Key = "" // it goes in the address: streamid and passphrase
	default:
		return invalid("the address starts with rtmp://, rtmps:// or srt://")
	}
	return nil
}

// hidden stands where a secret was.
const hidden = "***"

var srtSecretRe = regexp.MustCompile(`(?i)([?&](?:streamid|passphrase)=)[^&]+`)

// publicURL is the address as the panel sees it, without the secrets some carry inside.
func (d Destination) publicURL() string {
	u := srtSecretRe.ReplaceAllString(d.URL, "${1}"+hidden)
	if i := strings.Index(u, "://"); i >= 0 {
		if at := strings.LastIndex(u, "@"); at > i && !strings.Contains(u[i+3:at], "/") {
			u = u[:i+3] + hidden + u[at:]
		}
	}
	return u
}

// address is where FFmpeg sends to, with its key.
func (d Destination) address() string {
	if d.rtmp() {
		if d.Key == "" {
			return d.URL
		}
		return strings.TrimRight(d.URL, "/") + "/" + strings.TrimLeft(d.Key, "/")
	}
	if strings.Contains(d.URL, "pkt_size=") {
		return d.URL
	}
	sep := "?"
	if strings.Contains(d.URL, "?") {
		sep = "&"
	}
	return d.URL + sep + "pkt_size=1316"
}

func (s Source) valid() bool {
	switch s.Kind {
	case "service":
		return serviceRe.MatchString(s.ID)
	case "path":
		return len(s.ID) <= 200 && pathRe.MatchString(s.ID) && !strings.Contains(s.ID, "..")
	}
	return false
}

func (b *Backup) clean(main Source) error {
	if b.Source.ID == "" {
		b.Source = Source{}
	} else if !b.Source.valid() {
		return invalid("the backup channel is not valid")
	} else if b.Source == main {
		return invalid("the backup channel must be another one")
	}
	if b.Clip != "" && b.Clip != clipCard && !slate.IsImageID(b.Clip) {
		return invalid("the backup picture is not valid")
	}
	b.Text = strings.TrimSpace(b.Text)
	if b.Clip == "" {
		b.Text = ""
	}
	if err := slate.ValidateText(b.Text); err != nil {
		return invalid("%v", err)
	}
	return nil
}

// cleanWords checks a title and a description with the limits of the strictest platform.
func cleanWords(title, description *string) error {
	*title, *description = strings.TrimSpace(*title), strings.TrimSpace(strings.ReplaceAll(*description, "\r\n", "\n"))
	if utf8.RuneCountInString(*title) > 100 || strings.ContainsFunc(*title, isControl) {
		return invalid("the title has up to 100 characters, in one line")
	}
	if len(*description) > 5000 {
		return invalid("the description has up to 5000 characters")
	}
	return nil
}

func (q *Quality) clean() error {
	if q.Mode == "" {
		q.Mode = ModeAuto
	}
	switch {
	case q.Mode != ModeAuto && q.Mode != ModeEncode && q.Mode != ModeCopy:
		return invalid("unknown quality mode")
	case !slices.Contains([]int{0, 360, 480, 540, 720, 1080, 1440, 2160}, q.Height):
		return invalid("unknown picture size")
	case q.Kbps != 0 && (q.Kbps < 300 || q.Kbps > 51000):
		return invalid("the video goes from 300 to 51000 kbps")
	case !slices.Contains([]int{0, 24, 25, 30, 50, 60}, q.FPS):
		return invalid("unknown frame rate")
	case q.AudioTrack < 0 || q.AudioTrack > 15:
		return invalid("unknown audio track")
	}
	if q.Mode == ModeCopy { // nothing of the picture can change
		*q = Quality{Mode: ModeCopy, AudioTrack: q.AudioTrack}
	}
	return nil
}

func (s *Slot) clean() error {
	if !clockRe.MatchString(s.From) || !clockRe.MatchString(s.To) {
		return invalid("the times of the schedule are like 18:30")
	}
	if s.Date != "" {
		if _, err := time.Parse(time.DateOnly, s.Date); err != nil {
			return invalid("the date of the schedule is not valid")
		}
		s.Days = nil
		return nil
	}
	slices.Sort(s.Days)
	s.Days = slices.Compact(s.Days)
	if len(s.Days) == 0 || s.Days[0] < 0 || s.Days[len(s.Days)-1] > 6 {
		return invalid("choose the days of the schedule")
	}
	return nil
}

// clean checks a broadcast; known says whether a destination exists.
func (b *Broadcast) clean(known func(id string) bool) error {
	var err error
	if b.Name, err = cleanName(b.Name); err != nil {
		return err
	}
	if !b.Source.valid() {
		return invalid("choose the channel to send")
	}
	if err := b.Backup.clean(b.Source); err != nil {
		return err
	}
	if err := cleanWords(&b.Title, &b.Description); err != nil {
		return err
	}
	switch b.Privacy {
	case "", privacyPublic, privacyUnlisted, privacyPrivate:
	default:
		return invalid("unknown privacy")
	}
	if len(b.Targets) > maxTargets {
		return invalid("a broadcast has up to %d destinations", maxTargets)
	}
	seen := map[string]bool{}
	for i := range b.Targets {
		t := &b.Targets[i]
		if t.Quality != nil {
			q := *t.Quality // the caller's is not touched
			if err := q.clean(); err != nil {
				return err
			}
			t.Quality = &q
		}
		if err := cleanWords(&t.Title, &t.Description); err != nil {
			return err
		}
		if !known(t.ID) {
			return invalid("one of the destinations does not exist")
		}
		if seen[t.ID] {
			return invalid("a destination is twice in the list")
		}
		seen[t.ID] = true
	}
	if b.Targets == nil {
		b.Targets = []Target{}
	}
	if err := b.Quality.clean(); err != nil {
		return err
	}
	if len(b.Schedule) > maxSlots {
		return invalid("a broadcast has up to %d times", maxSlots)
	}
	for i := range b.Schedule {
		if err := b.Schedule[i].clean(); err != nil {
			return err
		}
	}
	return nil
}
