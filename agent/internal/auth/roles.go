package auth

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"
)

// CustomPrefix marks a role the administrator made ("custom:recepcion"): its rights are a list of areas, each
// closed, read only or read and write, instead of one of the fixed ranks. A custom role never reaches what only an
// administrator may do (users, MediaMTX configuration, binaries, imports, secrets).
const CustomPrefix = "custom:"

// Access levels of an area in a custom role.
const (
	AccessNone  = "none"
	AccessRead  = "read"
	AccessWrite = "write"
)

// Areas are the parts of Nodo a custom role opens, the same names as the panel's menu entries.
var Areas = []string{
	"subscribers", "collections", "devices", "quality", "messages", "lineup", "audience", "iptvSettings",
	"services", "channels", "multicast", "satellite", "softcam", "play", "connections", "system", "audit",
	"radioStations", "restream",
}

// CustomRole is a role made by the administrator: a name and what each area allows.
type CustomRole struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Areas map[string]string `json:"areas"`
}

var (
	ErrBadRoleName = errors.New("the role needs a name of 1 to 40 characters")
	ErrRoleExists  = errors.New("there is already a role with that name")
	ErrNoRole      = errors.New("role not found")
	ErrRoleInUse   = errors.New("the role is assigned to an account: give that account another role first")
	ErrBadArea     = errors.New("unknown area or access level")
)

func knownArea(a string) bool {
	for _, x := range Areas {
		if x == a {
			return true
		}
	}
	return false
}

// roleID turns a name into the role's id: lowercase letters, digits and dashes.
func roleID(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case strings.ContainsRune("áàäâ", r):
			b.WriteRune('a')
			dash = false
		case strings.ContainsRune("éèëê", r):
			b.WriteRune('e')
			dash = false
		case strings.ContainsRune("íìïî", r):
			b.WriteRune('i')
			dash = false
		case strings.ContainsRune("óòöô", r):
			b.WriteRune('o')
			dash = false
		case strings.ContainsRune("úùüû", r):
			b.WriteRune('u')
			dash = false
		case r == 'ñ':
			b.WriteRune('n')
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	id := strings.Trim(b.String(), "-")
	if id == "" {
		id = "rol"
	}
	if len(id) > 32 {
		id = strings.Trim(id[:32], "-")
	}
	return CustomPrefix + id
}

// cleanAreas keeps known areas with an access that opens something; it fails on anything unknown.
func cleanAreas(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for a, v := range in {
		if !knownArea(a) || (v != AccessNone && v != AccessRead && v != AccessWrite) {
			return nil, ErrBadArea
		}
		if v != AccessNone {
			out[a] = v
		}
	}
	return out, nil
}

// Roles lists the custom roles, in the order they were made.
func (s *Store) Roles() []CustomRole {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]CustomRole, len(s.roles))
	for i, r := range s.roles {
		out[i] = CustomRole{ID: r.ID, Name: r.Name, Areas: copyAreas(r.Areas)}
	}
	return out
}

