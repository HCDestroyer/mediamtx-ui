// What the client of a reseller's line types to get in: its user and its password.
package iptv

import (
	"fmt"
	"net/http"
	"strings"

	"nodo/agent/internal/httpx"
)

// SetUsername gives a subscriber another user; its password stays as it is.
func (s *Store) SetUsername(id int64, username string) error {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernameRE.MatchString(username) {
		return fmt.Errorf("%w: the user must be 4 to 32 of a-z 0-9 . _ -", ErrInvalid)
	}
	res, err := s.exec(`UPDATE subscribers SET username = ?, updated = ? WHERE id = ?`, username, s.now().Unix(), id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return fmt.Errorf("%w: user %s is taken", ErrExists, username)
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.forgetLogins()
	return nil
}

// myLineAccess changes the user of a line, its password or both, at once or not at all: what comes empty stays as it is.
func (m *Module) myLineAccess(w http.ResponseWriter, r *http.Request) {
	cur, ok := m.mineToChange(w, r)
	if !ok {
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 1<<12) {
		return
	}
	user := strings.ToLower(strings.TrimSpace(in.Username))
	if user == cur.Username { // a line migrated from another panel keeps its user, whatever its format
		user = ""
	}
	if user != "" && !usernameRE.MatchString(user) {
		httpx.WriteError(w, http.StatusBadRequest, "the user must be 4 to 32 of a-z 0-9 . _ -")
		return
	}
	if (in.Password != "" || in.Username == "") && !validPassword(in.Password) {
		httpx.WriteError(w, http.StatusBadRequest, "the password must be 8 to 64 printable characters without spaces")
		return
	}
	var err error
	switch {
	case in.Password != "":
		err = m.store.SetPassword(cur.ID, user, in.Password, false)
	case user != "":
		err = m.store.SetUsername(cur.ID, user)
	default:
		w.WriteHeader(http.StatusNoContent) // it has that user already
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	m.screens.kick(cur.ID)
	w.WriteHeader(http.StatusNoContent)
}
