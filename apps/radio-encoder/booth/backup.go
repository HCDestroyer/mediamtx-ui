package booth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"nodo/radioenc/keep"
	"nodo/radioenc/playout"
)

// A backup is one file with the booth's settings and its automation's (library, carts, lists, clocks, events,
// advertising), to bring them back or take them to another computer. It carries the stations' passwords, which the
// outputs need. It leaves out what belongs to this computer: the tunnel's private key, the cloud booth's password,
// the remote control's phones and how the window behaves. The audio files and the broadcast log are not in it.

const (
	backupKind = "nodo-radio-cabina"
	backupMax  = 64 << 20
	// backupBefore is what the booth had before the last one restored.
	backupBefore = "cabina-antes.json"
)

// ErrOnAir refuses a restore that would cut the air.
var ErrOnAir = errors.New("take the booth off the air first")

// Backup is the file.
type Backup struct {
	Kind     string                     `json:"kind"`
	Version  string                     `json:"version"`
	Saved    time.Time                  `json:"saved"`
	Settings Settings                   `json:"settings"`
	Files    map[string]json.RawMessage `json:"files"`
	// Damaged are the files it could not read, and so left out.
	Damaged []string `json:"damaged,omitempty"`
}

// Backup gathers the booth's settings.
func (b *Booth) Backup() (Backup, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.backup()
}

// backup is Backup with b.mu held.
func (b *Booth) backup() (Backup, error) {
	v := Backup{Kind: backupKind, Version: b.version, Saved: time.Now(), Settings: b.set, Files: map[string]json.RawMessage{}}
	v.Settings.Login, v.Settings.Tunnel, v.Settings.Window, v.Settings.Remote, v.Settings.OnAir = nil, nil, nil, nil, false
	for _, name := range playout.SettingsFiles {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(b.path), name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			raw, err = playout.CheckSettingsFile(name, raw)
		}
		if err != nil { // the rest is still worth keeping
			v.Damaged = append(v.Damaged, name)
			continue
		}
		v.Files[name] = raw
	}
	return v, nil
}

// Restore puts a backup in place of what the booth has, which it keeps in cabina-antes.json.
func (b *Booth) Restore(raw []byte) error {
	var v Backup
	if json.Unmarshal(raw, &v) != nil || v.Kind != backupKind {
		return errors.New("that file is not a copy of a booth's settings")
	}
	if err := b.check(&v.Settings); err != nil {
		return fmt.Errorf("the copy's settings: %w", err)
	}
	files := map[string][]byte{}
	for _, name := range playout.SettingsFiles {
		if raw, ok := v.Files[name]; ok {
			clean, err := playout.CheckSettingsFile(name, raw)
			if err != nil {
				return fmt.Errorf("that file is not a copy of a booth's settings: %w", err)
			}
			files[name] = clean
		}
	}
	b.restoring.Lock()
	defer b.restoring.Unlock()

	b.mu.Lock()
	if b.onAir {
		b.mu.Unlock()
		return ErrOnAir
	}
	dir := filepath.Dir(b.path)
	if err := b.keepBefore(filepath.Join(dir, backupBefore)); err != nil {
		b.mu.Unlock()
		return err
	}
	// The engine and the automation stop: the automation would write its own files over the restored ones.
	if b.stop != nil {
		b.stop()
	}
	if b.eng != nil {
		b.eng.Stop()
		b.eng = nil
	}
	auto, lib := b.auto, b.lib
	b.auto = nil
	b.player.Store(nil)
	b.autoStop()
	b.mu.Unlock()
	if auto != nil { // without the lock: its loop asks the booth whether it is on the air
		auto.Close()
	}
	if lib != nil {
		lib.Close()
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	var err error
	for _, name := range playout.SettingsFiles {
		path := filepath.Join(dir, name)
		if data, ok := files[name]; ok {
			err = errors.Join(err, keep.Write(path, data))
		} else {
			err = errors.Join(err, keep.Remove(path))
		}
	}
	s := v.Settings
	s.Login, s.Tunnel, s.Window, s.Remote, s.OnAir = b.set.Login, b.set.Tunnel, b.set.Window, b.set.Remote, b.onAir
	if serr := b.save(s); serr == nil {
		b.set = s
	} else {
		err = errors.Join(err, serr)
	}
	ms := MonitorSettings{}
	if b.set.Monitor != nil {
		ms = *b.set.Monitor
	}
	b.mon.apply(ms)
	b.startAuto()
	b.restart()
	return err
}

func (b *Booth) keepBefore(path string) error {
	v, err := b.backup()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	for _, name := range v.Damaged { // as they are: someone may still get something out of them
		if raw, rerr := os.ReadFile(filepath.Join(filepath.Dir(path), name)); rerr == nil {
			_ = keep.Write(filepath.Join(filepath.Dir(path), name+".bad"), raw)
		}
	}
	return keep.Write(path, raw)
}

// backupAPI answers the copies; false for any other path.
func (s *Server) backupAPI(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/backup":
		v, err := s.b.Backup()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return true
		}
		part := ""
		if len(v.Damaged) > 0 {
			part = "-incompleta"
		}
		w.Header().Set("Content-Disposition", `attachment; filename="cabina-`+v.Saved.Format("2006-01-02")+part+`.json"`)
		writeJSON(w, v)
	case "POST /api/backup":
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, backupMax))
		if err == nil {
			err = s.b.Restore(raw)
		}
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, ErrOnAir) {
				code = http.StatusConflict
			}
			http.Error(w, err.Error(), code)
			return true
		}
		writeJSON(w, map[string]string{"before": filepath.Join(filepath.Dir(s.b.path), backupBefore)})
	default:
		return false
	}
	return true
}
