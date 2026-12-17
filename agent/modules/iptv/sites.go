package iptv

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// A site is a subscriber of kind "sitio": a hotel the operator runs, with one package for the whole building and its
// rooms as devices. Guests have no user; a TV is a room. The site record adds what only a site has: the networks of
// the building (TVs that register from them land in the site, and a site TV plays only from them), whether those TVs
// are enabled without the operator, and the welcome the TVs show when they are switched on.

var siteMigration = `ALTER TABLE devices ADD COLUMN room TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX devices_room ON devices(subscriber_id, room) WHERE room <> '';
CREATE TABLE sites (
	subscriber_id INTEGER PRIMARY KEY REFERENCES subscribers(id) ON DELETE CASCADE,
	networks TEXT NOT NULL DEFAULT '[]',
	auto_enable INTEGER NOT NULL DEFAULT 0,
	welcome TEXT NOT NULL DEFAULT ''
);`

// maxRooms bounds the devices of a site without a package limit.
const maxRooms = 5000

var roomRE = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,15}$`)

// roomOf checks the room for a device of sub: required shape on sites, ignored elsewhere.
func roomOf(sub Subscriber, room string) (string, error) {
	room = strings.TrimSpace(room)
	if sub.Kind != KindSite || room == "" {
		return "", nil
	}
	if !roomRE.MatchString(room) {
		return "", fmt.Errorf("%w: a room is up to 16 letters, digits, spaces, dots or dashes, such as 204 or Suite 3", ErrInvalid)
	}
	return room, nil
}

func roomTaken(err error, room string) error {
	if err != nil && room != "" && strings.Contains(err.Error(), "devices.room") {
		return fmt.Errorf("%w: room %s already has a device", ErrExists, room)
	}
	return err
}

// Site is a hotel's record, with its subscriber's name and its rooms.
type Site struct {
	SubscriberID int64    `json:"subscriberId"`
	Username     string   `json:"username"`
	Name         string   `json:"name,omitempty"`
	State        string   `json:"state"`
	Networks     []string `json:"networks"`
	AutoEnable   bool     `json:"autoEnable"`
	Welcome      string   `json:"welcome,omitempty"`
	Rooms        int      `json:"rooms"`   // enabled or preset devices
	Waiting      int      `json:"waiting"` // registered from its networks, not enabled yet
}

const siteSelect = `SELECT s.id, s.username, s.name, s.state, COALESCE(t.networks, '[]'), COALESCE(t.auto_enable, 0), COALESCE(t.welcome, ''),
	(SELECT COUNT(*) FROM devices d WHERE d.subscriber_id = s.id AND d.state IN ('habilitado', 'preasignado')),
	(SELECT COUNT(*) FROM devices d WHERE d.subscriber_id = s.id AND d.state = 'pendiente')
	FROM subscribers s LEFT JOIN sites t ON t.subscriber_id = s.id WHERE s.kind = 'sitio'`

func scanSite(row interface{ Scan(...any) error }) (Site, error) {
	var v Site
	var nets string
	var auto int
	err := row.Scan(&v.SubscriberID, &v.Username, &v.Name, &v.State, &nets, &auto, &v.Welcome, &v.Rooms, &v.Waiting)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	v.AutoEnable = auto == 1
	v.Networks = []string{}
	_ = json.Unmarshal([]byte(nets), &v.Networks)
	return v, err
}

// Sites lists the subscribers of kind sitio with their site records.
func (s *Store) Sites() ([]Site, error) {
	rows, err := s.db.Query(siteSelect + ` AND s.state <> 'baja' ORDER BY s.name, s.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		v, err := scanSite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Site returns the site record of a subscriber of kind sitio.
func (s *Store) Site(id int64) (Site, error) {
	return scanSite(s.db.QueryRow(siteSelect+` AND s.id = ?`, id))
}

// PutSite saves the site record of a subscriber of kind sitio.
func (s *Store) PutSite(v Site) (Site, error) {
	if _, err := s.Site(v.SubscriberID); err != nil {
		return v, fmt.Errorf("%w: the subscriber is not a site (kind sitio)", ErrInvalid)
	}
	nets, err := normalizeNetworks(v.Networks)
	if err != nil {
		return v, err
	}
	if v.AutoEnable && len(nets) == 0 {
		return v, fmt.Errorf("%w: enabling TVs on their own needs the site's networks", ErrInvalid)
	}
	data, _ := json.Marshal(nets)
	_, err = s.db.Exec(`INSERT INTO sites (subscriber_id, networks, auto_enable, welcome) VALUES (?, ?, ?, ?)
		ON CONFLICT (subscriber_id) DO UPDATE SET networks = excluded.networks, auto_enable = excluded.auto_enable, welcome = excluded.welcome`,
		v.SubscriberID, string(data), b2i(v.AutoEnable), clean(v.Welcome, 200))
	if err != nil {
		return v, err
	}
	return s.Site(v.SubscriberID)
}

func normalizeNetworks(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, n := range in {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		p, err := netip.ParsePrefix(n)
		if err != nil {
			if a, err2 := netip.ParseAddr(n); err2 == nil {
				p = netip.PrefixFrom(a, a.BitLen())
			} else {
				return nil, fmt.Errorf("%w: %q is not a network such as 10.30.0.0/24", ErrInvalid, n)
			}
		}
		key := p.Masked().String()
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
		if len(out) > 32 {
			return nil, fmt.Errorf("%w: at most 32 networks per site", ErrInvalid)
		}
	}
	return out, nil
}

// SiteForIP finds the active site whose networks hold ip, the most specific one when they overlap.
func (s *Store) SiteForIP(ip string) (Site, bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return Site{}, false
	}
	a = a.Unmap()
	sites, err := s.Sites()
	if err != nil {
		return Site{}, false
	}
	best, bits := Site{}, -1
	for _, v := range sites {
		if v.State == StateCut {
			continue
		}
		for _, n := range v.Networks {
			if p, err := netip.ParsePrefix(n); err == nil && p.Contains(a) && p.Bits() > bits {
				best, bits = v, p.Bits()
			}
		}
	}
	return best, bits >= 0
}

// SuggestSite puts a waiting device in a site, so the operator only has to give it a room.
func (s *Store) SuggestSite(id, site int64) error {
	_, err := s.db.Exec(`UPDATE devices SET subscriber_id = ? WHERE id = ? AND state = 'pendiente'`, site, id)
	return err
}

// siteRooms is how many devices a site has enabled: a site's streams are limited per room, not by screens.
func (s *Store) siteRooms(id int64) int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM devices WHERE subscriber_id = ? AND state IN ('habilitado', 'preasignado')`, id).Scan(&n)
	return n
}
