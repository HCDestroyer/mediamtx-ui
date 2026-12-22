package iptv

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"nodo/agent/internal/httpx"
)

// Migration of lines from another panel. Two sources are understood:
//
//   - a mysqldump of an Xtream-style panel: the tables of lines ("lines" or "users"), bouquets, live categories
//     ("streams_categories" or "stream_categories") and streams. Only the data format is read; nothing of those
//     projects is used.
//   - a CSV of lines: username,password,exp_date,max_connections,bouquets,enabled,notes (bouquets separated by ;).
//
// Users, passwords, expiry, connections and bouquets are kept, and so are the stream ids and category ids of the
// channels that match a service, so the players already set up keep their lists and favourites. The resellers that
// own lines in the dump become Nodo resellers with their credits, and their lines keep them as owner; their panel
// accounts are not migrated (the operator makes them, role «Revendedor», with the same user).

// ImportRequest is the body of POST /api/v1/iptv/import.
type ImportRequest struct {
	Format string `json:"format"` // "sql", "csv" or "" (guessed)
	Data   string `json:"data"`
	// Map says which service each old stream id is, for the ones the names do not match; "-" leaves it out.
	Map    map[string]string `json:"map,omitempty"`
	DryRun bool              `json:"dryRun"`
}

// ImportReport says what an import did (or would do, on a dry run).
type ImportReport struct {
	DryRun          bool              `json:"dryRun"`
	Categories      int               `json:"categories"`
	Bouquets        int               `json:"bouquets"`
	ChannelsMatched int               `json:"channelsMatched"`
	Lines           int               `json:"lines"`
	LinesSkipped    int               `json:"linesSkipped"`
	Unmatched       []UnmatchedStream `json:"unmatched"` // old live streams with no service yet
	Matches         map[string]string `json:"matches"`   // old stream id → service id
	// Review is every old live stream not matched exactly (by guide id or name): the ones matched by a similar
	// name or by hand, for the operator to check, and the ones left without a service.
	Review []ReviewStream `json:"review"`
	// Resellers are the panel users of the dump that own lines, with the credits they had.
	Resellers []ImportReseller `json:"resellers"`
	Errors    []string         `json:"errors"`
}

// ImportReseller is a reseller of the old panel.
type ImportReseller struct {
	Username string `json:"username"`
	Credits  int64  `json:"credits"`
	Lines    int    `json:"lines"`
	// Exists: Nodo has a reseller with that user already; its credits are not added again.
	Exists bool `json:"exists,omitempty"`
}

// ReviewStream is an old live stream to check before migrating.
type ReviewStream struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Service string `json:"service,omitempty"` // the service it goes to; empty: left out
	// Why is "similar" (a name like it, Score in percent), "manual" (chosen by hand) or "" (no service).
	Why   string `json:"why,omitempty"`
	Score int    `json:"score,omitempty"`
}

// UnmatchedStream is an old live stream the import could not place.
type UnmatchedStream struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type oldLine struct {
	user, pass string
	expires    int64
	screens    int
	bouquets   []int64
	enabled    bool
	note       string
	owner      string // the reseller's user, empty for the operator's
}

type oldStream struct {
	id, name, icon, epg string
	category            int64
}

type oldData struct {
	warnings   []string // what the import could not read, for the report
	categories []Category
	bouquets   []Bouquet // Channels holds old stream ids until mapped
	streams    []oldStream
	lines      []oldLine
	resellers  map[string]int64 // user → credits
}

func (m *Module) importLines(w http.ResponseWriter, r *http.Request) {
	var req ImportRequest
	if !httpx.DecodeBodyMax(w, r, &req, 256<<20) {
		return
	}
	rep, err := m.Import(req)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rep)
}

