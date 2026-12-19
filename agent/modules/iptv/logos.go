package iptv

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"nodo/agent/internal/httpx"
)

// The logo gallery keeps the channels' pictures on this Nodo: uploaded by hand, or brought once from an outside
// gallery. A TV on a closed network then never depends on a host on the Internet, and a logo's address is the hash
// of its bytes, so it is cached for good and a new picture is a new address.

const logosTable = `CREATE TABLE logos (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	mime TEXT NOT NULL,
	hash TEXT NOT NULL UNIQUE,
	data BLOB NOT NULL,
	created INTEGER NOT NULL
);`

// maxLogo is the largest logo: a channel logo is small, and every TV loads all of them.
const maxLogo = 512 << 10

// logoPrefix is where a logo is served, on the subscribers' listener and, for the panel, on the agent's.
const logoPrefix = deviceAPI + "/logos/"

// Logo is a picture of the gallery as the panel sees it.
type Logo struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Mime    string `json:"mime"`
	Hash    string `json:"hash"`
	Size    int    `json:"size"`
	Path    string `json:"path"` // what goes in a channel's logo: /nodo/v1/logos/{hash}
	Created int64  `json:"created"`
	Used    int    `json:"used"` // channels that show it
}

func logoPath(hash string) string { return logoPrefix + hash }

// isGalleryLogo reports whether a channel's logo points into the gallery.
func isGalleryLogo(logo string) bool {
	h := strings.TrimPrefix(logo, logoPrefix)
	return h != logo && validHash(h)
}

func validHash(h string) bool { return len(h) == 32 && strings.Trim(h, "0123456789abcdef") == "" }

// AddLogo stores a picture under a name (the file name without its extension is fine). The same bytes twice keep
// one copy; the newer name wins.
func (s *Store) AddLogo(name string, data []byte) (Logo, error) {
	if len(data) == 0 || len(data) > maxLogo {
		return Logo{}, fmt.Errorf("%w: a logo is up to %d KB", ErrInvalid, maxLogo>>10)
	}
	mime := http.DetectContentType(data)
	if !messageImageTypes[mime] {
		return Logo{}, fmt.Errorf("%w: a logo is a PNG, JPEG or WebP", ErrInvalid)
	}
	name = logoName(name)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:16])
	_, err := s.exec(`INSERT INTO logos(name, mime, hash, data, created) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET name = excluded.name`, name, mime, hash, data, s.now().Unix())
	if err != nil {
		return Logo{}, err
	}
	return s.logoByHash(hash)
}

// logoName keeps a readable name: no folders, no extension, at most 80 characters.
func logoName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if ext := path.Ext(name); ext != "" && len(ext) <= 5 {
		name = strings.TrimSuffix(name, ext)
	}
	name = clean(name, 80)
	if name == "" || name == "." || name == "/" {
		name = "logo"
	}
	return name
}

func (s *Store) logoByHash(hash string) (Logo, error) {
	list, err := s.Logos()
	if err != nil {
		return Logo{}, err
	}
	for _, l := range list {
		if l.Hash == hash {
			return l, nil
		}
	}
	return Logo{}, ErrNotFound
}

// Logos lists the gallery by name, with how many channels show each one.
func (s *Store) Logos() ([]Logo, error) {
	rows, err := s.db.Query(`SELECT l.id, l.name, l.mime, l.hash, length(l.data), l.created,
		(SELECT COUNT(*) FROM channels c WHERE c.logo = ? || l.hash) FROM logos l ORDER BY l.name COLLATE NOCASE, l.id`, logoPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Logo{}
	for rows.Next() {
		var l Logo
		if err := rows.Scan(&l.ID, &l.Name, &l.Mime, &l.Hash, &l.Size, &l.Created, &l.Used); err != nil {
			return nil, err
		}
		l.Path = logoPath(l.Hash)
		out = append(out, l)
	}
	return out, rows.Err()
}

// RenameLogo changes the name a logo is matched by.
func (s *Store) RenameLogo(id int64, name string) error {
	res, err := s.exec(`UPDATE logos SET name = ? WHERE id = ?`, logoName(name), id)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			err = ErrNotFound
		}
	}
	return err
}

