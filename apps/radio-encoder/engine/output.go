package engine

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Output is one destination of the booth: a server, the codec and bitrate it gets.
type Output struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	// URL is where it goes:
	//	icecast://source:<password>@host:8000/<mount>   Icecast, SHOUTcast 2 or Nodo Radio (http://, or icecasts:// and
	//	                                                https:// with TLS)
	//	srt://host:8890?streamid=<mount>:<password>     Nodo Radio or any SRT server, as MPEG-TS (AAC or MP3)
	URL      string `json:"url"`
	Codec    string `json:"codec"` // opus, aac or mp3
	Kbps     int    `json:"kbps"`
	Mono     bool   `json:"mono,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// codec is how FFmpeg makes one of the booth's codecs.
type codec struct {
	encoder, muxer, ctype string
	min, max              int
	srt                   bool // can go in MPEG-TS over SRT (what Nodo Radio reads)
}

var codecs = map[string]codec{
	"mp3":  {"libmp3lame", "mp3", "audio/mpeg", 32, 320, true},
	"aac":  {"aac", "adts", "audio/aac", 24, 320, true},
	"opus": {"libopus", "ogg", "audio/ogg", 16, 256, false},
}

// target is a parsed output URL.
type target struct {
	kind     string // "icecast" or "srt"
	tls      bool
	host     string // host:port
	mount    string // /mount (Icecast)
	user     string
	password string
	streamID string // SRT
	query    url.Values
}

func parseTarget(raw string) (target, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return target{}, errors.New("the address is not valid")
	}
	t := target{host: u.Host, query: u.Query()}
	switch strings.ToLower(u.Scheme) {
	case "icecast", "http":
		t.kind = "icecast"
	case "icecasts", "https":
		t.kind, t.tls = "icecast", true
	case "srt":
		t.kind = "srt"
	default:
		return target{}, fmt.Errorf("the address must start with icecast://, http://, https:// or srt:// (not %s://)", u.Scheme)
	}
	if u.Port() == "" {
		port := map[string]string{"icecast": "8000", "srt": "8890"}[t.kind]
		if t.tls {
			port = "443"
		}
		t.host += ":" + port
	}
	if t.kind == "srt" {
		t.streamID = t.query.Get("streamid")
		if t.streamID == "" && u.User != nil {
			pass, _ := u.User.Password()
			t.streamID = strings.TrimPrefix(u.Path, "/") + ":" + pass
		}
		return t, nil
	}
	t.mount = u.EscapedPath()
	if t.mount == "" || t.mount == "/" {
		return target{}, errors.New("the address needs the mount point, like icecast://source:password@host:8000/live")
	}
	t.user = "source"
	if u.User != nil {
		if n := u.User.Username(); n != "" {
			t.user = n
		}
		t.password, _ = u.User.Password()
	}
	if t.password == "" {
		return target{}, errors.New("the address needs the password, like icecast://source:password@host:8000/live")
	}
	return t, nil
}

// check validates an output and fills the defaults.
func (o *Output) check() error {
	if o.Codec == "" {
		o.Codec = "mp3"
	}
	c, ok := codecs[o.Codec]
	if !ok {
		return fmt.Errorf("output %s: the codec is opus, aac or mp3", o.ID)
	}
	if o.Kbps == 0 {
		o.Kbps = 128
		if o.Codec == "opus" {
			o.Kbps = 64
		}
	}
	if o.Kbps < c.min || o.Kbps > c.max {
		return fmt.Errorf("output %s: %s goes from %d to %d kbit/s", o.ID, o.Codec, c.min, c.max)
	}
	t, err := parseTarget(o.URL)
	if err != nil {
		return fmt.Errorf("output %s: %w", o.ID, err)
	}
	if t.kind == "srt" && !c.srt {
		return fmt.Errorf("output %s: over SRT the audio goes as AAC or MP3", o.ID)
	}
	return nil
}

// Redacted is the URL without its password, to show and to log.
func (o Output) Redacted() string {
	u, err := url.Parse(o.URL)
	if err != nil {
		return "?"
	}
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	q := u.Query()
	if id := q.Get("streamid"); id != "" {
		// Nodo Radio splits at the first colon: everything after it is the password, colons included.
		if i := strings.IndexByte(strings.TrimPrefix(id, "publish:"), ':'); i >= 0 {
			i += len(id) - len(strings.TrimPrefix(id, "publish:"))
			q.Set("streamid", id[:i]+":***")
			u.RawQuery, _ = url.QueryUnescape(q.Encode()) // to read, not to dial: streamid=live:***
		}
	}
	return u.String()
}
