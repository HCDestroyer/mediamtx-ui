package iptv

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

// ---- mysqldump ----

// table is the rows of one table of the dump, by column name.
type table struct {
	cols []string
	rows [][]any // string, int64 (as string), nil
}

func (t *table) get(row []any, col string) string {
	for i, c := range t.cols {
		if c == col && i < len(row) {
			if v, ok := row[i].(string); ok {
				return v
			}
			return ""
		}
	}
	return ""
}

func (t *table) has(col string) bool {
	for _, c := range t.cols {
		if c == col {
			return true
		}
	}
	return false
}

func parseDump(s string) (oldData, error) {
	tables, err := readDump(s)
	if err != nil {
		return oldData{}, err
	}
	var d oldData
	for _, name := range []string{"lines", "users", "bouquets", "streams", "streams_categories", "stream_categories"} {
		if t := tables[name]; t != nil && len(t.rows) > 0 && len(t.cols) == 0 {
			d.warnings = append(d.warnings, fmt.Sprintf("table %s: %d rows without a column list (its CREATE TABLE is missing or was not understood); they were skipped", name, len(t.rows)))
		}
	}
	pick := func(names ...string) *table {
		for _, n := range names {
			if t := tables[n]; t != nil {
				return t
			}
		}
		return nil
	}
	if t := pick("streams_categories", "stream_categories"); t != nil {
		for _, row := range t.rows {
			if typ := t.get(row, "category_type"); typ != "" && typ != "live" {
				continue
			}
			id, err := strconv.ParseInt(t.get(row, "id"), 10, 64)
			if err != nil || id <= 0 {
				continue
			}
			sortN, _ := strconv.Atoi(t.get(row, "cat_order"))
			d.categories = append(d.categories, Category{ID: id, Name: t.get(row, "category_name"), Sort: sortN})
		}
	}
	if t := pick("streams"); t != nil {
		for _, row := range t.rows {
			if typ := t.get(row, "type"); typ != "" && typ != "1" { // 1 is live in these panels
				continue
			}
			st := oldStream{id: t.get(row, "id"), name: t.get(row, "stream_display_name"), icon: t.get(row, "stream_icon"), epg: t.get(row, "epg_channel_id")}
			cat := t.get(row, "category_id")
			if ids := jsonInts(cat); len(ids) > 0 {
				st.category = ids[0]
			} else {
				st.category, _ = strconv.ParseInt(cat, 10, 64)
			}
			if st.id != "" {
				d.streams = append(d.streams, st)
			}
		}
	}
	if t := pick("bouquets"); t != nil {
		for _, row := range t.rows {
			id, err := strconv.ParseInt(t.get(row, "id"), 10, 64)
			if err != nil || id <= 0 {
				continue
			}
			sortN, _ := strconv.Atoi(t.get(row, "bouquet_order"))
			b := Bouquet{ID: id, Name: t.get(row, "bouquet_name"), Sort: sortN}
			for _, c := range jsonInts(t.get(row, "bouquet_channels")) {
				b.Channels = append(b.Channels, strconv.FormatInt(c, 10))
			}
			if b.Name == "" {
				b.Name = fmt.Sprintf("Bouquet %d", id)
			}
			d.bouquets = append(d.bouquets, b)
		}
	}
	// Panel users (resellers and administrators): "reg_users" in older panels, "users" in the ones whose lines are in
	// "lines". A user of an administrators' group is not a reseller: its lines stay the operator's.
	var panelUsers map[string]string // old id → user
	d.resellers = map[string]int64{}
	if t := tables["reg_users"]; t != nil || tables["lines"] != nil {
		if t == nil {
			t = tables["users"]
		}
		if t != nil && t.has("id") && t.has("username") && !t.has("exp_date") {
			admins := map[string]bool{}
			if g := tables["member_groups"]; g != nil {
				for _, row := range g.rows {
					if g.get(row, "is_admin") == "1" {
						admins[g.get(row, "group_id")] = true
					}
				}
			} else {
				admins["1"] = true // the administrators' group in these panels when the groups table is missing
			}
			panelUsers = map[string]string{}
			for _, row := range t.rows {
				u := strings.ToLower(strings.TrimSpace(t.get(row, "username")))
				if u == "" || admins[t.get(row, "member_group_id")] {
					continue
				}
				panelUsers[t.get(row, "id")] = u
				c, _ := strconv.ParseFloat(t.get(row, "credits"), 64)
				d.resellers[u] = int64(math.Round(c))
			}
		}
	}
	if t := pick("lines", "users"); t != nil && t.has("username") && t.has("password") {
		for _, row := range t.rows {
			l := oldLine{user: t.get(row, "username"), pass: t.get(row, "password"), note: t.get(row, "admin_notes")}
			l.expires, _ = strconv.ParseInt(t.get(row, "exp_date"), 10, 64)
			l.screens, _ = strconv.Atoi(t.get(row, "max_connections"))
			l.bouquets = jsonInts(t.get(row, "bouquet"))
			l.enabled = t.get(row, "enabled") != "0" && t.get(row, "admin_enabled") != "0"
			l.owner = panelUsers[t.get(row, "member_id")]
			if t.get(row, "is_restreamer") == "1" {
				l.note = strings.TrimSpace(l.note + " (restreamer en el panel anterior)")
			}
			if l.user != "" {
				d.lines = append(d.lines, l)
			}
		}
	}
	if len(d.lines) == 0 && len(d.bouquets) == 0 && len(d.streams) == 0 {
		if len(d.warnings) > 0 {
			return d, errors.New(strings.Join(d.warnings, "; "))
		}
		return d, errors.New("the dump has no lines, bouquets or streams tables")
	}
	return d, nil
}

