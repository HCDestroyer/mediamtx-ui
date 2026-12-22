// Importing a catalog file: logos, names, categories and channels.
package iptv

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
)

// catalogImport carries an import's transaction and what earlier steps learned.
type catalogImport struct {
	tx   *sql.Tx
	opt  CatalogOptions
	rep  *CatalogReport
	pair map[string]string // service in the file → service here
	now  int64

	logoHash map[string]string // hash in the file → hash here (the same unless the file lied)
	catMap   map[int64]int64   // category id in the file → here
	bqMap    map[int64]int64
	keepCats map[int64]bool // categories here the file names
	keepBqs  map[int64]bool
	keepPkgs map[int64]bool
	chans    map[string]bool // services here the file's channels went to
}

func (im *catalogImport) logos(doc CatalogDocument) error {
	im.logoHash = map[string]string{}
	for _, l := range doc.Logos {
		if len(l.Data) == 0 || len(l.Data) > maxLogo {
			im.rep.Logos.Skipped++
			im.rep.warn("logo %q: empty or larger than %d KB, left out", l.Name, maxLogo>>10)
			continue
		}
		mime := http.DetectContentType(l.Data)
		if !messageImageTypes[mime] {
			im.rep.Logos.Skipped++
			im.rep.warn("logo %q: not a PNG, JPEG or WebP, left out", l.Name)
			continue
		}
		sum := sha256.Sum256(l.Data)
		hash := hex.EncodeToString(sum[:16])
		if l.Hash != "" && l.Hash != hash {
			im.rep.warn("logo %q: its bytes do not match the hash in the file; kept by its bytes", l.Name)
		}
		if l.Hash != "" {
			im.logoHash[l.Hash] = hash
		}
		im.logoHash[hash] = hash
		res, err := im.tx.Exec(`INSERT INTO logos(name, mime, hash, data, created) VALUES (?, ?, ?, ?, ?) ON CONFLICT(hash) DO NOTHING`,
			logoName(l.Name), mime, hash, l.Data, im.now)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			im.rep.Logos.Created++
		} else {
			im.rep.Logos.Unchanged++ // the same picture is here already: one copy
		}
	}
	return nil
}

// claimByName finds the row here of the same name (case aside) not claimed yet.
func claimByName(here map[int64]string, claimed map[int64]bool, name string) (int64, bool) {
	var ids []int64
	for id, n := range here {
		if !claimed[id] && strings.EqualFold(n, name) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0, false
	}
	sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
	claimed[ids[0]] = true
	return ids[0], true
}

// names reads id → name of a table.
func (im *catalogImport) names(query string) (map[int64]string, error) {
	rows, err := im.tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// insertKeepingID inserts a row with the file's id when it is free here, or a new one.
func (im *catalogImport) insertKeepingID(table string, fileID int64, cols string, args ...any) (int64, error) {
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(args)), ", ")
	if fileID > 0 {
		var n int
		if err := im.tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, fileID).Scan(&n); err != nil {
			return 0, err
		}
		if n == 0 {
			_, err := im.tx.Exec(`INSERT INTO `+table+`(id, `+cols+`) VALUES(?, `+marks+`)`, append([]any{fileID}, args...)...)
			return fileID, err
		}
	}
	res, err := im.tx.Exec(`INSERT INTO `+table+`(`+cols+`) VALUES(`+marks+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (im *catalogImport) categories(doc CatalogDocument) error {
	im.catMap, im.keepCats = map[int64]int64{}, map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM categories`)
	if err != nil {
		return err
	}
	for _, c := range doc.Categories {
		name := clean(c.Name, 80)
		if name == "" {
			im.rep.Categories.Skipped++
			continue
		}
		if id, ok := claimByName(here, im.keepCats, name); ok {
			var sortN, kids int
			if err := im.tx.QueryRow(`SELECT sort, kids FROM categories WHERE id = ?`, id).Scan(&sortN, &kids); err != nil {
				return err
			}
			im.catMap[c.ID] = id
			if sortN == c.Sort && kids == b2i(c.Kids) && here[id] == name {
				im.rep.Categories.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE categories SET name = ?, sort = ?, kids = ? WHERE id = ?`, name, c.Sort, b2i(c.Kids), id); err != nil {
				return err
			}
			im.rep.Categories.Updated++
			continue
		}
		id, err := im.insertKeepingID("categories", c.ID, "name, sort, kids", name, c.Sort, b2i(c.Kids))
		if err != nil {
			return err
		}
		im.catMap[c.ID], im.keepCats[id] = id, true
		im.rep.Categories.Created++
	}
	return nil
}

// channelLogo is the file's logo as it goes here: a gallery logo by the hash it was stored with, an outside address
// as it is.
func (im *catalogImport) channelLogo(logo string) (string, bool) {
	logo = clean(logo, 500)
	switch {
	case logo == "":
		return "", true
	case strings.HasPrefix(logo, "http://") || strings.HasPrefix(logo, "https://"):
		return logo, true
	case isGalleryLogo(logo):
		if h, ok := im.logoHash[strings.TrimPrefix(logo, logoPrefix)]; ok {
			return logoPath(h), true
		}
		var n int
		// Not in the file, but maybe here already (the same picture).
		if err := im.tx.QueryRow(`SELECT COUNT(*) FROM logos WHERE hash = ?`, strings.TrimPrefix(logo, logoPrefix)).Scan(&n); err == nil && n > 0 {
			return logo, true
		}
	}
	return "", false
}

