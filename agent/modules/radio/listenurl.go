package radio

import (
	"crypto/rand"
	"net/http"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"nodo/agent/internal/httpx"
)

// Listeners reach a station at /<name>-<key>: the key is random (80 bits), so a station's address cannot be guessed
// from its mount point or its name, and the name is only there for people (it may change: the key alone finds the
// station). Sources keep using the mount point with their password. A station may also take listeners at its short
// address /<mount> (ShortURL); stations made before the key existed keep it on, so their players do not break.

const keyLen = 16

// newKey is a listener key: lowercase base32, easy to read and to type.
func newKey() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	b := make([]byte, keyLen)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[b[i]&31]
	}
	return string(b)
}

// slug is the readable part of an address: lowercase letters and digits, accents dropped, the rest as dashes.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r): // an accent mark: «canción» is «cancion»
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "radio"
	}
	return out
}

// listenPath is where listeners play a station.
func listenPath(s Station) string {
	name := s.Name
	if name == "" {
		name = s.ID
	}
	return "/" + slug(name) + "-" + s.Key
}

// outputPath is where listeners play one of the station's outputs.
func outputPath(s Station, o Output) string {
	name := s.Name
	if name == "" {
		name = s.ID
	}
	return "/" + slug(name+" "+o.Codec+" "+itoa(o.Kbps)) + "-" + o.Key
}

func itoa(n int) string {
	if n <= 0 {
		return ""
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

// ensureKeysLocked gives a key to every station and output without one. A station that had none (made before the
// keys) keeps its short address for its players. It says whether something changed.
func (m *Module) ensureKeysLocked() bool {
	changed := false
	for i := range m.st.Stations {
		s := &m.st.Stations[i]
		if s.Key == "" {
			s.Key, s.ShortURL, changed = newKey(), true, true
		}
		for j := range s.Outputs {
			if s.Outputs[j].Key == "" {
				s.Outputs[j].Key, changed = newKey(), true
			}
		}
	}
	return changed
}

// keepKeys carries the keys of a station being changed over to its new version; new outputs get their own.
func keepKeys(s *Station, old Station) {
	s.Key = old.Key
	keys := map[string]string{}
	for _, o := range old.Outputs {
		keys[o.ID] = o.Key
	}
	for i := range s.Outputs {
		if k := keys[s.Outputs[i].ID]; k != "" {
			s.Outputs[i].Key = k
		} else {
			s.Outputs[i].Key = newKey()
		}
	}
}

// freshKeys gives a new station its keys (whatever the request sent).
func freshKeys(s *Station) {
	s.Key = newKey()
	for i := range s.Outputs {
		s.Outputs[i].Key = newKey()
	}
}

// listenLookup finds what a listener asked for: /<name>-<key> (of a station or an output), or the short address
// of a station that keeps it. id is the mount point to serve.
func (m *Module) listenLookup(path string) (Station, *mount, bool) {
	p := strings.TrimPrefix(path, "/")
	id := ""
	m.mu.Lock()
	if i := strings.LastIndexByte(p, '-'); i >= 0 && len(p)-i-1 == keyLen {
		key := p[i+1:]
		for _, s := range m.st.Stations {
			if s.Key == key {
				id = s.ID
			}
			for _, o := range s.Outputs {
				if o.Key == key {
					id = o.ID
				}
			}
		}
	}
	if id == "" {
		if _, s := m.stationLocked(p); s != nil && s.ShortURL {
			id = p
		} else if _, s := m.stationLocked(m.outputs[p]); s != nil && s.ShortURL {
			id = p
		}
	}
	m.mu.Unlock()
	if id == "" {
		return Station{}, nil, false
	}
	return m.lookup(id)
}

// listenPathOf is the listeners' address of a mount point (a station or an output).
func (m *Module) listenPathOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.st.Stations {
		if s.ID == id {
			return listenPath(s)
		}
		for _, o := range s.Outputs {
			if o.ID == id {
				return outputPath(s, o)
			}
		}
	}
	return "/" + id
}

// rekeyStation gives a station new listener addresses (its old ones stop working at once), when one leaked.
func (m *Module) rekeyStation(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	i, s := m.stationLocked(r.PathValue("id"))
	if s == nil {
		m.mu.Unlock()
		fail(w, ErrNotFound)
		return
	}
	prev := *s
	next := prev
	next.Outputs = append([]Output(nil), prev.Outputs...)
	freshKeys(&next)
	m.st.Stations[i] = next
	if err := m.save(); err != nil {
		m.st.Stations[i] = prev
		m.mu.Unlock()
		fail(w, err)
		return
	}
	m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.viewOf(next)) // viewOf takes the lock itself
}
