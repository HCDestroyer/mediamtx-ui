package booth

import (
	"errors"
	"net/http"
)

// WindowSettings are the booth window's own, kept with the booth's settings.
type WindowSettings struct {
	// CloseExits makes the window's X end the program; otherwise it goes to the notification area and stays on
	// the air.
	CloseExits bool `json:"closeExits,omitempty"`
}

// Host is the computer the window runs on, as far as the settings page changes it.
type Host interface {
	// Autostart says whether the booth opens with the session.
	Autostart() bool
	SetAutostart(on bool) error
	// Downloads is the person's downloads folder.
	Downloads() string
	// MarkDownloaded tells the system that a file came from the network, so it asks before running it.
	MarkDownloaded(path string)
	// ShowFile opens a file's folder with the file chosen.
	ShowFile(path string) error
}

// WindowView is the window's settings as the page shows them.
type WindowView struct {
	Supported  bool `json:"supported"` // false in the cloud booth
	CloseExits bool `json:"closeExits"`
	Autostart  bool `json:"autostart"`
}

// SetHost tells the booth it runs in a window on this computer. Call it before serving.
func (b *Booth) SetHost(h Host) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.host = h
}

// Window is the window's settings.
func (b *Booth) Window() WindowView {
	b.mu.Lock()
	h, w := b.host, b.set.Window
	b.mu.Unlock()
	v := WindowView{Supported: h != nil}
	if w != nil {
		v.CloseExits = w.CloseExits
	}
	if h != nil {
		v.Autostart = h.Autostart()
	}
	return v
}

// SetWindow changes them.
func (b *Booth) SetWindow(closeExits, autostart bool) error {
	b.mu.Lock()
	h := b.host
	b.mu.Unlock()
	if h == nil {
		return errors.New("this booth has no window")
	}
	if h.Autostart() != autostart {
		if err := h.SetAutostart(autostart); err != nil {
			return err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.set
	s.Window = &WindowSettings{CloseExits: closeExits}
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	return nil
}

// Live says whether some server is taking the booth's sound: put on the air, it may still be connecting or cut off.
func (b *Booth) Live() bool {
	b.mu.Lock()
	e, on := b.eng, b.onAir
	b.mu.Unlock()
	return on && e != nil && e.Live()
}

// OnAir says whether the booth was put on the air; Live, whether it got there.
func (b *Booth) OnAir() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.onAir
}

// hostAPI answers the window's settings and the cloud booth's password change; false for any other path.
func (s *Server) hostAPI(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/window":
		writeJSON(w, s.b.Window())
	case "PUT /api/window":
		var v WindowView
		if !readJSON(w, r, &v) {
			return true
		}
		if err := s.b.SetWindow(v.CloseExits, v.Autostart); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return true
		}
		writeJSON(w, s.b.Window())
	case "POST /api/password":
		s.changePassword(w, r)
	default:
		return false
	}
	return true
}

// changePassword sets another password for the cloud booth, given the current one, and ends the other sessions.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	if !s.cloud {
		http.NotFound(w, r)
		return
	}
	var v struct{ Current, Password string }
	if !readJSON(w, r, &v) {
		return
	}
	if !s.rightPassword(w, r, v.Current, http.StatusForbidden) {
		return
	}
	if err := s.b.SetPassword(v.Password); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.sessions = map[string]session{}
	s.mu.Unlock()
	s.startSession(w, r, s.b.login())
	writeJSON(w, map[string]bool{"ok": true})
}
