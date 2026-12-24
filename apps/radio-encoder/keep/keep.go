// Package keep writes the booth's files so that a power cut never costs them: each one is on the disk whole before it
// takes the place of the one before, and a copy of the last good one waits next to it.
package keep

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// ErrDamaged is a file that cannot be read as what it is, and neither can its copy.
var ErrDamaged = errors.New("the file is damaged")

// Write puts data at path, readable only by this user, whole or not at all.
func Write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync() // else a power cut may keep the new name with nothing in it
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// Read gives the file at path to parse, and keeps a copy of a good one in path.bak. A damaged one is put aside in
// path.bad and its copy takes its place. With neither, parse's last answer comes in an ErrDamaged.
func Read(path string, parse func([]byte) error) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	bak := path + ".bak"
	last, berr := os.ReadFile(bak)
	bad := parse(raw)
	if bad == nil {
		if berr != nil || !bytes.Equal(last, raw) {
			_ = Write(bak, raw)
		}
		return nil
	}
	_ = Write(path+".bad", raw)
	if berr == nil && parse(last) == nil {
		log.Printf("%s was damaged (%v): its last copy takes its place", filepath.Base(path), bad)
		return Write(path, last)
	}
	return fmt.Errorf("%s: %w: %w", filepath.Base(path), ErrDamaged, bad)
}

// Remove deletes a file and its copy.
func Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	_ = os.Remove(path + ".bak")
	return err
}