// DeleteLogo removes a logo; the channels that showed it go back to no logo.
func (s *Store) DeleteLogo(id int64) error {
	var hash string
	if err := s.db.QueryRow(`SELECT hash FROM logos WHERE id = ?`, id).Scan(&hash); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE channels SET logo = '' WHERE logo = ?`, logoPath(hash)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM logos WHERE id = ?`, id); err != nil {
		return err
	}
	return s.commit(tx)
}

func (s *Store) logoData(hash string) (mime string, data []byte, err error) {
	err = s.db.QueryRow(`SELECT mime, data FROM logos WHERE hash = ?`, hash).Scan(&mime, &data)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return mime, data, err
}

// logoKey turns a channel or file name into what matching compares: lowercase letters and digits, no accents, and
// without the quality words a logo file rarely has ("HD", "FHD", "4K").
func logoKey(name string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	plain, _, _ := transform.String(t, strings.ToLower(name))
	words := strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	keep := words[:0]
	for _, w := range words {
		switch w {
		case "hd", "fhd", "uhd", "sd", "4k", "tv", "canal", "channel", "logo":
			continue
		}
		keep = append(keep, w)
	}
	if len(keep) == 0 {
		keep = words
	}
	return strings.Join(keep, "")
}

// logoSlug is a channel name as an outside gallery usually names its files: "Canal 13 HD" -> "canal-13-hd".
func logoSlug(name, sep string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	plain, _, _ := transform.String(t, strings.ToLower(name))
	return strings.Join(strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), sep)
}

// LogoMatch is one channel the automatic assignment would change (or changed).
type LogoMatch struct {
	ServiceID string `json:"serviceId"`
	Channel   string `json:"channel"`
	Logo      string `json:"logo"`             // the gallery path it gets
	LogoName  string `json:"logoName"`         // the gallery name it matched
	Source    string `json:"source,omitempty"` // the outside address it was brought from
	// Score is how alike the channel and logo names are, in percent, when they matched by a similar name.
	Score int `json:"score,omitempty"`
}

// AutoLogoReport says what the automatic assignment found.
type AutoLogoReport struct {
	DryRun   bool        `json:"dryRun"`
	Matched  []LogoMatch `json:"matched"`
	Missing  []string    `json:"missing"`  // channels still without a logo
	Kept     int         `json:"kept"`     // channels that already had one and were left alone
	Imported int         `json:"imported"` // logos brought from the outside gallery
}

