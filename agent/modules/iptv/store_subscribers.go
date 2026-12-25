// Subscribers: accounts, their login, their access and their device defaults.
package iptv

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ---- subscribers ----

const subscriberCols = `id, username, name, contact, zone, note, kind, state, overdue, COALESCE(package_id, 0), screens, expires_at,
	COALESCE(argos_service, ''), argos_client, argos_company, version, created, updated, first_login, last_seen, last_ip, access,
	device_mode, device_delivery, device_fallback, owner, trial, paused`

func scanSubscriber(sc interface{ Scan(...any) error }) (Subscriber, error) {
	var v Subscriber
	var overdue, trial, paused int
	err := sc.Scan(&v.ID, &v.Username, &v.Name, &v.Contact, &v.Zone, &v.Note, &v.Kind, &v.State, &overdue, &v.PackageID, &v.Screens,
		&v.ExpiresAt, &v.ArgosService, &v.ArgosClient, &v.ArgosCompany, &v.Version, &v.Created, &v.Updated, &v.FirstLogin, &v.LastSeen, &v.LastIP, &v.Access,
		&v.Defaults.Mode, &v.Defaults.Delivery, &v.Defaults.Fallback, &v.Owner, &trial, &paused)
	v.Overdue, v.Trial, v.Paused = overdue == 1, trial == 1, paused == 1
	return v, err
}

// SubscriberFilter narrows the list of subscribers.
type SubscriberFilter struct {
	Query string // in the user, name, contact or Argos service
	State string
	Owner string // only the lines of this reseller
	// Holder is the operator's filter: a reseller's user, HolderOperator (the operator's own lines) or
	// HolderResellers (any reseller's); empty for all.
	Holder string
	Limit  int
}

// The special values of SubscriberFilter.Holder; '@' is never in a panel user.
const (
	HolderOperator  = "@operador"
	HolderResellers = "@revendedores"
)

