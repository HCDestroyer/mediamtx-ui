// Categories, channel metadata and bouquets: what the lineup is made of.
package iptv

import (
	"fmt"
	"strings"
)

// ---- categories ----

// Categories lists the categories by sort, then name.
func (s *Store) Categories() ([]Category, error) {
	rows, err := s.db.Query(`SELECT id, name, sort, kids FROM categories ORDER BY sort, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		var kids int
		if err := rows.Scan(&c.ID, &c.Name, &c.Sort, &kids); err != nil {
			return nil, err
		}
		c.Kids = kids == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutCategory creates (ID 0, or an ID not used yet) or renames a category.
func (s *Store) PutCategory(c Category) (Category, error) {
	c.Name = clean(c.Name, 80)
	if c.Name == "" {
		return c, fmt.Errorf("%w: the category needs a name", ErrInvalid)
	}
	if c.ID == 0 {
		res, err := s.exec(`INSERT INTO categories(name, sort, kids) VALUES(?, ?, ?)`, c.Name, c.Sort, b2i(c.Kids))
		if err != nil {
			return c, err
		}
		c.ID, _ = res.LastInsertId()
		return c, nil
	}
	_, err := s.exec(`INSERT INTO categories(id, name, sort, kids) VALUES(?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, sort = excluded.sort, kids = excluded.kids`, c.ID, c.Name, c.Sort, b2i(c.Kids))
	return c, err
}

// DeleteCategory removes a category; its channels go uncategorized.
func (s *Store) DeleteCategory(id int64) error {
	res, err := s.exec(`DELETE FROM categories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.exec(`UPDATE channels SET category_id = 0 WHERE category_id = ?`, id)
	return err
}

// ---- channels ----

// ChannelMetas returns the module's data of the given services, giving a stream id to those that have none yet.
func (s *Store) ChannelMetas(serviceIDs []string) (map[string]ChannelMeta, error) {
	out := make(map[string]ChannelMeta, len(serviceIDs))
	rows, err := s.db.Query(`SELECT service_id, stream_id, category_id, epg_id, logo FROM channels`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m ChannelMeta
		if err := rows.Scan(&m.ServiceID, &m.StreamID, &m.CategoryID, &m.EPGID, &m.Logo); err != nil {
			rows.Close()
			return nil, err
		}
		out[m.ServiceID] = m
	}
	rows.Close()
	for _, id := range serviceIDs {
		if _, ok := out[id]; ok {
			continue
		}
		var next int64
		if err := s.db.QueryRow(`SELECT COALESCE(MAX(stream_id), 0) + 1 FROM channels`).Scan(&next); err != nil {
			return nil, err
		}
		if _, err := s.exec(`INSERT INTO channels(service_id, stream_id) VALUES(?, ?)`, id, next); err != nil {
			return nil, err
		}
		out[id] = ChannelMeta{ServiceID: id, StreamID: next}
	}
	return out, nil
}

// SetChannelMeta changes the category, guide id and logo of a service, and its stream id when given (a migration
// keeps the ids of the old panel). Two services cannot share a stream id.
func (s *Store) SetChannelMeta(m ChannelMeta) (ChannelMeta, error) {
	m.EPGID = clean(m.EPGID, 120)
	m.Logo = clean(m.Logo, 500)
	if m.ServiceID == "" {
		return m, fmt.Errorf("%w: no service", ErrInvalid)
	}
	if m.Logo != "" && !strings.HasPrefix(m.Logo, "http://") && !strings.HasPrefix(m.Logo, "https://") {
		if !isGalleryLogo(m.Logo) {
			return m, fmt.Errorf("%w: the logo must be an http(s) address or a logo of the gallery", ErrInvalid)
		}
		if _, _, err := s.logoData(strings.TrimPrefix(m.Logo, logoPrefix)); err != nil {
			return m, fmt.Errorf("%w: that logo is not in the gallery", ErrInvalid)
		}
	}
	cur, err := s.ChannelMetas([]string{m.ServiceID})
	if err != nil {
		return m, err
	}
	if m.StreamID == 0 {
		m.StreamID = cur[m.ServiceID].StreamID
	}
	_, err = s.exec(`UPDATE channels SET stream_id = ?, category_id = ?, epg_id = ?, logo = ? WHERE service_id = ?`,
		m.StreamID, m.CategoryID, m.EPGID, m.Logo, m.ServiceID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return m, fmt.Errorf("%w: stream id %d belongs to another channel", ErrExists, m.StreamID)
	}
	return m, err
}

// ---- bouquets ----

// Bouquets lists the bouquets with their channels.
func (s *Store) Bouquets() ([]Bouquet, error) {
	rows, err := s.db.Query(`SELECT id, name, sort FROM bouquets ORDER BY sort, name, id`)
	if err != nil {
		return nil, err
	}
	out := []Bouquet{}
	for rows.Next() {
		b := Bouquet{Channels: []string{}}
		if err := rows.Scan(&b.ID, &b.Name, &b.Sort); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, b)
	}
	rows.Close()
	ch, err := s.db.Query(`SELECT bouquet_id, service_id FROM bouquet_channels ORDER BY bouquet_id, pos`)
	if err != nil {
		return nil, err
	}
	defer ch.Close()
	idx := map[int64]int{}
	for i, b := range out {
		idx[b.ID] = i
	}
	for ch.Next() {
		var id int64
		var svc string
		if err := ch.Scan(&id, &svc); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Channels = append(out[i].Channels, svc)
		}
	}
	return out, ch.Err()
}

// PutBouquet creates (ID 0, or an ID not used yet) or replaces a bouquet with its channels.
func (s *Store) PutBouquet(b Bouquet) (Bouquet, error) {
	b.Name = clean(b.Name, 80)
	if b.Name == "" {
		return b, fmt.Errorf("%w: the bouquet needs a name", ErrInvalid)
	}
	if b.Channels == nil {
		b.Channels = []string{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return b, err
	}
	defer tx.Rollback()
	if b.ID == 0 {
		res, err := tx.Exec(`INSERT INTO bouquets(name, sort) VALUES(?, ?)`, b.Name, b.Sort)
		if err != nil {
			return b, err
		}
		b.ID, _ = res.LastInsertId()
	} else if _, err := tx.Exec(`INSERT INTO bouquets(id, name, sort) VALUES(?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, sort = excluded.sort`, b.ID, b.Name, b.Sort); err != nil {
		return b, err
	}
	if _, err := tx.Exec(`DELETE FROM bouquet_channels WHERE bouquet_id = ?`, b.ID); err != nil {
		return b, err
	}
	seen := map[string]bool{}
	pos := 0
	for _, svc := range b.Channels {
		if svc == "" || seen[svc] {
			continue
		}
		seen[svc] = true
		if _, err := tx.Exec(`INSERT INTO bouquet_channels(bouquet_id, service_id, pos) VALUES(?, ?, ?)`, b.ID, svc, pos); err != nil {
			return b, err
		}
		pos++
	}
	return b, s.commit(tx)
}

// DeleteBouquet removes a bouquet that no package or subscriber uses (contract §5: 409 grupo_en_uso otherwise).
func (s *Store) DeleteBouquet(id int64) error {
	var used int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM package_bouquets WHERE bouquet_id = ?) +
		(SELECT COUNT(*) FROM subscriber_bouquets WHERE bouquet_id = ?)`, id, id).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return fmt.Errorf("%w: the bouquet is in %d packages or subscribers", ErrInUse, used)
	}
	res, err := s.exec(`DELETE FROM bouquets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