// autoLogos gives each channel the gallery logo whose name matches its own; with a template it first tries the
// outside gallery for the channels the local one cannot serve, bringing each picture into the gallery. Channels
// that already have a logo are left alone unless overwrite. A channel whose name is only like a logo's gets it when
// no other channel has that logo. The channels in exclude are left as they are (the operator said no to their match).
func (m *Module) autoLogos(ctx context.Context, template string, overwrite, dryRun bool, exclude []string) (AutoLogoReport, error) {
	rep := AutoLogoReport{DryRun: dryRun, Matched: []LogoMatch{}, Missing: []string{}}
	if m.streams == nil {
		return rep, nil
	}
	chans := m.streams.Channels()
	ids := make([]string, len(chans))
	for i, c := range chans {
		ids[i] = c.ID
	}
	metas, err := m.store.ChannelMetas(ids)
	if err != nil {
		return rep, err
	}
	gallery, err := m.store.Logos()
	if err != nil {
		return rep, err
	}
	byKey := map[string]Logo{}
	for _, l := range gallery {
		if k := logoKey(l.Name); k != "" {
			if _, taken := byKey[k]; !taken {
				byKey[k] = l
			}
		}
	}
	skip := map[string]bool{}
	for _, id := range exclude {
		skip[id] = true
	}
	used := map[string]bool{} // gallery paths some channel keeps
	for _, c := range chans {
		if meta := metas[c.ID]; meta.Logo != "" && (!overwrite || skip[c.ID]) {
			used[meta.Logo] = true
		}
	}
	var outside, left []logoWant
	for _, c := range chans {
		meta := metas[c.ID]
		if skip[c.ID] {
			continue
		}
		if meta.Logo != "" && !overwrite {
			rep.Kept++
			continue
		}
		if l, ok := byKey[logoKey(c.Name)]; ok {
			used[l.Path] = true
			if meta.Logo != l.Path {
				rep.Matched = append(rep.Matched, LogoMatch{ServiceID: c.ID, Channel: c.Name, Logo: l.Path, LogoName: l.Name})
			}
			continue
		}
		left = append(left, logoWant{c.ID, c.Name})
	}
	// Names only alike: each free logo to the channel most like it.
	free := map[string]string{}
	byPath := map[string]Logo{}
	for _, l := range gallery {
		if !used[l.Path] {
			free[l.Path] = l.Name
			byPath[l.Path] = l
		}
	}
	names := make([]string, len(left))
	for i, w := range left {
		names[i] = w.name
	}
	similar := map[int]similarPick{}
	for _, p := range matchSimilar(names, free) {
		similar[p.stream] = p
	}
	for i, w := range left {
		if p, ok := similar[i]; ok {
			l := byPath[p.service]
			if metas[w.id].Logo != l.Path {
				rep.Matched = append(rep.Matched, LogoMatch{ServiceID: w.id, Channel: w.name, Logo: l.Path, LogoName: l.Name, Score: int(p.score*100 + 0.5)})
			}
			continue
		}
		if template != "" {
			outside = append(outside, w)
			continue
		}
		rep.Missing = append(rep.Missing, w.name)
	}
	if len(outside) > 0 {
		found := fetchOutsideLogos(ctx, template, outside)
		for _, w := range outside {
			got, ok := found[w.id]
			if !ok {
				rep.Missing = append(rep.Missing, w.name)
				continue
			}
			match := LogoMatch{ServiceID: w.id, Channel: w.name, LogoName: w.name, Source: got.url}
			if !dryRun {
				l, err := m.store.AddLogo(w.name, got.data)
				if err != nil {
					rep.Missing = append(rep.Missing, w.name)
					continue
				}
				match.Logo = l.Path
				rep.Imported++
			}
			rep.Matched = append(rep.Matched, match)
		}
	}
	if dryRun {
		return rep, nil
	}
	for _, mt := range rep.Matched {
		meta := metas[mt.ServiceID]
		meta.ServiceID = mt.ServiceID
		meta.Logo = mt.Logo
		if _, err := m.store.SetChannelMeta(meta); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

type logoWant struct{ id, name string }

type outsideLogo struct {
	url  string
	data []byte
}

// logoTemplateURL fills a gallery address: {slug} "canal-13", {slug_} "canal_13", {key} "canal13", {name} as is.
func logoTemplateURL(template, name string) string {
	r := strings.NewReplacer(
		"{slug}", url.PathEscape(logoSlug(name, "-")),
		"{slug_}", url.PathEscape(logoSlug(name, "_")),
		"{key}", url.PathEscape(logoKey(name)),
		"{name}", url.PathEscape(name),
	)
	return r.Replace(template)
}

// validLogoTemplate checks an outside gallery address: http(s) with at least one placeholder.
func validLogoTemplate(t string) error {
	u, err := url.Parse(strings.NewReplacer("{slug}", "x", "{slug_}", "x", "{key}", "x", "{name}", "x").Replace(t))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: the gallery address must be http(s)", ErrInvalid)
	}
	if !strings.Contains(t, "{slug}") && !strings.Contains(t, "{slug_}") && !strings.Contains(t, "{key}") && !strings.Contains(t, "{name}") {
		return fmt.Errorf("%w: the gallery address needs {slug}, {slug_}, {key} or {name}", ErrInvalid)
	}
	return nil
}

var logoClient = &http.Client{Timeout: 8 * time.Second}

// fetchOutsideLogos asks the outside gallery for each channel, four at a time, and keeps the answers that are a
// picture the gallery would take.
func fetchOutsideLogos(ctx context.Context, template string, list []logoWant) map[string]outsideLogo {
	found := map[string]outsideLogo{}
	var mu sync.Mutex
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, w := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			u := logoTemplateURL(template, w.name)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return
			}
			resp, err := logoClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			data, err := io.ReadAll(io.LimitReader(resp.Body, maxLogo+1))
			if err != nil || len(data) == 0 || len(data) > maxLogo || !messageImageTypes[http.DetectContentType(data)] {
				return
			}
			mu.Lock()
			found[w.id] = outsideLogo{url: u, data: data}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return found
}

