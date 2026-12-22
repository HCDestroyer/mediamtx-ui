// Importing a catalog file: bouquets, packages and the removal of what the file no longer has.
package iptv

import (
	"fmt"
	"strings"
)

func (im *catalogImport) bouquets(doc CatalogDocument) error {
	im.bqMap, im.keepBqs = map[int64]int64{}, map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM bouquets`)
	if err != nil {
		return err
	}
	for _, b := range doc.Bouquets {
		name := clean(b.Name, 80)
		if name == "" {
			im.rep.Bouquets.Skipped++
			continue
		}
		var chans []string
		seen := map[string]bool{}
		for _, svc := range b.Channels {
			if to, ok := im.pair[svc]; ok && !seen[to] {
				seen[to] = true
				chans = append(chans, to)
			}
		}
		id, matched := claimByName(here, im.keepBqs, name)
		if matched {
			var sortN int
			if err := im.tx.QueryRow(`SELECT sort FROM bouquets WHERE id = ?`, id).Scan(&sortN); err != nil {
				return err
			}
			old, err := im.serviceList(`SELECT service_id FROM bouquet_channels WHERE bouquet_id = ? ORDER BY pos`, id)
			if err != nil {
				return err
			}
			im.bqMap[b.ID] = id
			if sortN == b.Sort && here[id] == name && strings.Join(old, "\x00") == strings.Join(chans, "\x00") {
				im.rep.Bouquets.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE bouquets SET name = ?, sort = ? WHERE id = ?`, name, b.Sort, id); err != nil {
				return err
			}
			im.rep.Bouquets.Updated++
		} else {
			if id, err = im.insertKeepingID("bouquets", b.ID, "name, sort", name, b.Sort); err != nil {
				return err
			}
			im.bqMap[b.ID], im.keepBqs[id] = id, true
			im.rep.Bouquets.Created++
		}
		if _, err := im.tx.Exec(`DELETE FROM bouquet_channels WHERE bouquet_id = ?`, id); err != nil {
			return err
		}
		for pos, svc := range chans {
			if _, err := im.tx.Exec(`INSERT INTO bouquet_channels(bouquet_id, service_id, pos) VALUES(?, ?, ?)`, id, svc, pos); err != nil {
				return err
			}
		}
	}
	return nil
}

