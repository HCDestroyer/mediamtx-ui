package iptv

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// The EIT of a channel tells only what it shows now and next. For the days ahead Nodo imports XMLTV guides (the
// operator's EPG provider, or one it builds): it keeps a week of the channels it carries and serves it to the Xtream
// players (xmltv.php, get_short_epg) and to its own apps (/nodo/v1/guia/{key}). The EIT still wins for now and next,
// it follows the broadcast as it happens.

const (
	epgTable = `CREATE TABLE epg_programmes (
	channel TEXT NOT NULL,
	start INTEGER NOT NULL,
	stop INTEGER NOT NULL,
	title TEXT NOT NULL,
	descr TEXT NOT NULL DEFAULT '',
	lang TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (channel, start)
);`
	epgEvery     = 6 * time.Hour
	epgAhead     = 8 * 24 * time.Hour // what is kept ahead
	epgBehind    = 3 * time.Hour      // and behind, for what started a while ago
	epgMaxBytes  = 512 << 20          // of one source, uncompressed
	maxSources   = 5
	epgStateFile = "guide-state.json"
)

// GuideState is how the last import went, for the panel.
type GuideState struct {
	Fetched    int64         `json:"fetched,omitempty"`
	Programmes int           `json:"programmes"`
	Channels   int           `json:"channels"`  // channels of Nodo with a guide
	Signal     int           `json:"signal"`    // channels with no imported guide that take their signal's (EIT schedule)
	Unmatched  []string      `json:"unmatched"` // channels of Nodo without any guide (names), up to 30
	Sources    []GuideSource `json:"sources"`
	Running    bool          `json:"running,omitempty"`
}

// GuideSource is one XMLTV address and how its last download went.
type GuideSource struct {
	URL        string `json:"url"`
	Programmes int    `json:"programmes"`
	// Channels is how many of Nodo's channels take their guide from this source: the first source (the base) gives
	// every channel it has, each one after it only the channels the ones before do not have.
	Channels int    `json:"channels"`
	Error    string `json:"error,omitempty"`
}

type epgRow struct {
	channel, title, descr, lang string
	start, stop                 int64
}

// guideKey normalizes a channel name for matching a guide's display names: lower case, no accents, no spaces or
// signs, and without the usual quality tags.
func guideKey(s string) string {
	s = strings.ToLower(norm.NFD.String(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) && r < unicode.MaxASCII || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	k := b.String()
	for _, tag := range []string{"fhd", "uhd", "hd", "sd", "4k"} {
		if len(k) > len(tag)+2 && strings.HasSuffix(k, tag) {
			k = strings.TrimSuffix(k, tag)
			break
		}
	}
	return k
}

// parseXMLTVTime reads "20261218203000 -0600" (the offset may be missing: UTC).
func parseXMLTVTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"20060102150405 -0700", "20060102150405 Z0700", "20060102150405", "200601021504 -0700", "200601021504"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// readXMLTV reads one XMLTV document and returns the programmes of the channels it can match: by the channel's guide
// id (epgId) first, then by its name. Only the window around now is kept.
func readXMLTV(r io.Reader, byID, byName map[string]string, now time.Time) ([]epgRow, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // UTF-8 or close enough
	ids := map[string]string{}                                                             // guide channel id → service id
	from, to := now.Add(-epgBehind).Unix(), now.Add(epgAhead).Unix()
	var out []epgRow
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			if len(out) > 0 {
				return out, nil // a cut file still gives what it had
			}
			return nil, fmt.Errorf("not XMLTV: %v", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "channel":
			var c struct {
				ID    string   `xml:"id,attr"`
				Names []string `xml:"display-name"`
			}
			if dec.DecodeElement(&c, &se) != nil {
				continue
			}
			if sid, ok := byID[strings.ToLower(c.ID)]; ok {
				ids[c.ID] = sid
				continue
			}
			for _, n := range append([]string{c.ID}, c.Names...) {
				if sid, ok := byName[guideKey(n)]; ok {
					ids[c.ID] = sid
					break
				}
			}
		case "programme":
			var p struct {
				Start   string `xml:"start,attr"`
				Stop    string `xml:"stop,attr"`
				Channel string `xml:"channel,attr"`
				Titles  []struct {
					Lang string `xml:"lang,attr"`
					Text string `xml:",chardata"`
				} `xml:"title"`
				Descs []struct {
					Text string `xml:",chardata"`
				} `xml:"desc"`
			}
			sid, known := ids[attr(se, "channel")]
			if !known {
				if sid, known = byID[strings.ToLower(attr(se, "channel"))]; !known {
					_ = dec.Skip()
					continue
				}
			}
			if dec.DecodeElement(&p, &se) != nil || len(p.Titles) == 0 {
				continue
			}
			start, ok1 := parseXMLTVTime(p.Start)
			stop, ok2 := parseXMLTVTime(p.Stop)
			if !ok1 {
				continue
			}
			if !ok2 || !stop.After(start) {
				stop = start.Add(30 * time.Minute)
			}
			if stop.Unix() < from || start.Unix() > to {
				continue
			}
			row := epgRow{channel: sid, start: start.Unix(), stop: stop.Unix(), title: clean(p.Titles[0].Text, 200), lang: clean(p.Titles[0].Lang, 8)}
			if len(p.Descs) > 0 {
				row.descr = clean(p.Descs[0].Text, 1000)
			}
			if row.title != "" {
				out = append(out, row)
			}
		}
	}
}