// Import migrates lines; on a dry run nothing is written.
func (m *Module) Import(req ImportRequest) (ImportReport, error) {
	format := req.Format
	if format == "" {
		format = guessFormat(req.Data)
	}
	var data oldData
	var err error
	switch format {
	case "sql":
		data, err = parseDump(req.Data)
	case "csv":
		data, err = parseLinesCSV(req.Data)
	default:
		return ImportReport{}, fmt.Errorf("%w: format must be sql or csv", ErrInvalid)
	}
	if err != nil {
		return ImportReport{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return m.apply(data, req.Map, req.DryRun)
}

func guessFormat(s string) string {
	head := strings.ToUpper(s[:min(len(s), 4096)])
	if strings.Contains(head, "INSERT INTO") || strings.Contains(head, "CREATE TABLE") || strings.HasPrefix(strings.TrimSpace(head), "--") {
		return "sql"
	}
	return "csv"
}

// normName folds a channel name for matching: lower case, no accents, letters and digits only, and without the
// quality tags panels add ("HD", "FHD", "SD", "4K").
func normName(s string) string {
	s = norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	var words []string
	for _, f := range strings.Fields(b.String()) {
		switch f {
		case "hd", "fhd", "sd", "uhd", "4k", "hevc", "h264", "h265":
			continue
		}
		words = append(words, f)
	}
	return strings.Join(words, "")
}

func (m *Module) apply(d oldData, manual map[string]string, dry bool) (ImportReport, error) {
	rep := ImportReport{DryRun: dry, Matches: map[string]string{}, Unmatched: []UnmatchedStream{}, Review: []ReviewStream{}, Resellers: []ImportReseller{}, Errors: []string{}}
	// Match old live streams to services: the manual map first, then the guide id, then the name.
	byName, byID, names := map[string]string{}, map[string]bool{}, map[string]string{}
	if m.streams != nil {
		for _, c := range m.streams.Channels() {
			byID[c.ID] = true
			names[c.ID] = c.Name
			if k := normName(c.Name); k != "" {
				if _, dup := byName[k]; !dup {
					byName[k] = c.ID
				}
			}
		}
	}
	used := map[string]bool{}
	review := map[string]*ReviewStream{}
	var left []int // streams with no service yet, for the similar names
	for i, s := range d.streams {
		svc, why := "", ""
		if v := manual[s.id]; v == "-" {
			review[s.id] = &ReviewStream{ID: s.id, Name: s.name, Why: "manual"}
			continue
		} else if v != "" && byID[v] {
			svc, why = v, "manual"
		} else if s.epg != "" && byID[s.epg] {
			svc = s.epg
		} else if v, ok := byName[normName(s.name)]; ok {
			svc = v
		}
		if svc == "" || used[svc] {
			left = append(left, i)
			continue
		}
		used[svc] = true
		rep.Matches[s.id] = svc
		if why != "" {
			review[s.id] = &ReviewStream{ID: s.id, Name: s.name, Service: svc, Why: why}
		}
	}
	free := map[string]string{}
	for id, name := range names {
		if !used[id] {
			free[id] = name
		}
	}
	leftNames := make([]string, len(left))
	for j, i := range left {
		leftNames[j] = d.streams[i].name
	}
	similar := map[int]similarPick{}
	for _, p := range matchSimilar(leftNames, free) {
		similar[left[p.stream]] = p
	}
	for _, i := range left {
		s := d.streams[i]
		if p, ok := similar[i]; ok {
			rep.Matches[s.id] = p.service
			review[s.id] = &ReviewStream{ID: s.id, Name: s.name, Service: p.service, Why: "similar", Score: int(p.score*100 + 0.5)}
			continue
		}
		rep.Unmatched = append(rep.Unmatched, UnmatchedStream{ID: s.id, Name: s.name})
		review[s.id] = &ReviewStream{ID: s.id, Name: s.name}
	}
	rep.Review = []ReviewStream{}
	for _, s := range d.streams {
		if r := review[s.id]; r != nil {
			rep.Review = append(rep.Review, *r)
		}
	}
	rep.ChannelsMatched = len(rep.Matches)
	rep.Errors = append(rep.Errors, d.warnings...)
	rep.Categories = len(d.categories)
	rep.Bouquets = len(d.bouquets)

	owned := map[string]int{}
	for _, l := range d.lines {
		if l.owner != "" {
			owned[l.owner]++
		}
	}
	users := make([]string, 0, len(d.resellers))
	for u := range d.resellers {
		if owned[u] > 0 {
			users = append(users, u)
		}
	}
	sort.Strings(users)
	for _, u := range users {
		_, err := m.store.Reseller(u)
		rep.Resellers = append(rep.Resellers, ImportReseller{Username: u, Credits: d.resellers[u], Lines: owned[u], Exists: err == nil})
	}

	if dry {
		for _, l := range d.lines {
			if !validImported(strings.ToLower(l.user)) || l.pass == "" {
				rep.LinesSkipped++
				rep.Errors = append(rep.Errors, fmt.Sprintf("line %q: user or password cannot be used", l.user))
				continue
			}
			rep.Lines++
		}
		return rep, nil
	}

	for _, c := range d.categories {
		if _, err := m.store.PutCategory(c); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("category %d: %v", c.ID, err))
		}
	}
	streamByID := map[string]oldStream{}
	for _, s := range d.streams {
		streamByID[s.id] = s
	}
	for old, svc := range rep.Matches {
		s := streamByID[old]
		id, _ := strconv.ParseInt(old, 10, 64)
		meta := ChannelMeta{ServiceID: svc, StreamID: id, CategoryID: s.category, EPGID: s.epg}
		if strings.HasPrefix(s.icon, "http://") || strings.HasPrefix(s.icon, "https://") {
			meta.Logo = s.icon
		}
		if _, err := m.store.SetChannelMeta(meta); err != nil {
			// The stream id may be taken by a channel numbered before the import: keep the channel, lose only the id.
			meta.StreamID = 0
			if _, err2 := m.store.SetChannelMeta(meta); err2 != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("channel %s: %v", svc, err2))
			} else {
				rep.Errors = append(rep.Errors, fmt.Sprintf("channel %s: kept without its old stream id %s (%v)", svc, old, err))
			}
		}
	}
	for _, b := range d.bouquets {
		var chans []string
		for _, old := range b.Channels {
			if svc, ok := rep.Matches[old]; ok {
				chans = append(chans, svc)
			}
		}
		b.Channels = chans
		if _, err := m.store.PutBouquet(b); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("bouquet %d: %v", b.ID, err))
		}
	}
	// The resellers first, so their lines can name them. One already in Nodo (an import run twice) keeps its credits.
	owners := map[string]bool{}
	for _, r := range rep.Resellers {
		if !r.Exists {
			if _, err := m.store.PutReseller(Reseller{Username: r.Username, Note: "Migrado del panel anterior"}); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("reseller %q: %v", r.Username, err))
				continue
			}
			if r.Credits != 0 {
				if _, err := m.store.TopUp(r.Username, r.Credits, "Saldo del panel anterior", "migración"); err != nil {
					rep.Errors = append(rep.Errors, fmt.Sprintf("reseller %q credits: %v", r.Username, err))
				}
			}
		}
		owners[r.Username] = true
	}
	known := map[int64]bool{}
	if all, err := m.store.Bouquets(); err == nil {
		for _, b := range all {
			known[b.ID] = true
		}
	}
	for _, l := range d.lines {
		var bq []int64
		for _, b := range l.bouquets {
			if known[b] {
				bq = append(bq, b)
			}
		}
		state := StateActive
		if !l.enabled {
			state = StateCut
		}
		v := Subscriber{Username: l.user, Password: l.pass, State: state, Screens: max(l.screens, 0), ExpiresAt: l.expires, Bouquets: bq, Note: l.note, Kind: KindHome}
		if owners[l.owner] {
			v.Owner = l.owner
		}
		if v.Screens == 0 {
			v.Screens = 1
		}
		if _, err := m.store.CreateSubscriber(v, false); err != nil {
			rep.LinesSkipped++
			rep.Errors = append(rep.Errors, fmt.Sprintf("line %q: %v", l.user, err))
			continue
		}
		rep.Lines++
	}
	return rep, nil
}

// ---- CSV ----

func parseLinesCSV(s string) (oldData, error) {
	rd := csv.NewReader(strings.NewReader(s))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	var d oldData
	first := true
	for {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return d, err
		}
		if first {
			first = false
			if len(rec) > 0 && strings.EqualFold(strings.TrimSpace(rec[0]), "username") {
				continue
			}
		}
		get := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		l := oldLine{user: get(0), pass: get(1), enabled: true, note: get(6)}
		l.expires, _ = strconv.ParseInt(get(2), 10, 64)
		l.screens, _ = strconv.Atoi(get(3))
		for _, b := range strings.FieldsFunc(get(4), func(r rune) bool { return r == ';' || r == '|' || r == ' ' }) {
			if n, err := strconv.ParseInt(b, 10, 64); err == nil {
				l.bouquets = append(l.bouquets, n)
			}
		}
		if e := get(5); e == "0" || strings.EqualFold(e, "false") || strings.EqualFold(e, "no") {
			l.enabled = false
		}
		if l.user != "" {
			d.lines = append(d.lines, l)
		}
	}
	return d, nil
}
