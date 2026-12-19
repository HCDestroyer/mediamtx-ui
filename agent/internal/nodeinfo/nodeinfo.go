// Package nodeinfo keeps the node's own name ("Hotel Centro", "Headend norte") in node.json in the data folder. The
// API sets and serves it; modules read it, so players and apps name the server after the node when they have no
// name of their own.
package nodeinfo

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	file = "node.json"
	// MaxName is the longest name, in characters.
	MaxName = 60
)

type doc struct {
	Name string `json:"name"`
}

var mu sync.Mutex

// Name is the saved name, empty when none was set or dir is empty.
func Name(dir string) string {
	if dir == "" {
		return ""
	}
	mu.Lock()
	defer mu.Unlock()
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return ""
	}
	var v doc
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.Name
}

// Clean trims the name and folds runs of blanks into one space; it refuses control characters and names longer than
// MaxName characters. An empty name clears it.
func Clean(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("el nombre no es texto válido")
	}
	for _, r := range raw {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "", errors.New("el nombre tiene caracteres no permitidos")
		}
	}
	name := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(name) > MaxName {
		return "", errors.New("el nombre admite hasta 60 caracteres")
	}
	return name, nil
}

// Save writes an already clean name (atomically: a reader sees the old name or the new one).
func Save(dir, name string) error {
	if dir == "" {
		return errors.New("no data folder")
	}
	b, _ := json.Marshal(doc{Name: name})
	mu.Lock()
	defer mu.Unlock()
	tmp, err := os.CreateTemp(dir, ".node-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, file))
}