// Subscribers lists subscribers, newest first.
func (s *Store) Subscribers(f SubscriberFilter) ([]Subscriber, error) {
	q := `SELECT ` + subscriberCols + ` FROM subscribers WHERE 1 = 1`
	var args []any
	if f.Query != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(f.Query, "%", ""), "_", "") + "%"
		q += ` AND (username LIKE ? OR name LIKE ? OR contact LIKE ? OR argos_service LIKE ?)`
		args = append(args, like, like, like, like)
	}
	if f.State != "" {
		q += ` AND state = ?`
		args = append(args, f.State)
	}
	if f.Owner != "" {
		q += ` AND owner = ?`
		args = append(args, f.Owner)
	}
	switch f.Holder {
	case "":
	case HolderOperator:
		q += ` AND owner = ''`
	case HolderResellers:
		q += ` AND owner != ''`
	default:
		q += ` AND owner = ?`
		args = append(args, f.Holder)
	}
	if f.Limit <= 0 || f.Limit > 5000 {
		f.Limit = 500
	}
	q += fmt.Sprintf(` ORDER BY id DESC LIMIT %d`, f.Limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := []Subscriber{}
	for rows.Next() {
		v, err := scanSubscriber(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	rows.Close()
	for i := range out {
		if out[i].Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM subscriber_bouquets WHERE subscriber_id = ? ORDER BY bouquet_id`, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) subscriberWhere(where string, arg any) (Subscriber, error) {
	v, err := scanSubscriber(s.db.QueryRow(`SELECT `+subscriberCols+` FROM subscribers WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM subscriber_bouquets WHERE subscriber_id = ? ORDER BY bouquet_id`, v.ID)
	return v, err
}

// Subscriber returns one subscriber.
func (s *Store) Subscriber(id int64) (Subscriber, error) { return s.subscriberWhere(`id = ?`, id) }

// SubscriberByArgos returns the subscriber linked to an Argos service.
func (s *Store) SubscriberByArgos(service string) (Subscriber, error) {
	return s.subscriberWhere(`argos_service = ?`, service)
}

func validState(st string) bool {
	return st == StatePending || st == StateActive || st == StateCut || st == StateGone
}

func normalizeSubscriber(v *Subscriber) error {
	v.Username = strings.ToLower(strings.TrimSpace(v.Username))
	v.Name, v.Contact, v.Zone, v.Note = clean(v.Name, 120), clean(v.Contact, 120), clean(v.Zone, 80), clean(v.Note, 500)
	v.ArgosService, v.ArgosClient, v.ArgosCompany = clean(v.ArgosService, 64), clean(v.ArgosClient, 64), clean(v.ArgosCompany, 64)
	if v.Kind == "" {
		v.Kind = KindHome
	}
	if v.Kind != KindHome && v.Kind != KindSite {
		return fmt.Errorf("%w: kind must be hogar or sitio", ErrInvalid)
	}
	if v.Access != AccessAuto && v.Access != AccessFiber && v.Access != AccessWireless {
		return fmt.Errorf("%w: access must be fibra, inalambrico or empty", ErrInvalid)
	}
	if v.State == "" {
		v.State = StateActive
	}
	if !validState(v.State) {
		return fmt.Errorf("%w: state must be pendiente, activo, corte or baja", ErrInvalid)
	}
	if v.Screens < 0 || v.Screens > 500 {
		return fmt.Errorf("%w: screens must be 0 to 500", ErrInvalid)
	}
	if v.Bouquets == nil {
		v.Bouquets = []int64{}
	}
	v.Bouquets = dedup(v.Bouquets)
	return nil
}

func hash(pw string) (salt, sum []byte, err error) {
	salt = make([]byte, 16)
	if _, err = rand.Read(salt); err != nil {
		return nil, nil, err
	}
	sum, err = pbkdf2.Key(sha256.New, pw, salt, passwordIterations, 32)
	return salt, sum, err
}

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// CreateSubscriber adds a subscriber; v.Password is required. strict checks the user and password against the format
// agreed with Argos; the importer of lines from another panel passes false and only rejects what cannot work.
func (s *Store) CreateSubscriber(v Subscriber, strict bool) (Subscriber, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if v, err = s.createSubscriberTx(tx, v, strict); err != nil {
		return v, err
	}
	return v, s.commit(tx)
}

// createSubscriberTx is CreateSubscriber inside a transaction the caller commits (a reseller's sale pays with it).
func (s *Store) createSubscriberTx(tx *sql.Tx, v Subscriber, strict bool) (Subscriber, error) {
	if err := normalizeSubscriber(&v); err != nil {
		return v, err
	}
	if strict {
		if !usernameRE.MatchString(v.Username) {
			return v, fmt.Errorf("%w: the user must be 4 to 32 of a-z 0-9 . _ -", ErrInvalid)
		}
		if !validPassword(v.Password) {
			return v, fmt.Errorf("%w: the password must be 8 to 64 printable characters without spaces", ErrInvalid)
		}
	} else if !validImported(v.Username) || v.Password == "" || len(v.Password) > 128 {
		return v, fmt.Errorf("%w: user %q or its password cannot be used", ErrInvalid, v.Username)
	}
	salt, sum, err := hash(v.Password)
	if err != nil {
		return v, err
	}
	v.Password = ""
	now := s.now().Unix()
	v.Created, v.Updated = now, now
	if err := s.checkBouquets(tx, v.Bouquets); err != nil {
		return v, err
	}
	var pkg any
	if v.PackageID != 0 {
		pkg = v.PackageID
	}
	res, err := tx.Exec(`INSERT INTO subscribers(username, salt, iterations, hash, name, contact, zone, note, kind, state, overdue, package_id,
		screens, expires_at, argos_service, argos_client, argos_company, version, created, updated, access, owner) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.Username, salt, passwordIterations, sum, v.Name, v.Contact, v.Zone, v.Note, v.Kind, v.State, b2i(v.Overdue), pkg,
		v.Screens, v.ExpiresAt, nullable(v.ArgosService), v.ArgosClient, v.ArgosCompany, v.Version, v.Created, v.Updated, v.Access, v.Owner)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "subscribers.username"):
			return v, fmt.Errorf("%w: user %s is taken", ErrExists, v.Username)
		case strings.Contains(msg, "subscribers.argos_service"):
			return v, fmt.Errorf("%w: Argos service %s is linked already", ErrExists, v.ArgosService)
		case strings.Contains(msg, "FOREIGN KEY"):
			return v, fmt.Errorf("%w: the package does not exist", ErrInvalid)
		}
		return v, err
	}
	v.ID, _ = res.LastInsertId()
	for _, b := range v.Bouquets {
		if _, err := tx.Exec(`INSERT INTO subscriber_bouquets(subscriber_id, bouquet_id) VALUES(?, ?)`, v.ID, b); err != nil {
			return v, err
		}
	}
	return v, nil
}

