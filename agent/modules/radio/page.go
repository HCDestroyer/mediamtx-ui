package radio

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The public page of a station, on the radio port: /escuchar/<mount> is a player with what is playing and the last
// songs, /escuchar/<mount>/mini the same as a strip to put in another website, and /datos what both of them ask for.
// The page finds the audio next to itself, so it also works behind a proxy that adds HTTPS or a path.

const (
	pagePrefix = "/escuchar/"
	logoDir    = "radio-logo"
	logoMax    = 2 << 20
	songsKept  = 20
	pageColor  = "#b8ff3d"
)

//go:embed page.html
var pageHTML string

//go:embed page.js
var pageJS string

//go:embed page.css
var pageCSS string

var (
	pageTmpl = template.Must(template.New("page").Parse(pageHTML))
	colorRe  = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

// Page is a station's public page.
type Page struct {
	On bool `json:"on,omitempty"`
	// Color is the page's accent, "#rrggbb"; empty is pageColor.
	Color string `json:"color,omitempty"`
	// HideSongs leaves the list of the last songs out.
	HideSongs bool `json:"hideSongs,omitempty"`
	// Logo is the uploaded logo's version, empty when there is none.
	Logo string `json:"logo,omitempty"`
}

func cleanPage(p *Page) error {
	if p.Color = strings.ToLower(strings.TrimSpace(p.Color)); p.Color != "" && !colorRe.MatchString(p.Color) {
		return fmt.Errorf("%w: the page's color is like #b8ff3d", ErrInvalid)
	}
	return nil
}

// song is a title that was on the air, and when it started.
type song struct {
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

// noteSongLocked adds the title on the air to the last songs. The waiting audio and the station's own title are not
// songs, and one that comes back (what a booth shows between songs) keeps a single place.
func (m *mount) noteSongLocked() {
	if m.active == nil || m.active.hold || m.title == "" || m.title == m.defTitle || m.title == m.active.icy["name"] {
		return
	}
	if n := len(m.songs); n > 0 && m.songs[n-1].Title == m.title {
		return
	}
	kept := make([]song, 0, songsKept)
	for _, s := range m.songs {
		if s.Title != m.title {
			kept = append(kept, s)
		}
	}
	if len(kept) >= songsKept {
		kept = kept[len(kept)-songsKept+1:]
	}
	m.songs = append(kept, song{m.title, time.Now()})
}

// lastSongs are the songs before what is on the air, the newest first, without the titles that name the station (what
// booths show while nothing else plays: "Radio Uno en vivo").
func (m *mount) lastSongs(station string) []song {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []song{}
	for i := len(m.songs) - 1; i >= 0; i-- {
		if strings.Contains(strings.ToLower(m.songs[i].Title), strings.ToLower(station)) {
			continue
		}
		if m.active == nil || m.songs[i].Title != m.title {
			out = append(out, m.songs[i])
		}
	}
	return out
}

// pageStream is one of the qualities the page can play.
type pageStream struct {
	Path string `json:"path"`
	Type string `json:"type,omitempty"`
	Name string `json:"name,omitempty"`
}

// pageState is what the page shows and asks for every few seconds.
type pageState struct {
	Name    string       `json:"name"`
	OnAir   bool         `json:"onAir"`
	Title   string       `json:"title,omitempty"`
	Songs   []song       `json:"songs"`
	Streams []pageStream `json:"streams"`
	// HLS is the station's playlist, for the phones that follow it better; empty when it has none.
	HLS string `json:"hls,omitempty"`
}

func (m *Module) pageState(s Station) pageState {
	st := pageState{Name: s.Name, Songs: []song{}, Streams: []pageStream{}}
	_, mt, ok := m.lookup(s.ID)
	if !ok {
		return st
	}
	v := mt.view()
	st.OnAir = v.OnAir
	if v.OnAir && v.Title != s.Name {
		st.Title = v.Title
	}
	if !s.Page.HideSongs {
		st.Songs = mt.lastSongs(s.Name)
	}
	stream := func(path string, v liveView) {
		if v.OnAir {
			name := map[Format]string{FormatMP3: "MP3", FormatAAC: "AAC", FormatOgg: "Ogg"}[v.Format]
			if v.Kbps > 0 {
				name = strings.TrimSpace(fmt.Sprintf("%s %d kbps", name, v.Kbps))
			}
			st.Streams = append(st.Streams, pageStream{path, v.ContentType, name})
		}
	}
	stream(listenPath(s), v)
	if v.OnAir && m.hlsReady(s) {
		st.HLS = listenPath(s) + ".m3u8"
	}
	for _, o := range s.Outputs {
		if _, omt, ok := m.lookup(o.ID); ok && !o.Disabled {
			stream(outputPath(s, o), omt.view())
		}
	}
	return st
}

// pageStation is a station with its page on.
func (m *Module) pageStation(id string) (Station, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, s := m.stationLocked(id); s != nil && s.Page.On && !s.Disabled {
		return *s, true
	}
	return Station{}, false
}

// page answers what is under /escuchar/.
func (s *server) page(c net.Conn, req *http.Request, rest string) {
	id, view, _ := strings.Cut(rest, "/")
	st, ok := s.m.pageStation(id)
	if !ok {
		respond(c, http.StatusNotFound, "text/plain; charset=utf-8", nil, "Esta emisora no tiene página.\n")
		return
	}
	switch view {
	case "":
		if strings.HasSuffix(rest, "/") { // the page's own addresses are relative to the one without it
			respond(c, http.StatusMovedPermanently, "", http.Header{"Location": {"../" + id}}, "")
			return
		}
		s.pageHTML(c, req, st, false)
	case "mini":
		s.pageHTML(c, req, st, true)
	case "datos":
		b, _ := json.Marshal(s.m.pageState(st))
		respond(c, http.StatusOK, "application/json; charset=utf-8", http.Header{"Cache-Control": {"no-store"}}, string(b))
	case "logo":
		data := s.m.logo(id, st.Page.Logo)
		if data == nil {
			respond(c, http.StatusNotFound, "text/plain", nil, "no logo\n")
			return
		}
		respondBytes(c, http.StatusOK, http.DetectContentType(data),
			http.Header{"Cache-Control": {"public, max-age=86400"}, "X-Content-Type-Options": {"nosniff"}}, data)
	default:
		respond(c, http.StatusNotFound, "text/plain", nil, "not found\n")
	}
}

func (s *server) pageHTML(c net.Conn, req *http.Request, st Station, mini bool) {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	nonce := base64.RawURLEncoding.EncodeToString(b)
	color := firstOf(st.Page.Color, pageColor)
	d := struct {
		Station
		Mini           bool
		Theme, Nonce   string
		Color, Ink     template.CSS
		CSS            template.CSS
		JS             template.JS
		State          pageState
		Self           string // the page's address, for the previews of a link
		Logo, Site     string
		SiteName, Root string
		Initial        string
	}{Station: st, Mini: mini, Nonce: nonce, Color: template.CSS(color), Ink: template.CSS(inkOn(color)), CSS: template.CSS(pageCSS),
		JS: template.JS(pageJS), State: s.m.pageState(st), Self: s.baseURL(req) + pagePrefix + st.ID, Root: "../"}
	if mini {
		d.Root = "../../"
	}
	switch req.URL.Query().Get("tema") {
	case "claro":
		d.Theme = "light"
	case "oscuro":
		d.Theme = "dark"
	}
	if st.Page.Logo != "" {
		d.Logo = "escuchar/" + st.ID + "/logo?v=" + st.Page.Logo
	}
	for _, r := range st.Name {
		d.Initial = strings.ToUpper(string(r))
		break
	}
	if u, err := url.Parse(st.URL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		d.Site, d.SiteName = st.URL, strings.TrimPrefix(u.Host, "www.")
	}
	var out strings.Builder
	if err := pageTmpl.Execute(&out, d); err != nil {
		s.m.log.Error("station page", "station", st.ID, "err", err)
		respond(c, http.StatusInternalServerError, "text/plain", nil, "error\n")
		return
	}
	respond(c, http.StatusOK, "text/html; charset=utf-8", http.Header{
		"Content-Security-Policy": {"default-src 'none'; script-src 'nonce-" + nonce + "'; style-src 'nonce-" + nonce +
			"'; img-src 'self'; media-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'"},
		"X-Content-Type-Options": {"nosniff"},
		"Referrer-Policy":        {"strict-origin-when-cross-origin"},
	}, out.String())
}

// inkOn is the text color that reads best on a background, by its luminance.
func inkOn(color string) string {
	n, _ := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
	ch := func(shift uint) float64 { return math.Pow(float64(n>>shift&255)/255, 2.2) }
	if 0.2126*ch(16)+0.7152*ch(8)+0.0722*ch(0) > 0.22 { // white has a contrast of 3.9 there, enough for the icon
		return "#0b0c0f"
	}
	return "#ffffff"
}

// logo is a station's logo of that version; nil without one. It is kept in memory: whoever asks shares it.
func (m *Module) logo(id, version string) []byte {
	type kept struct {
		version string
		data    []byte
	}
	if version == "" {
		return nil
	}
	if k, ok := m.logos.Load(id); ok && k.(kept).version == version {
		return k.(kept).data
	}
	data, err := os.ReadFile(m.logoPath(id))
	if err != nil {
		return nil
	}
	m.logos.Store(id, kept{version, data})
	return data
}

func (m *Module) logoPath(id string) string { return filepath.Join(m.dir, logoDir, id) }

func (m *Module) pageRoutes(r module.Router, base string) {
	r.Mux.HandleFunc("PUT "+base+"/stations/{id}/logo", r.Operator(m.putLogo))
	r.Mux.HandleFunc("DELETE "+base+"/stations/{id}/logo", r.Operator(m.deleteLogo))
}

// putLogo takes the logo as {"data": "<base64>"}: PNG, JPEG or WebP. SVG is left out, it can carry scripts.
func (m *Module) putLogo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if !httpx.DecodeBodyMax(w, r, &body, logoMax/3*4+4096) {
		return
	}
	data, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil || len(data) > logoMax {
		fail(w, fmt.Errorf("%w: the logo is base64, up to %d MiB", ErrInvalid, logoMax>>20))
		return
	}
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/webp":
	default:
		fail(w, fmt.Errorf("%w: the logo is a PNG, JPEG or WebP picture", ErrInvalid))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	p := m.logoPath(s.ID)
	if err := writeNew(p, data, 0o644); err != nil {
		fail(w, err)
		return
	}
	sum := sha256.Sum256(data)
	m.st.Stations[i].Page.Logo = hex.EncodeToString(sum[:6])
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"logo": m.st.Stations[i].Page.Logo})
}

func (m *Module) deleteLogo(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		fail(w, ErrNotFound)
		return
	}
	m.st.Stations[i].Page.Logo = ""
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	_ = os.Remove(m.logoPath(s.ID))
	w.WriteHeader(http.StatusNoContent)
}
