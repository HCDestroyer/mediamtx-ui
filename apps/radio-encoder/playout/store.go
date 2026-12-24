package playout

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"nodo/radioenc/keep"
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
	return keep.Write(path, raw)
}

// loadJSON reads what saveJSON wrote into v, which stays as it is when there is nothing good to read.
func loadJSON[T any](path string, v *T) {
	err := keep.Read(path, func(raw []byte) error {
		var got T
		if err := json.Unmarshal(raw, &got); err != nil {
			return err
		}
		*v = got
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("automation: %v", err)
	}
}

// cleanPath is a path as the library writes it, so the same file has one name however it was typed.
func cleanPath(path string) string {
	if path = strings.TrimSpace(path); path == "" || isOwn(path) {
		return path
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