// validImported accepts the users of other panels: no spaces, slashes or control characters (they go in URL paths).
func validImported(u string) bool {
	if u == "" || len(u) > 64 {
		return false
	}
	for _, r := range u {
		if r <= ' ' || r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' || r == 0x7f {
			return false
		}
	}
	return true
}

// UpdateSubscriber replaces the data of a subscriber (not its user, password or login history). With a version
// (Argos), a version not newer than the stored one changes nothing and reports ErrStaleUpdate.
func (s *Store) UpdateSubscriber(v Subscriber) (Subscriber, error) {
	cur, err := s.Subscriber(v.ID)
	if err != nil {
		return v, err
	}
	if err := normalizeSubscriber(&v); err != nil {
		return v, err
	}
	if v.Version != 0 && v.Version <= cur.Version {
		return cur, ErrStaleUpdate
	}
	if v.Version == 0 {
		v.Version = cur.Version
	}
	v.Username, v.Created, v.FirstLogin, v.LastSeen, v.LastIP = cur.Username, cur.Created, cur.FirstLogin, cur.LastSeen, cur.LastIP
	v.Password = ""
	v.Updated = s.now().Unix()
	// Saving a line that is cut already does not change whose cut it is; PauseLine is the only way to make it the
	// reseller's.
	v.Paused = v.State == StateCut && cur.State == StateCut && cur.Paused
	tx, err := s.db.Begin()
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if err := s.checkBouquets(tx, v.Bouquets); err != nil {
		return v, err
	}
	var pkg any
	if v.PackageID != 0 {
		pkg = v.PackageID
	}
	if _, err := tx.Exec(`UPDATE subscribers SET name = ?, contact = ?, zone = ?, note = ?, kind = ?, state = ?, overdue = ?, package_id = ?,
		screens = ?, expires_at = ?, argos_service = ?, argos_client = ?, argos_company = ?, version = ?, updated = ?, access = ?, paused = ? WHERE id = ?`,
		v.Name, v.Contact, v.Zone, v.Note, v.Kind, v.State, b2i(v.Overdue), pkg, v.Screens, v.ExpiresAt,
		nullable(v.ArgosService), v.ArgosClient, v.ArgosCompany, v.Version, v.Updated, v.Access, b2i(v.Paused), v.ID); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return v, fmt.Errorf("%w: the package does not exist", ErrInvalid)
		}
		if strings.Contains(err.Error(), "UNIQUE") {
			return v, fmt.Errorf("%w: Argos service %s is linked already", ErrExists, v.ArgosService)
		}
		return v, err
	}
	if _, err := tx.Exec(`DELETE FROM subscriber_bouquets WHERE subscriber_id = ?`, v.ID); err != nil {
		return v, err
	}
	for _, b := range v.Bouquets {
		if _, err := tx.Exec(`INSERT INTO subscriber_bouquets(subscriber_id, bouquet_id) VALUES(?, ?)`, v.ID, b); err != nil {
			return v, err
		}
	}
	if err := s.commit(tx); err != nil {
		return v, err
	}
	s.forgetLogins()
	return v, nil
}