func (im *catalogImport) serviceList(query string, id int64) ([]string, error) {
	rows, err := im.tx.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (im *catalogImport) packages(doc CatalogDocument) error {
	im.keepPkgs = map[int64]bool{}
	here, err := im.names(`SELECT id, name FROM packages`)
	if err != nil {
		return err
	}
	argos := map[int64]bool{}
	rows, err := im.tx.Query(`SELECT id FROM packages WHERE argos_plan IS NOT NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		argos[id] = true
	}
	rows.Close()
	for _, p := range doc.Packages {
		name := clean(p.Name, 80)
		if name == "" || p.Screens < 1 || p.Screens > 500 || p.MaxDevices < 0 || p.MaxDevices > 1000 || p.Price < 0 {
			im.rep.Packages.Skipped++
			im.rep.warn("package %q: name, screens, devices or price out of range; left out", p.Name)
			continue
		}
		var bqs []int64
		for _, b := range dedup(p.Bouquets) {
			if to, ok := im.bqMap[b]; ok {
				bqs = append(bqs, to)
			} else {
				im.rep.warn("package %q: one of its bouquets is not in the file; left out of it", name)
			}
		}
		start := ""
		if p.StartChannel != "" {
			if to, ok := im.pair[p.StartChannel]; ok {
				start = to
			} else {
				im.rep.warn("package %q: its start channel is not here; it has none", name)
			}
		}
		always := p.StartAlways && start != ""
		id, matched := claimByName(here, im.keepPkgs, name)
		if matched && argos[id] {
			im.rep.Packages.Skipped++
			im.rep.warn("package %q belongs to Argos here; left as it is", name)
			continue
		}
		if matched {
			var cur CatalogPackage
			var active, alw int
			if err := im.tx.QueryRow(`SELECT screens, max_devices, active, start_channel, start_always, price FROM packages WHERE id = ?`, id).
				Scan(&cur.Screens, &cur.MaxDevices, &active, &cur.StartChannel, &alw, &cur.Price); err != nil {
				return err
			}
			oldBqs, err := im.idList(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, id)
			if err != nil {
				return err
			}
			if cur.Screens == p.Screens && cur.MaxDevices == p.MaxDevices && (active == 1) == p.Active && cur.StartChannel == start &&
				(alw == 1) == always && cur.Price == p.Price && here[id] == name && fmt.Sprint(oldBqs) == fmt.Sprint(bqs) {
				im.rep.Packages.Unchanged++
				continue
			}
			if _, err := im.tx.Exec(`UPDATE packages SET name = ?, screens = ?, max_devices = ?, active = ?, start_channel = ?, start_always = ?, price = ? WHERE id = ?`,
				name, p.Screens, p.MaxDevices, b2i(p.Active), start, b2i(always), p.Price, id); err != nil {
				return err
			}
			im.rep.Packages.Updated++
		} else {
			if id, err = im.insertKeepingID("packages", p.ID, "name, screens, max_devices, active, start_channel, start_always, price",
				name, p.Screens, p.MaxDevices, b2i(p.Active), start, b2i(always), p.Price); err != nil {
				return err
			}
			im.keepPkgs[id] = true
			im.rep.Packages.Created++
		}
		if _, err := im.tx.Exec(`DELETE FROM package_bouquets WHERE package_id = ?`, id); err != nil {
			return err
		}
		for pos, b := range bqs {
			if _, err := im.tx.Exec(`INSERT INTO package_bouquets(package_id, bouquet_id, pos) VALUES(?, ?, ?)`, id, b, pos); err != nil {
				return err
			}
		}
	}
	return nil
}

func (im *catalogImport) idList(query string, args ...any) ([]int64, error) {
	rows, err := im.tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// removeRest makes the catalog equal to the file. What subscribers or Argos still use stays, with a warning: a
// package a subscriber has, a bouquet a subscriber or a remaining package has.
func (im *catalogImport) removeRest(doc CatalogDocument) error {
	if im.opt.Packages {
		ids, err := im.idList(`SELECT id FROM packages WHERE argos_plan IS NULL`)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if im.keepPkgs[id] {
				continue
			}
			var name string
			var used int
			if err := im.tx.QueryRow(`SELECT name, (SELECT COUNT(*) FROM subscribers WHERE package_id = packages.id) FROM packages WHERE id = ?`, id).Scan(&name, &used); err != nil {
				return err
			}
			if used > 0 {
				im.rep.Packages.Skipped++
				im.rep.warn("package %q is not in the file but %d subscribers have it; kept", name, used)
				continue
			}
			if _, err := im.tx.Exec(`DELETE FROM packages WHERE id = ?`, id); err != nil {
				return err
			}
			im.rep.Packages.Removed++
		}
	}
	ids, err := im.idList(`SELECT id FROM bouquets`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if im.keepBqs[id] {
			continue
		}
		var name string
		var used int
		if err := im.tx.QueryRow(`SELECT name, (SELECT COUNT(*) FROM subscriber_bouquets WHERE bouquet_id = bouquets.id) +
			(SELECT COUNT(*) FROM package_bouquets WHERE bouquet_id = bouquets.id) FROM bouquets WHERE id = ?`, id).Scan(&name, &used); err != nil {
			return err
		}
		if used > 0 {
			im.rep.Bouquets.Skipped++
			im.rep.warn("bouquet %q is not in the file but packages or subscribers use it; kept", name)
			continue
		}
		if _, err := im.tx.Exec(`DELETE FROM bouquets WHERE id = ?`, id); err != nil {
			return err
		}
		im.rep.Bouquets.Removed++
	}
	// Channels the file does not name lose its data; their stream ids stay (players' favourites).
	rows, err := im.tx.Query(`SELECT service_id FROM channels WHERE category_id != 0 OR epg_id != '' OR logo != ''`)
	if err != nil {
		return err
	}
	var clear []string
	for rows.Next() {
		var svc string
		if err := rows.Scan(&svc); err != nil {
			rows.Close()
			return err
		}
		if !im.chans[svc] {
			clear = append(clear, svc)
		}
	}
	rows.Close()
	for _, svc := range clear {
		if _, err := im.tx.Exec(`UPDATE channels SET category_id = 0, epg_id = '', logo = '' WHERE service_id = ?`, svc); err != nil {
			return err
		}
		im.rep.Channels.Removed++
	}
	ids, err = im.idList(`SELECT id FROM categories`)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if im.keepCats[id] {
			continue
		}
		if _, err := im.tx.Exec(`DELETE FROM categories WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := im.tx.Exec(`UPDATE channels SET category_id = 0 WHERE category_id = ?`, id); err != nil {
			return err
		}
		im.rep.Categories.Removed++
	}
	keep := map[string]bool{}
	for _, h := range im.logoHash {
		keep[h] = true
	}
	lrows, err := im.tx.Query(`SELECT hash FROM logos`)
	if err != nil {
		return err
	}
	var drop []string
	for lrows.Next() {
		var h string
		if err := lrows.Scan(&h); err != nil {
			lrows.Close()
			return err
		}
		if !keep[h] {
			drop = append(drop, h)
		}
	}
	lrows.Close()
	for _, h := range drop {
		if _, err := im.tx.Exec(`UPDATE channels SET logo = '' WHERE logo = ?`, logoPath(h)); err != nil {
			return err
		}
		if _, err := im.tx.Exec(`DELETE FROM logos WHERE hash = ?`, h); err != nil {
			return err
		}
		im.rep.Logos.Removed++
	}
	return nil
}