func attr(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// ReplaceGuide stores a new week of programmes in one go; the old ones go.
func (s *Store) ReplaceGuide(rows []epgRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM epg_programmes`); err != nil {
		return err
	}
	st, err := tx.Prepare(`INSERT OR REPLACE INTO epg_programmes(channel, start, stop, title, descr, lang) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.Exec(r.channel, r.start, r.stop, r.title, r.descr, r.lang); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Schedule is a channel's programmes that end after from and start before to, in order.
func (s *Store) Schedule(channel string, from, to time.Time) ([]module.Programme, error) {
	rows, err := s.db.Query(`SELECT start, stop, title, descr, lang FROM epg_programmes WHERE channel = ? AND stop > ? AND start < ? ORDER BY start`,
		channel, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []module.Programme
	for rows.Next() {
		var start, stop int64
		var p module.Programme
		if err := rows.Scan(&start, &stop, &p.Title, &p.Description, &p.Lang); err != nil {
			return nil, err
		}
		p.Start, p.Duration = time.Unix(start, 0), time.Duration(stop-start)*time.Second
		out = append(out, p)
	}
	return out, rows.Err()
}

// guideChannels counts the channels with programmes ahead.
func (s *Store) guideChannels(now time.Time) map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query(`SELECT DISTINCT channel FROM epg_programmes WHERE stop > ?`, now.Unix())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			out[c] = true
		}
	}
	return out
}

// guide is the module's guide importer: one run at a time, woken by the clock, a change of sources or the panel.
type guide struct {
	run   sync.Mutex // one import at a time
	mu    sync.Mutex
	state GuideState
	kick  chan struct{}
}

func (m *Module) guideState() GuideState {
	m.epg.mu.Lock()
	defer m.epg.mu.Unlock()
	st := m.epg.state
	st.Sources = append([]GuideSource{}, st.Sources...) // never null: the panel lists them
	st.Unmatched = append([]string{}, st.Unmatched...)
	return st
}

func (m *Module) loadGuideState() {
	b, err := os.ReadFile(filepath.Join(m.dir, epgStateFile))
	if err == nil {
		_ = json.Unmarshal(b, &m.epg.state)
	}
}

// kickGuide asks for an import now.
func (m *Module) kickGuide() {
	select {
	case m.epg.kick <- struct{}{}:
	default:
	}
}

// runGuide imports the guides every few hours, and when kicked.
func (m *Module) runGuide(ctx context.Context) {
	m.loadGuideState()
	wait := time.Minute // let the channels come up first
	if st := m.guideState(); st.Fetched > 0 {
		if left := time.Until(time.Unix(st.Fetched, 0).Add(epgEvery)); left > wait {
			wait = left
		}
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.epg.kick:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
		}
		m.importGuide(ctx)
		t.Reset(epgEvery)
	}
}