// jsonInts reads "[1,2,3]" or "[\"1\",\"2\"]".
func jsonInts(s string) []int64 {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") {
		return nil
	}
	var raw []any
	if json.Unmarshal([]byte(s), &raw) != nil {
		return nil
	}
	var out []int64
	for _, v := range raw {
		switch x := v.(type) {
		case float64:
			out = append(out, int64(x))
		case string:
			if n, err := strconv.ParseInt(x, 10, 64); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

// readDump reads the CREATE TABLE column lists and the INSERT rows of a mysqldump. Only the tables the import
// needs are kept, so a large dump of logs costs only the time to skip it.
func readDump(s string) (map[string]*table, error) {
	want := map[string]bool{"lines": true, "users": true, "bouquets": true, "streams": true, "streams_categories": true, "stream_categories": true,
		"reg_users": true, "member_groups": true}
	tables := map[string]*table{}
	p := &sqlScanner{s: s}
	for {
		stmt, ok := p.statement()
		if !ok {
			break
		}
		up := strings.ToUpper(strings.TrimSpace(stmt[:min(len(stmt), 40)]))
		switch {
		case strings.HasPrefix(up, "CREATE TABLE"):
			name, cols := createColumns(stmt)
			if want[name] {
				t := tables[name]
				if t == nil {
					t = &table{}
					tables[name] = t
				}
				t.cols = cols
			}
		case strings.HasPrefix(up, "INSERT INTO"), strings.HasPrefix(up, "REPLACE INTO"), strings.HasPrefix(up, "INSERT IGNORE INTO"):
			name, cols, rows, err := insertRows(stmt)
			if err != nil {
				return nil, err
			}
			if !want[name] {
				continue
			}
			t := tables[name]
			if t == nil {
				t = &table{}
				tables[name] = t
			}
			if len(cols) > 0 {
				t.cols = cols
			}
			t.rows = append(t.rows, rows...)
		}
	}
	return tables, nil
}

// sqlScanner splits SQL text into statements, skipping comments and honouring quotes.
type sqlScanner struct {
	s   string
	pos int
}

func (p *sqlScanner) statement() (string, bool) {
	s := p.s
	for p.pos < len(s) {
		// skip blanks and comments between statements
		switch {
		case s[p.pos] == ' ' || s[p.pos] == '\n' || s[p.pos] == '\r' || s[p.pos] == '\t':
			p.pos++
			continue
		case strings.HasPrefix(s[p.pos:], "--") || s[p.pos] == '#':
			if i := strings.IndexByte(s[p.pos:], '\n'); i >= 0 {
				p.pos += i + 1
			} else {
				p.pos = len(s)
			}
			continue
		case strings.HasPrefix(s[p.pos:], "/*"):
			if i := strings.Index(s[p.pos+2:], "*/"); i >= 0 {
				end := p.pos + 2 + i + 2
				if end < len(s) && s[end] == ';' {
					end++
				}
				p.pos = end
			} else {
				p.pos = len(s)
			}
			continue
		}
		break
	}
	if p.pos >= len(s) {
		return "", false
	}
	start := p.pos
	var quote byte
	for p.pos < len(s) {
		c := s[p.pos]
		switch {
		case quote != 0:
			if c == '\\' {
				p.pos += 2
				continue
			}
			if c == quote {
				if p.pos+1 < len(s) && s[p.pos+1] == quote { // doubled quote
					p.pos += 2
					continue
				}
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == ';':
			stmt := s[start:p.pos]
			p.pos++
			return stmt, true
		}
		p.pos++
	}
	return s[start:], true
}

func unquoteIdent(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "`\"")
	if i := strings.LastIndexByte(s, '.'); i >= 0 { // db.table
		s = strings.Trim(s[i+1:], "`\"")
	}
	return s
}

// createColumns reads the table name and the column names, in order, of a CREATE TABLE, whether each column is on
// its own line (mysqldump) or all on one.
func createColumns(stmt string) (string, []string) {
	open := strings.IndexByte(stmt, '(')
	if open < 0 {
		return "", nil
	}
	head := strings.Fields(stmt[:open])
	if len(head) == 0 {
		return "", nil
	}
	name := unquoteIdent(head[len(head)-1])
	var cols []string
	for _, def := range splitDefinitions(stmt[open+1:]) {
		def = strings.TrimSpace(def)
		word := def
		if i := strings.IndexAny(def, " \t\r\n("); i >= 0 {
			word = def[:i]
		}
		switch strings.ToUpper(word) {
		case "", "PRIMARY", "KEY", "UNIQUE", "INDEX", "CONSTRAINT", "FULLTEXT", "SPATIAL", "FOREIGN", "CHECK":
			continue
		}
		if c := unquoteIdent(word); c != "" {
			cols = append(cols, c)
		}
	}
	return name, cols
}

// splitDefinitions splits the body of a CREATE TABLE at its top-level commas, up to the parenthesis that closes it:
// the commas inside decimal(10,2), KEY (a,b) or a quoted COMMENT stay where they are.
func splitDefinitions(body string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return append(out, body[start:i])
			}
			depth--
		case c == ',' && depth == 0:
			out = append(out, body[start:i])
			start = i + 1
		}
	}
	return append(out, body[start:])
}

