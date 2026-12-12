package softcam

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Setting is one server as saved. The password and the key are secrets: they live only in this file (mode 0600) and
// are never sent back by the API.
type Setting struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	Key      string `json:"key,omitempty"` // 28 hex characters
}

// Public is a Setting without its secrets, for the API.
type Public struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	HasPassword bool   `json:"hasPassword"`
	HasKey      bool   `json:"hasKey"`
}

// Store keeps the servers in <dir>/softcam.json.
type Store struct {
	mu   sync.Mutex
	path string
	list []Setting
}

const maxServers = 4

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// OpenStore reads the file if there is one.
func OpenStore(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "softcam.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Servers []Setting `json:"servers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("softcam.json: %w", err)
	}
	s.list = f.Servers
	return s, nil
}

// Public lists the servers without secrets.
func (s *Store) Public() []Public {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Public, 0, len(s.list))
	for _, v := range s.list {
		out = append(out, Public{ID: v.ID, Name: v.Name, Host: v.Host, Port: v.Port, User: v.User, HasPassword: v.Password != "", HasKey: v.Key != ""})
	}
	return out
}

// Settings returns a copy of the saved servers including their secrets, for a backup of the whole node. It must
// only reach an administrator who asked for the secrets.
func (s *Store) Settings() []Setting {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Setting{}, s.list...)
}

// Servers converts the settings to what the clients need.
func (s *Store) Servers() []Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Server, 0, len(s.list))
	for _, v := range s.list {
		var key [14]byte
		b, _ := hex.DecodeString(v.Key)
		copy(key[:], b)
		name := v.Name
		if name == "" {
			name = v.ID
		}
		out = append(out, Server{ID: v.ID, Name: name, Host: v.Host, Port: v.Port, User: v.User, Password: v.Password, Key: key})
	}
	return out
}

// Validate checks a list the way Replace would, without saving it.
func (s *Store) Validate(next []Setting) error {
	_, err := s.prepare(next)
	return err
}

// prepare validates the list and returns it with the kept secrets and defaults filled in. A server that already exists keeps its password or key when the new entry
// leaves them empty; a new server without a key gets the common default key.
func (s *Store) prepare(next []Setting) ([]Setting, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(next) > maxServers {
		return nil, fmt.Errorf("at most %d servers", maxServers)
	}
	old := map[string]Setting{}
	for _, v := range s.list {
		old[v.ID] = v
	}
	seen := map[string]bool{}
	out := make([]Setting, 0, len(next))
	for _, v := range next {
		v.ID = strings.TrimSpace(v.ID)
		v.Host = strings.TrimSpace(v.Host)
		v.User = strings.TrimSpace(v.User)
		v.Key = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v.Key), " ", ""))
		if !idRe.MatchString(v.ID) {
			return nil, fmt.Errorf("server id %q: use lowercase letters, digits, - and _", v.ID)
		}
		if seen[v.ID] {
			return nil, fmt.Errorf("server id %q is repeated", v.ID)
		}
		seen[v.ID] = true
		if v.Host == "" || strings.ContainsAny(v.Host, " /\\") {
			return nil, fmt.Errorf("server %s: the host is empty or invalid", v.ID)
		}
		if v.Port < 1 || v.Port > 65535 {
			return nil, fmt.Errorf("server %s: the port must be between 1 and 65535", v.ID)
		}
		if v.User == "" {
			return nil, fmt.Errorf("server %s: the user is empty", v.ID)
		}
		prev, had := old[v.ID]
		if v.Password == "" && had {
			v.Password = prev.Password
		}
		if v.Password == "" {
			return nil, fmt.Errorf("server %s: the password is empty", v.ID)
		}
		if v.Key == "" && had {
			v.Key = prev.Key
		}
		if v.Key == "" {
			v.Key = defaultKeyHex
		}
		if b, err := hex.DecodeString(v.Key); err != nil || len(b) != 14 {
			return nil, fmt.Errorf("server %s: the DES key must be 28 hexadecimal characters", v.ID)
		}
		out = append(out, v)
	}
	return out, nil
}

// Replace validates and saves the list. A server that already exists keeps its password or key when the new entry
// leaves them empty; a new server without a key gets the common default key.
func (s *Store) Replace(next []Setting) error {
	out, err := s.prepare(next)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(struct {
		Servers []Setting `json:"servers"`
	}{out}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	s.list = out
	return nil
}
