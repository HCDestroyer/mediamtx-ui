package booth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
)

const loginRounds = 210000

// Login is a stored password: PBKDF2-SHA256 with its own salt.
type Login struct {
	Salt string `json:"salt"`
	Hash string `json:"hash"`
}

func newLogin(password string) (*Login, error) {
	if len(password) < 8 {
		return nil, errors.New("the password needs at least 8 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	h, err := pbkdf2.Key(sha256.New, password, salt, loginRounds, 32)
	if err != nil {
		return nil, err
	}
	return &Login{Salt: hex.EncodeToString(salt), Hash: hex.EncodeToString(h)}, nil
}

func (l *Login) matches(password string) bool {
	if l == nil {
		return false
	}
	salt, err1 := hex.DecodeString(l.Salt)
	want, err2 := hex.DecodeString(l.Hash)
	if err1 != nil || err2 != nil {
		return false
	}
	h, err := pbkdf2.Key(sha256.New, password, salt, loginRounds, len(want))
	return err == nil && subtle.ConstantTimeCompare(h, want) == 1
}

// SetPassword sets the cloud booth's password.
func (b *Booth) SetPassword(password string) error {
	l, err := newLogin(password)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.Login = l
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	return nil
}

// HasPassword says whether the cloud booth has a password.
func (b *Booth) HasPassword() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.set.Login != nil
}

// login is the cloud booth's password now, also when the command changed it a moment ago.
func (b *Booth) login() Login {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, err := os.Stat(b.path); err == nil && (!st.ModTime().Equal(b.loginMod) || st.Size() != b.loginSize) {
		b.readLogin()
		b.loginMod, b.loginSize = st.ModTime(), st.Size()
	}
	if b.set.Login == nil {
		return Login{}
	}
	return *b.set.Login
}

func (b *Booth) checkPassword(password string) bool {
	b.mu.Lock()
	b.readLogin()
	l := b.set.Login
	b.mu.Unlock()
	return l.matches(password)
}

// readLogin takes the password of the settings file, which the password command changes while the booth runs. b.mu is
// held.
func (b *Booth) readLogin() {
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return
	}
	var v struct{ Login *Login }
	if json.Unmarshal(raw, &v) == nil && v.Login != nil && (b.set.Login == nil || *v.Login != *b.set.Login) {
		b.set.Login = v.Login
	}
}