// importGuide downloads every source and keeps what matches the channels; when all of them fail the guide stays.
func (m *Module) importGuide(ctx context.Context) {
	m.epg.run.Lock()
	defer m.epg.run.Unlock()
	sources := m.config().GuideSources
	m.epg.mu.Lock()
	m.epg.state.Running = true
	m.epg.mu.Unlock()
	defer func() {
		m.epg.mu.Lock()
		m.epg.state.Running = false
		m.epg.mu.Unlock()
	}()
	byID, byName, names := map[string]string{}, map[string]string{}, map[string]string{}
	if m.streams != nil {
		chans := m.streams.Channels()
		ids := make([]string, len(chans))
		for i, c := range chans {
			ids[i] = c.ID
		}
		metas, err := m.store.ChannelMetas(ids)
		if err != nil {
			m.log.Warn("guide import skipped", "err", err)
			return
		}
		for _, c := range chans {
			if c.Hidden {
				continue
			}
			names[c.ID] = c.Name
			if e := metas[c.ID].EPGID; e != "" {
				byID[strings.ToLower(e)] = c.ID
			}
			byName[guideKey(c.Name)] = c.ID
			byName[guideKey(c.ID)] = c.ID
		}
	}
	now := time.Now()
	var rows []epgRow
	state := GuideState{Fetched: now.Unix(), Sources: []GuideSource{}}
	ok := false
	taken := map[string]bool{} // channels a source before this one already gave
	for _, u := range sources {
		src := GuideSource{URL: u}
		got, err := fetchXMLTV(ctx, u, byID, byName, now)
		if err != nil {
			src.Error = err.Error()
		} else {
			ok = true
			src.Programmes = len(got)
			mine := map[string]bool{}
			for _, r := range got {
				if !taken[r.channel] {
					rows = append(rows, r)
					mine[r.channel] = true
				}
			}
			for c := range mine {
				taken[c] = true
			}
			src.Channels = len(mine)
		}
		state.Sources = append(state.Sources, src)
	}
	if ok || len(sources) == 0 {
		if err := m.store.ReplaceGuide(rows); err != nil {
			m.log.Warn("guide not stored", "err", err)
		}
	}
	have := m.store.guideChannels(now)
	state.Channels, state.Programmes, state.Unmatched = len(have), 0, []string{}
	if ok {
		state.Programmes = len(rows)
	}
	for id, n := range names {
		if !have[id] && len(state.Unmatched) < 30 {
			state.Unmatched = append(state.Unmatched, n)
		}
	}
	m.epg.mu.Lock()
	m.epg.state = state
	m.epg.mu.Unlock()
	if b, err := json.Marshal(state); err == nil {
		_ = os.WriteFile(filepath.Join(m.dir, epgStateFile), b, 0o640)
	}
	m.log.Info("guide imported", "sources", len(sources), "programmes", state.Programmes, "channels", state.Channels)
}

var epgClient = &http.Client{Timeout: 3 * time.Minute}

// fetchXMLTV downloads one guide, gzip or plain, and reads it.
func fetchXMLTV(ctx context.Context, u string, byID, byName map[string]string, now time.Time) ([]epgRow, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Nodo")
	resp, err := epgClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("no se pudo descargar: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("el servidor respondió %d", resp.StatusCode)
	}
	br := bufio.NewReader(io.LimitReader(resp.Body, epgMaxBytes))
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("gzip dañado: %v", err)
		}
		defer gz.Close()
		r = io.LimitReader(gz, epgMaxBytes)
	}
	rows, err := readXMLTV(r, byID, byName, now)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("ningún canal de la guía coincide con los de Nodo (revise el «ID de guía» de los canales)")
	}
	return rows, nil
}

// cleanSources checks the guide addresses.
func cleanSources(in []string) ([]string, error) {
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
			return nil, fmt.Errorf("%w: a guide address starts with http:// or https://", ErrInvalid)
		}
		if len(s) > 500 {
			return nil, fmt.Errorf("%w: the guide address is too long", ErrInvalid)
		}
		out = append(out, s)
	}
	if len(out) > maxSources {
		return nil, fmt.Errorf("%w: up to %d guide addresses", ErrInvalid, maxSources)
	}
	return out, nil
}

// getGuide answers GET /api/v1/iptv/guide: how the last import went.
func (m *Module) getGuide(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, m.guideView())
}

// guideView is the state of the last import with the channels counted now: those with the imported guide, those
// that take their signal's days ahead instead, and those with neither.
func (m *Module) guideView() GuideState {
	st := m.guideState()
	if m.streams == nil {
		return st
	}
	src, _ := m.streams.(module.ScheduleSource)
	have := m.store.guideChannels(time.Now())
	st.Channels, st.Signal, st.Unmatched = 0, 0, []string{}
	for _, c := range m.streams.Channels() {
		switch {
		case c.Hidden:
		case have[c.ID]:
			st.Channels++
		case src != nil && len(src.Schedule(c.ID)) > 0:
			st.Signal++
		case len(st.Unmatched) < 30:
			st.Unmatched = append(st.Unmatched, c.Name)
		}
	}
	return st
}

// refreshGuide answers POST /api/v1/iptv/guide/refresh: import now.
func (m *Module) refreshGuide(w http.ResponseWriter, _ *http.Request) {
	m.kickGuide()
	w.WriteHeader(http.StatusAccepted)
}