// PauseLine marks the cut of a line as its reseller's own.
func (s *Store) PauseLine(id int64) error {
	_, err := s.exec(`UPDATE subscribers SET paused = 1 WHERE id = ? AND state = ?`, id, StateCut)
	return err
}

// SetPassword gives a subscriber a new password (and, when the user changes, a new user too: Argos may restore
// credentials with another user). strict applies the contract's format.
func (s *Store) SetPassword(id int64, username, pw string, strict bool) error {
	cur, err := s.Subscriber(id)
	if err != nil {
		return err
	}
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		username = cur.Username
	}
	if strict && (!usernameRE.MatchString(username) || !validPassword(pw)) {
		return fmt.Errorf("%w: user or password out of format", ErrInvalid)
	}
	if !strict && (!validImported(username) || pw == "") {
		return fmt.Errorf("%w: user or password cannot be used", ErrInvalid)
	}
	salt, sum, err := hash(pw)
	if err != nil {
		return err
	}
	_, err = s.exec(`UPDATE subscribers SET username = ?, salt = ?, iterations = ?, hash = ?, updated = ? WHERE id = ?`,
		username, salt, passwordIterations, sum, s.now().Unix(), id)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return fmt.Errorf("%w: user %s is taken", ErrExists, username)
	}
	s.forgetLogins()
	return err
}

