package playout

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// newID makes an id with a letter that says what it is.
func newID(kind string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return kind + hex.EncodeToString(b)
}

// saveJSON writes v at path, whole or not at all.
func saveJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadJSON(path string, v any) {
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, v)
	}
}

// cleanPath is a path as the library writes it, so the same file has one name however it was typed.
func cleanPath(path string) string {
	if path = strings.TrimSpace(path); path == "" {
		return ""
	}
	return filepath.Clean(path)
}

// learn reads in the background the files kept outside the library: their names for the pages, and their measure
// when they will go on the air on their own.
func (p *Player) learn(paths []string, measure bool) {
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		for _, path := range paths {
			if p.ctx.Err() != nil {
				return
			}
			if t, err := p.resolve(path); err == nil && measure {
				p.mu.Lock()
				p.measureLocked(t)
				p.mu.Unlock()
			}
		}
	}()
}

// checkFile wants a file at path. One that was already there is taken as it is: its disk may be away for a while.
func checkFile(path string, known map[string]bool) error {
	st, err := os.Stat(path)
	if err == nil && !st.IsDir() || err != nil && path != "" && known[path] {
		return nil
	}
	return errors.New("no file at " + path)
}