func (im *catalogImport) channels(doc CatalogDocument) error {
	im.chans = map[string]bool{}
	type want struct {
		svc  string
		name string
		sid  int64
		cat  int64
		epg  string
		logo string
	}
	var list []want
	for _, c := range doc.Channels {
		svc, ok := im.pair[c.ServiceID]
		if !ok || im.chans[svc] {
			continue
		}
		im.chans[svc] = true
		w := want{svc: svc, name: c.Name, sid: c.StreamID, epg: clean(c.EPGID, 120)}
		if w.name == "" {
			w.name = svc
		}
		if c.CategoryID != 0 {
			if id, ok := im.catMap[c.CategoryID]; ok {
				w.cat = id
			} else {
				im.rep.warn("channel %q: its category is not in the file; left without category", w.name)
			}
		}
		logo, ok := im.channelLogo(c.Logo)
		if !ok {
			im.rep.warn("channel %q: its logo is not in the file; left without logo", w.name)
		}
		w.logo = logo
		list = append(list, w)
	}

	// What is here now.
	type meta struct {
		sid       int64
		cat       int64
		epg, logo string
	}
	cur := map[string]meta{}
	holder := map[int64]string{}
	rows, err := im.tx.Query(`SELECT service_id, stream_id, category_id, epg_id, logo FROM channels`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var svc string
		var m meta
		if err := rows.Scan(&svc, &m.sid, &m.cat, &m.epg, &m.logo); err != nil {
			rows.Close()
			return err
		}
		cur[svc], holder[m.sid] = m, svc
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Stream ids are what players save favourites by: each channel takes the file's, unless a channel here that the
	// file does not name has it. Replace moves that one to a new id; merge leaves both as they are.
	wanted := map[int64]string{}
	displaced := map[string]bool{}
	for i := range list {
		w := &list[i]
		if w.sid <= 0 {
			w.sid = 0
			continue
		}
		if other, dup := wanted[w.sid]; dup {
			im.rep.warn("channels %q and %q have the same stream id %d in the file; %q keeps its own", other, w.name, w.sid, w.name)
			w.sid = 0
			continue
		}
		if h, ok := holder[w.sid]; ok && h != w.svc && !im.chans[h] {
			if !im.opt.Replace {
				im.rep.warn("channel %q: stream id %d belongs to another channel here; it keeps its own", w.name, w.sid)
				w.sid = 0
				continue
			}
			displaced[h] = true
		}
		wanted[w.sid] = w.svc
	}
	// Out of the way first: every channel that moves goes to a negative id, unique as the positive one was.
	for svc, m := range cur {
		if im.chans[svc] || displaced[svc] {
			if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ? WHERE service_id = ?`, -m.sid, svc); err != nil {
				return err
			}
		}
	}
	// New ids go above every id here, the moved ones included, so a moved channel can always take its old id back.
	var next int64
	if err := im.tx.QueryRow(`SELECT COALESCE(MAX(ABS(stream_id)), 0) FROM channels`).Scan(&next); err != nil {
		return err
	}
	for sid := range wanted {
		next = max(next, sid)
	}
	used := func(sid int64) bool { _, ok := wanted[sid]; return ok }
	// A channel without a wanted id keeps its old one when it is still free.
	settle := func(svc string) int64 {
		if m, ok := cur[svc]; ok && m.sid > 0 && !used(m.sid) {
			wanted[m.sid] = svc
			return m.sid
		}
		next++
		wanted[next] = svc
		return next
	}
	for i := range list {
		w := &list[i]
		if w.sid == 0 {
			w.sid = settle(w.svc)
		}
		old, had := cur[w.svc]
		if had {
			if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ?, category_id = ?, epg_id = ?, logo = ? WHERE service_id = ?`,
				w.sid, w.cat, w.epg, w.logo, w.svc); err != nil {
				return err
			}
		} else if _, err := im.tx.Exec(`INSERT INTO channels(service_id, stream_id, category_id, epg_id, logo) VALUES(?, ?, ?, ?, ?)`,
			w.svc, w.sid, w.cat, w.epg, w.logo); err != nil {
			return err
		}
		switch {
		case !had:
			im.rep.Channels.Created++
		case old.sid == w.sid && old.cat == w.cat && old.epg == w.epg && old.logo == w.logo:
			im.rep.Channels.Unchanged++
		default:
			im.rep.Channels.Updated++
		}
	}
	for svc := range displaced {
		sid := settle(svc)
		if _, err := im.tx.Exec(`UPDATE channels SET stream_id = ? WHERE service_id = ?`, sid, svc); err != nil {
			return err
		}
		im.rep.warn("channel %s here gave up stream id %d to the file's channel and now has %d", svc, cur[svc].sid, sid)
	}
	return nil
}
