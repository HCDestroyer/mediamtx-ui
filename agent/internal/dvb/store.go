package dvb

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// File keeps the adapters in dvb.json inside the data directory.
type File struct {
	path string
	mu   sync.Mutex
}

type fileFormat struct {
	Version  int       `json:"version"`
	Adapters []Adapter `json:"adapters"`
}

// OpenFile prepares the file inside dir (which must exist).
func OpenFile(dir string) *File { return &File{path: filepath.Join(dir, "dvb.json")} }

// Load returns the saved adapters; a missing file means none yet.
func (f *File) Load() ([]Adapter, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v fileFormat
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", f.path, err)
	}
	return v.Adapters, nil
}

// Save replaces the file atomically.
func (f *File) Save(list []Adapter) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, err := json.MarshalIndent(fileFormat{Version: 1, Adapters: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), "dvb-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}
