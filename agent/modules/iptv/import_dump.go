// Migration of lines: reading a mysqldump of an Xtream-style panel.
package iptv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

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