// DeleteSubscriber removes a subscriber.
func (s *Store) DeleteSubscriber(id int64) error {
	res, err := s.exec(`DELETE FROM subscribers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.forgetLogins()
	return nil
}

// Remembered is the subscriber of a user and password that were right a few minutes ago.
func (s *Store) Remembered(username, pw string) (Subscriber, bool) {
	key := loginKey(username, pw)
	s.mu.Lock()
	c, ok := s.logins[key]
	s.mu.Unlock()
	if !ok || !s.now().Before(c.expires) {
		return Subscriber{}, false
	}
	sub, err := s.Subscriber(c.id)
	return sub, err == nil
}

func loginKey(username, pw string) [32]byte {
	return sha256.Sum256([]byte(strings.ToLower(username) + "\x00" + pw))
}

// Login checks a user and password. A good pair is remembered for a few minutes, since players repeat it with every
// request. It does not look at the state: the caller decides what each state may do.
func (s *Store) Login(username, pw string) (Subscriber, error) {
	if sub, ok := s.Remembered(username, pw); ok {
		return sub, nil
	}
	key, now := loginKey(username, pw), s.now()
	var id int64
	var salt, sum []byte
	var iter int
	var listKey string
	err := s.db.QueryRow(`SELECT id, salt, iterations, hash, list_key FROM subscribers WHERE username = ?`, strings.ToLower(username)).Scan(&id, &salt, &iter, &sum, &listKey)
	if errors.Is(err, sql.ErrNoRows) {
		_, _ = derive(pw, make([]byte, 16), passwordIterations, 32) // same time as a wrong password
		return Subscriber{}, ErrBadLogin
	}
	if err != nil {
		return Subscriber{}, err
	}
	// The list key stands in for the password in a downloaded playlist (lists.go); it never opens anything else.
	if !(listKey != "" && strings.HasPrefix(pw, listKeyPrefix) && subtle.ConstantTimeCompare([]byte(pw), []byte(listKey)) == 1) {
		got, err := derive(pw, salt, iter, len(sum))
		if err != nil || subtle.ConstantTimeCompare(got, sum) != 1 {
			return Subscriber{}, ErrBadLogin
		}
	}
	s.mu.Lock()
	if len(s.logins) > 20000 {
		clear(s.logins)
	}
	s.logins[key] = cachedLogin{id: id, expires: now.Add(loginCacheFor)}
	s.mu.Unlock()
	return s.Subscriber(id)
}

// derive is the slow half of checking a password, a few at a time (see hashing).
func derive(pw string, salt []byte, iter, size int) ([]byte, error) {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return pbkdf2.Key(sha256.New, pw, salt, iter, size)
}

// Seen records that a subscriber used the service from ip; it reports true on the first login ever.
func (s *Store) Seen(id int64, ip string) (first bool, err error) {
	now := s.now().Unix()
	// Not through exec: nothing a TV shows changes, and every TV would look again for each request of any player.
	res, err := s.db.Exec(`UPDATE subscribers SET first_login = ? WHERE id = ? AND first_login = 0`, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	_, err = s.db.Exec(`UPDATE subscribers SET last_seen = ?, last_ip = ? WHERE id = ?`, now, ip, id)
	return n == 1, err
}

// Access is what a subscriber may watch: the channels of its package's bouquets and its own, in bouquet order.
type Access struct {
	Channels []string // service ids, in order, without repeats
	Screens  int      // streams at the same time
}

// AccessOf computes what a subscriber may watch.
func (s *Store) AccessOf(v Subscriber) (Access, error) {
	bouquets := append([]int64(nil), v.Bouquets...)
	screens := v.Screens
	if v.PackageID != 0 {
		p, err := s.Package(v.PackageID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Access{}, err
		}
		if err == nil && p.Active {
			bouquets = append(p.Bouquets, bouquets...)
			if screens == 0 {
				screens = p.Screens
			}
		}
	}
	if screens == 0 {
		screens = 1
	}
	if v.Kind == KindSite {
		// A hotel's streams are counted per room: one per TV, however many screens the package says.
		screens = max(screens, s.siteRooms(v.ID))
	}
	all, err := s.Bouquets()
	if err != nil {
		return Access{}, err
	}
	byID := map[int64]Bouquet{}
	for _, b := range all {
		byID[b.ID] = b
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range dedup(bouquets) {
		for _, svc := range byID[id].Channels {
			if !seen[svc] {
				seen[svc] = true
				out = append(out, svc)
			}
		}
	}
	return Access{Channels: out, Screens: screens}, nil
}

// CanWatch reports whether the state lets the subscriber watch now.
func (s *Store) CanWatch(v Subscriber) bool {
	if v.State != StateActive {
		return false
	}
	return v.ExpiresAt == 0 || s.now().Unix() < v.ExpiresAt
}

// sortCategories orders ids by the categories' order, unknown ones last.
func sortCategories(ids []int64, cats []Category) {
	pos := map[int64]int{}
	for i, c := range cats {
		pos[c.ID] = i
	}
	sort.SliceStable(ids, func(i, j int) bool {
		pi, oki := pos[ids[i]]
		pj, okj := pos[ids[j]]
		if oki != okj {
			return oki
		}
		return pi < pj
	})
}

// SetDeviceDefaults stores how the subscriber's devices start (panel only: Argos does not send it, and its updates
// leave it alone).
func (s *Store) SetDeviceDefaults(id int64, d DeviceDefaults) (Subscriber, error) {
	if d.Mode != "" && d.Mode != ModeSTB && d.Mode != ModeApp {
		return Subscriber{}, fmt.Errorf("%w: the mode is stb, app or empty", ErrInvalid)
	}
	probe := Device{Kind: "otro"}
	for _, x := range []string{d.Delivery, d.Fallback} {
		if x != "" && !canDeliver(probe, x) {
			return Subscriber{}, fmt.Errorf("%w: unknown delivery %q", ErrInvalid, x)
		}
	}
	if d.Delivery == "" || d.Fallback == d.Delivery {
		d.Fallback = ""
	}
	res, err := s.exec(`UPDATE subscribers SET device_mode = ?, device_delivery = ?, device_fallback = ? WHERE id = ?`, d.Mode, d.Delivery, d.Fallback, id)
	if err != nil {
		return Subscriber{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Subscriber{}, ErrNotFound
	}
	return s.Subscriber(id)
}