// ---- HTTP ----

func (m *Module) listLogos(w http.ResponseWriter, _ *http.Request) {
	v, err := m.store.Logos()
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// postLogos takes POST /api/v1/iptv/logos with {"files": [{"name", "data": base64 or data: URL}]}: one or many.
func (m *Module) postLogos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files []struct {
			Name string `json:"name"`
			Data string `json:"data"`
		} `json:"files"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 40*(maxLogo*4/3+1024)) {
		return
	}
	if len(in.Files) == 0 || len(in.Files) > 40 {
		fail(w, fmt.Errorf("%w: send 1 to 40 logos at a time", ErrInvalid))
		return
	}
	type result struct {
		Name  string `json:"name"`
		Logo  *Logo  `json:"logo,omitempty"`
		Error string `json:"error,omitempty"`
	}
	out := make([]result, 0, len(in.Files))
	for _, f := range in.Files {
		b64 := f.Data
		if i := strings.Index(b64, ";base64,"); strings.HasPrefix(b64, "data:") && i > 0 {
			b64 = b64[i+len(";base64,"):]
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			out = append(out, result{Name: f.Name, Error: "not base64"})
			continue
		}
		l, err := m.store.AddLogo(f.Name, data)
		if err != nil {
			out = append(out, result{Name: f.Name, Error: err.Error()})
			continue
		}
		out = append(out, result{Name: f.Name, Logo: &l})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (m *Module) putLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	if err := m.store.RenameLogo(id, in.Name); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) deleteLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := m.store.DeleteLogo(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// postAutoLogos takes POST /api/v1/iptv/logos/auto with {"template", "overwrite", "dryRun"}.
func (m *Module) postAutoLogos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template  string   `json:"template"`
		Overwrite bool     `json:"overwrite"`
		DryRun    bool     `json:"dryRun"`
		Exclude   []string `json:"exclude"` // channels whose match the operator turned down
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<18) {
		return
	}
	in.Template = strings.TrimSpace(in.Template)
	if in.Template != "" {
		if err := validLogoTemplate(in.Template); err != nil {
			fail(w, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	rep, err := m.autoLogos(ctx, in.Template, in.Overwrite, in.DryRun, in.Exclude)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}

// serveLogo answers GET /nodo/v1/logos/{hash}: open to anyone (an <img> sends no token), cached for good.
func (m *Module) serveLogo(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	if !validHash(hash) {
		http.NotFound(w, r)
		return
	}
	mime, data, err := m.store.logoData(hash)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("bn") == "1" { // the black-and-white copy (logos_mono.go), whatever the option says now
		if grey, err := m.monoLogo(hash, data); err == nil {
			mime, data = "image/png", grey
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// logoURL is a channel's logo as a player needs it: a gallery logo becomes an absolute address on the server the
// player asked (its black-and-white copy when mono is on); an outside address goes as it is.
func logoURL(r *http.Request, logo string, mono bool) string {
	logo = galleryLogoURL(logo, mono)
	if !strings.HasPrefix(logo, "/") {
		return logo
	}
	return publicOrigin(r) + logo
}
