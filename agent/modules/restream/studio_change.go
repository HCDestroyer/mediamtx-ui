package restream

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"nodo/agent/internal/httpx"
)

// putStudio changes the broadcast: its words, its picture, what plays without a signal, and its destinations. What does
// not come stays.
func (m *Module) putStudio(w http.ResponseWriter, r *http.Request, s Studio) {
	var in struct {
		Title       *string  `json:"title"`
		Description *string  `json:"description"`
		Name        *string  `json:"name"`
		Privacy     *string  `json:"privacy"`
		Quality     *Quality `json:"quality"`
		Clip        *string  `json:"clip"`
		Text        *string  `json:"text"`
		Targets     []struct {
			ID      string   `json:"id"`
			Off     *bool    `json:"off"`
			Title   *string  `json:"title"`
			Quality *Quality `json:"quality"`
			Same    bool     `json:"same"` // the quality of the broadcast again
		} `json:"targets"`
		Add    []string `json:"add"` // saved destinations, for a whole studio
		Remove []string `json:"remove"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	if (len(in.Add) > 0 || len(in.Remove) > 0 || in.Name != nil) && !s.Whole {
		fail(w, ErrNotFound)
		return
	}
	words := in.Title != nil || in.Description != nil || in.Privacy != nil
	err := m.change(func(st *state) error {
		i, err := st.broadcast(s.Broadcast)
		if err != nil {
			return err
		}
		b := st.Broadcasts[i]
		if in.Title != nil {
			b.Title = *in.Title
		}
		if in.Description != nil {
			b.Description = *in.Description
		}
		if in.Name != nil {
			b.Name = *in.Name
		}
		if in.Privacy != nil {
			b.Privacy = *in.Privacy
		}
		if in.Quality != nil {
			b.Quality = in.Quality.over(b.Quality)
		}
		if in.Clip != nil {
			b.Backup.Clip = *in.Clip
		}
		if in.Text != nil {
			b.Backup.Text = *in.Text
		}
		for _, id := range in.Remove {
			b.Targets = slices.DeleteFunc(b.Targets, func(t Target) bool { return t.ID == id })
		}
		may := st.usable(s.By, b.Owner)
		for _, id := range in.Add {
			if !may(id) {
				return ErrNotFound
			}
			b.Targets = append(b.Targets, Target{ID: id})
		}
		for _, t := range in.Targets {
			j := slices.IndexFunc(b.Targets, func(x Target) bool { return x.ID == t.ID })
			if j < 0 {
				return ErrNotFound
			}
			if t.Off != nil {
				b.Targets[j].Off = *t.Off
			}
			if t.Title != nil {
				b.Targets[j].Title, words = *t.Title, true
			}
			if t.Quality != nil {
				q := t.Quality.over(b.qualityOf(b.Targets[j]))
				b.Targets[j].Quality = &q
			} else if t.Same {
				b.Targets[j].Quality = nil
			}
		}
		if err := b.clean(st.known); err != nil {
			return err
		}
		st.Broadcasts[i] = b
		return nil
	})
	if words {
		m.askNow(s.Broadcast)
	}
	m.studioDid(r, s, "restream.studio.change", "changed the broadcast", err)
	m.answerStudio(w, s, err)
}

// over is the quality a studio asks for: the sound track and the card are chosen in the panel and stay.
func (q Quality) over(old Quality) Quality {
	q.AudioTrack, q.GPU = old.AudioTrack, old.GPU
	return q
}

// studioOwns says whether a studio may change a destination: one given by its address and its key, of whoever connected
// the studio, that no other broadcast uses. A whole studio changes any of its person. The connected accounts are not
// its to change.
func (st *state) studioOwns(s Studio, d Destination) bool {
	if d.Account != "" || d.Owner != s.By {
		return false
	}
	if s.Whole {
		return true
	}
	mine := false
	for _, b := range st.Broadcasts {
		if slices.ContainsFunc(b.Targets, func(t Target) bool { return t.ID == d.ID }) {
			if b.ID != s.Broadcast {
				return false
			}
			mine = true
		}
	}
	return mine
}

type studioServer struct {
	Name     string  `json:"name"`
	Platform string  `json:"platform"` // "" is another server
	URL      string  `json:"url"`
	Key      *string `json:"key"`
}

func (m *Module) postStudioTarget(w http.ResponseWriter, r *http.Request, s Studio) {
	var in studioServer
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	d := Destination{ID: randomID(), Name: in.Name, Platform: cmp.Or(in.Platform, "custom"), URL: in.URL, Owner: s.By}
	if in.Key != nil {
		d.Key = *in.Key
	}
	err := d.clean()
	if err == nil {
		err = m.change(func(st *state) error {
			i, err := st.broadcast(s.Broadcast)
			if err != nil {
				return err
			}
			if len(st.Destinations) >= maxDestinations {
				return invalid("there are already %d destinations", maxDestinations)
			}
			b := st.Broadcasts[i]
			d.Shared = cleanPeople([]string{b.Owner}, s.By) // whose broadcast it is may use it too
			st.Destinations = append(st.Destinations, d)
			b.Targets = append(b.Targets, Target{ID: d.ID})
			if err := b.clean(st.known); err != nil {
				return err
			}
			st.Broadcasts[i] = b
			return nil
		})
	}
	m.studioDid(r, s, "restream.studio.target", "added a destination", err)
	m.answerStudio(w, s, err)
}

func (m *Module) putStudioTarget(w http.ResponseWriter, r *http.Request, s Studio) {
	var in studioServer
	if !httpx.DecodeBodyMax(w, r, &in, bodyMax) {
		return
	}
	err := m.changeStudioTarget(r.PathValue("id"), s, func(st *state, i int) error {
		old := st.Destinations[i]
		// A key goes with the address it was given for: with another one it would reach somebody else.
		if in.Key == nil && old.Key != "" && strings.TrimSpace(in.URL) != old.publicURL() {
			return invalid("write the key again: the address is another one")
		}
		d, err := old.with(Destination{Name: in.Name, Platform: cmp.Or(in.Platform, old.Platform), URL: in.URL}, in.Key)
		if err == nil {
			st.Destinations[i] = d
		}
		return err
	})
	m.studioDid(r, s, "restream.studio.target", "changed a destination", err)
	m.answerStudio(w, s, err)
}

func (m *Module) deleteStudioTarget(w http.ResponseWriter, r *http.Request, s Studio) {
	id := r.PathValue("id")
	err := m.changeStudioTarget(id, s, func(st *state, _ int) error { return m.dropDestination(st, id, person{name: s.By}) })
	m.studioDid(r, s, "restream.studio.target", "removed a destination", err)
	m.answerStudio(w, s, err)
}

func (m *Module) changeStudioTarget(id string, s Studio, edit func(st *state, i int) error) error {
	return m.change(func(st *state) error {
		i, err := st.destination(id)
		if err != nil {
			return err
		}
		if !st.studioOwns(s, st.Destinations[i]) {
			return ErrNotFound
		}
		return edit(st, i)
	})
}