// insertRows reads INSERT INTO `t` [(cols)] VALUES (...),(...).
func insertRows(stmt string) (string, []string, [][]any, error) {
	upper := strings.ToUpper(stmt)
	into := strings.Index(upper, "INTO")
	vals := strings.Index(upper, "VALUES")
	if into < 0 || vals < 0 || vals < into {
		return "", nil, nil, nil
	}
	head := strings.TrimSpace(stmt[into+4 : vals])
	var cols []string
	name := head
	if i := strings.IndexByte(head, '('); i >= 0 {
		name = head[:i]
		for _, c := range strings.Split(strings.TrimSuffix(strings.TrimSpace(head[i+1:]), ")"), ",") {
			cols = append(cols, unquoteIdent(c))
		}
	}
	name = unquoteIdent(name)
	rows, err := parseValues(stmt[vals+6:])
	if err != nil {
		return name, nil, nil, fmt.Errorf("table %s: %w", name, err)
	}
	return name, cols, rows, nil
}

// parseValues reads (v, v, ...),(...) with MySQL quoting: 'text' with backslash escapes, numbers and NULL.
func parseValues(s string) ([][]any, error) {
	var rows [][]any
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == ',' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] != '(' {
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s[i:])), "ON DUPLICATE") {
				break
			}
			return nil, fmt.Errorf("unexpected %q", s[i:min(len(s), i+20)])
		}
		i++
		var row []any
		for {
			for i < len(s) && (s[i] == ' ' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t') {
				i++
			}
			if i >= len(s) {
				return nil, errors.New("row not closed")
			}
			if s[i] == '\'' || s[i] == '"' {
				q := s[i]
				i++
				var b bytes.Buffer
				for i < len(s) && s[i] != q {
					if s[i] == '\\' && i+1 < len(s) {
						i++
						switch s[i] {
						case 'n':
							b.WriteByte('\n')
						case 'r':
							b.WriteByte('\r')
						case 't':
							b.WriteByte('\t')
						case '0':
							b.WriteByte(0)
						case 'Z':
							b.WriteByte(26)
						default:
							b.WriteByte(s[i])
						}
						i++
						continue
					}
					if s[i] == q && i+1 < len(s) && s[i+1] == q {
						b.WriteByte(q)
						i += 2
						continue
					}
					b.WriteByte(s[i])
					i++
				}
				i++ // closing quote
				row = append(row, b.String())
			} else {
				j := i
				for j < len(s) && s[j] != ',' && s[j] != ')' {
					j++
				}
				tok := strings.TrimSpace(s[i:j])
				if strings.EqualFold(tok, "NULL") {
					row = append(row, nil)
				} else {
					row = append(row, tok)
				}
				i = j
			}
			for i < len(s) && (s[i] == ' ' || s[i] == '\n' || s[i] == '\r' || s[i] == '\t') {
				i++
			}
			if i >= len(s) {
				return nil, errors.New("row not closed")
			}
			if s[i] == ',' {
				i++
				continue
			}
			if s[i] == ')' {
				i++
				break
			}
			return nil, fmt.Errorf("unexpected %q in a row", s[i])
		}
		rows = append(rows, row)
	}
	return rows, nil
}