func copyAreas(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// CustomRoleOf returns a custom role by id.
func (s *Store) CustomRoleOf(id string) (CustomRole, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if i := s.findRole(id); i >= 0 {
		r := s.roles[i]
		return CustomRole{ID: r.ID, Name: r.Name, Areas: copyAreas(r.Areas)}, true
	}
	return CustomRole{}, false
}

func (s *Store) findRole(id string) int {
	for i, r := range s.roles {
		if r.ID == id {
			return i
		}
	}
	return -1
}

// assignable reports whether an account may get this role: a fixed one or an existing custom one. Caller holds s.mu.
// CanAssign tells whether an account may be given this role: a fixed role or an existing custom one.
func (s *Store) CanAssign(role string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assignable(role)
}

func (s *Store) assignable(role string) bool {
	if strings.HasPrefix(role, CustomPrefix) {
		return s.findRole(role) >= 0
	}
	return ValidRole(role)
}

// PutRole creates a role (empty id) or changes one; it returns the role as stored. A change of rights ends the
// sessions of the accounts that have the role, so the new rights apply at once.
func (s *Store) PutRole(in CustomRole) (CustomRole, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return CustomRole{}, ErrBadRoleName
	}
	areas, err := cleanAreas(in.Areas)
	if err != nil {
		return CustomRole{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	for _, r := range s.roles {
		if r.ID != in.ID && strings.EqualFold(r.Name, name) {
			return CustomRole{}, ErrRoleExists
		}
	}
	if in.ID == "" {
		id := roleID(name)
		for n := 2; s.findRole(id) >= 0; n++ {
			id = roleID(name) + "-" + itoa(n)
		}
		r := CustomRole{ID: id, Name: name, Areas: areas}
		s.roles = append(s.roles, r)
		if err := s.save(); err != nil {
			s.roles = s.roles[:len(s.roles)-1]
			return CustomRole{}, err
		}
		return r, nil
	}
	i := s.findRole(in.ID)
	if i < 0 {
		return CustomRole{}, ErrNoRole
	}
	old := s.roles[i]
	s.roles[i] = CustomRole{ID: old.ID, Name: name, Areas: areas}
	for j := range s.accounts {
		if s.accounts[j].Role == old.ID {
			s.accounts[j].Epoch++
		}
	}
	if err := s.save(); err != nil {
		s.roles[i] = old
		return CustomRole{}, err
	}
	return s.roles[i], nil
}

// RemoveRole deletes a custom role no account has.
func (s *Store) RemoveRole(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i := s.findRole(id)
	if i < 0 {
		return ErrNoRole
	}
	for _, a := range s.accounts {
		if a.Role == id {
			return ErrRoleInUse
		}
	}
	old := s.roles
	s.roles = append(append([]CustomRole{}, s.roles[:i]...), s.roles[i+1:]...)
	if err := s.save(); err != nil {
		s.roles = old
		return err
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// areaRoutes maps API paths to areas; the longest prefix wins. A path in none of them is general (who am I, the
// agent's info, the day's summary): any custom role may read it and none may change it.
var areaRoutes = []struct{ prefix, area string }{
	{"/api/v1/iptv/subscribers/", "subscribers"},
	{"/api/v1/iptv/subscribers", "subscribers"},
	{"/api/v1/iptv/sites", "subscribers"},
	{"/api/v1/iptv/billing", "collections"},
	{"/api/v1/iptv/resellers", "collections"}, // credits are money
	{"/api/v1/iptv/devices", "devices"},
	{"/api/v1/iptv/availability", "devices"},
	{"/api/v1/iptv/quality", "quality"},
	{"/api/v1/iptv/alerts", "quality"},
	{"/api/v1/iptv/messages", "messages"},
	{"/api/v1/iptv/channels", "lineup"},
	{"/api/v1/iptv/categories", "lineup"},
	{"/api/v1/iptv/bouquets", "lineup"},
	{"/api/v1/iptv/packages", "lineup"},
	{"/api/v1/iptv/guide", "lineup"},
	{"/api/v1/iptv/logos", "lineup"},
	{"/api/v1/iptv/catalog", "lineup"},
	{"/api/v1/iptv/radios", "lineup"},
	{"/api/v1/iptv/blocks", "iptvSettings"},
	{"/api/v1/iptv/audience", "audience"},
	{"/api/v1/iptv/config", "iptvSettings"},
	{"/api/v1/iptv/argos", "iptvSettings"},
	{"/api/v1/iptv/app", "iptvSettings"},
	{"/api/v1/iptv/site-key", "iptvSettings"},
	{"/api/v1/iptv/sessions", "connections"},
	{"/api/v1/restream", "restream"},
	{"/api/v1/services", "services"},
	{"/api/v1/probe", "services"},
	{"/api/v1/slate", "services"},
	{"/api/v1/videos", "services"},
	{"/api/v1/mediamtx/paths", "channels"},
	{"/api/v1/multicast", "multicast"},
	{"/api/v1/dvb", "satellite"},
	{"/api/v1/softcam", "softcam"},
	{"/api/v1/play", "play"},
	{"/api/v1/gateway", "connections"},
	{"/api/v1/host", "system"},
	{"/api/v1/binaries", "system"},
	{"/api/v1/mediamtx/process", "system"},
	{"/api/v1/mediamtx/config", "system"},
	{"/api/v1/tunnels", "system"},
	{"/api/v1/audit", "audit"},
	{"/api/v1/radio", "radioStations"}, // the stations carry the passwords of their booths
}

// subscriberMoney are the parts of a subscriber that belong to collections, not to the subscriber's card.
var subscriberMoney = []string{"/billing", "/movements"}

// AreaOf returns the area an API path belongs to ("" for a general one).
func AreaOf(path string) string {
	best, area := 0, ""
	for _, r := range areaRoutes {
		if strings.HasPrefix(path, r.prefix) && len(r.prefix) > best {
			best, area = len(r.prefix), r.area
		}
	}
	if area == "subscribers" {
		for _, m := range subscriberMoney {
			if strings.HasSuffix(path, m) {
				return "collections"
			}
		}
	}
	return area
}

// CustomAllows decides for a custom role: need is the route's fixed minimum (admin-only routes stay closed), the
// path's area must be open, and changing needs write. A general path is readable by any custom role.
func CustomAllows(r CustomRole, need, method, path string) bool {
	if need == RoleAdmin {
		return false
	}
	write := method != http.MethodGet && method != http.MethodHead
	area := AreaOf(path)
	if area == "" {
		return !write
	}
	if area == "subscribers" && strings.Contains(path, "/lists") {
		write = true // the links of a line play it: reading them is as good as having its password
	}
	switch r.Areas[area] {
	case AccessWrite:
		return true
	case AccessRead:
		return !write
	}
	return false
}

// writeRoles replaces the stored custom roles inside a transaction.
func writeRoles(tx *sql.Tx, roles []CustomRole) error {
	if _, err := tx.Exec(`DELETE FROM roles`); err != nil {
		return err
	}
	for i, r := range roles {
		areas, _ := json.Marshal(r.Areas)
		if _, err := tx.Exec(`INSERT INTO roles (id, pos, name, areas) VALUES (?, ?, ?, ?)`, r.ID, i, r.Name, string(areas)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadRoles() ([]CustomRole, error) {
	rows, err := s.db.Query(`SELECT id, name, areas FROM roles ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustomRole
	for rows.Next() {
		var r CustomRole
		var areas string
		if err := rows.Scan(&r.ID, &r.Name, &areas); err != nil {
			return nil, err
		}
		r.Areas = map[string]string{}
		_ = json.Unmarshal([]byte(areas), &r.Areas)
		out = append(out, r)
	}
	return out, rows.Err()
}
