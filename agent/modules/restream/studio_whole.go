package restream

import (
	"errors"
	"io"
	"net/http"
	"slices"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
	"nodo/agent/internal/slate"
)

// A person of the panel may sign in from the studio itself, with their name and password: the studio asks the panel for
// a session, changes it here for a key and ends it. That key opens all of their broadcasts, and is taken away like any
// other. A studio connected with a link stays in its broadcast: a link is given to somebody else.

// studioOther is a broadcast or a channel, to choose one.
type studioOther struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state,omitempty"`
}

// mayRun says whether a person can still run broadcasts.
func (m *Module) mayRun(name string) bool {
	p, ok := m.people.(interface {
		May(name, method, path string) bool
	})
	return !ok || p.May(name, http.MethodPost, "/api/v1/restream")
}

// seesStudio says whether a person sees a studio and may take it away: theirs, and those of the broadcasts they run.
func (st *state) seesStudio(s Studio, who person) bool {
	if s.Whole {
		return s.By == who.name
	}
	_, err := st.broadcastOf(s.Broadcast, who)
	return err == nil
}

// postStudio connects the studio of whoever is signed in.
func (m *Module) postStudio(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	name, err := cleanName(in.Name)
	if err != nil {
		name = "Nodo Estudio"
	}
	s := Studio{Name: name, By: m.me(r).name, Whole: true}
	m.mu.Lock()
	mine := slices.DeleteFunc(slices.Clone(m.st.Broadcasts), func(b Broadcast) bool { return !m.st.handles(b, s.By) })
	if len(mine) == 1 { // nothing to choose
		s.Broadcast = mine[0].ID
	}
	m.mu.Unlock()
	m.newStudio(w, r, s)
}

// asWhole lets in only a studio of all the broadcasts of its person.
func (m *Module) asWhole(next func(http.ResponseWriter, *http.Request, Studio)) http.HandlerFunc {
	return m.asStudio(func(w http.ResponseWriter, r *http.Request, s Studio) {
		if !s.Whole {
			fail(w, ErrNotFound)
			return
		}
		next(w, r, s)
	})
}

// wholeState adds what a whole studio may choose from.
func (m *Module) wholeState(s Studio, out *studioState) {
	out.Whole = true
	m.mu.Lock()
	streams, now := m.streams, m.now()
	in := map[string]bool{}
	for _, t := range out.Targets {
		in[t.ID] = true
	}
	names := []string{s.By}
	for _, b := range m.st.Broadcasts {
		if m.st.handles(b, s.By) {
			out.Broadcasts = append(out.Broadcasts, studioOther{ID: b.ID, Name: b.Name, State: m.statusLocked(b, now).State})
		}
		if b.ID == s.Broadcast {
			names = append(names, b.Owner)
		}
	}
	may := m.st.usable(names...)
	for _, d := range m.st.Destinations {
		if in[d.ID] || !may(d.ID) {
			continue
		}
		x := studioTarget{ID: d.ID, Name: d.Name, Platform: d.Platform, Words: d.Account != ""}
		if m.st.studioOwns(s, d) {
			x.Own, x.URL, x.HasKey = true, d.publicURL(), d.Key != ""
		}
		out.Saved = append(out.Saved, x)
	}
	m.mu.Unlock()
	if streams == nil {
		return
	}
	for _, c := range streams.Channels() {
		if len(receives(streams, c.ID)) > 0 {
			out.Channels = append(out.Channels, studioOther{ID: c.ID, Name: c.Name})
		}
	}
}

// goTo leaves a studio in another broadcast of its person.
func (st *state) goTo(s *Studio, id string) error {
	if _, err := st.broadcastOf(id, person{name: s.By}); err != nil {
		return err
	}
	i := slices.IndexFunc(st.Studios, func(x Studio) bool { return x.ID == s.ID })
	if i < 0 {
		return ErrNotFound
	}
	st.Studios[i].Broadcast, s.Broadcast = id, id
	return nil
}

func (m *Module) useBroadcast(w http.ResponseWriter, r *http.Request, s Studio) {
	var in struct {
		ID string `json:"id"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	err := m.change(func(st *state) error { return st.goTo(&s, in.ID) })
	m.answerStudio(w, s, err)
}

// addBroadcast makes a broadcast from a channel that waits for a sender, with the picture of the one the studio was in,
// and goes to it.
func (m *Module) addBroadcast(w http.ResponseWriter, r *http.Request, s Studio) {
	var in struct {
		Name    string `json:"name"`
		Channel string `json:"channel"`
	}
	if !httpx.DecodeBodyMax(w, r, &in, 4<<10) {
		return
	}
	m.mu.Lock()
	streams := m.streams
	m.mu.Unlock()
	if streams == nil || !slices.ContainsFunc(streams.Channels(), func(c module.Channel) bool { return c.ID == in.Channel }) || len(receives(streams, in.Channel)) == 0 {
		fail(w, invalid("choose a channel that waits for a sender"))
		return
	}
	b := Broadcast{ID: randomID(), Owner: s.By, Name: in.Name, Source: Source{Kind: "service", ID: in.Channel}}
	err := m.change(func(st *state) error {
		if len(st.Broadcasts) >= maxBroadcasts {
			return invalid("there are already %d broadcasts", maxBroadcasts)
		}
		if i, err := st.broadcast(s.Broadcast); err == nil {
			b.Quality, b.Backup.Clip, b.Backup.Text = st.Broadcasts[i].Quality, st.Broadcasts[i].Backup.Clip, st.Broadcasts[i].Backup.Text
		}
		if err := b.clean(st.known); err != nil {
			return err
		}
		st.Broadcasts = append(st.Broadcasts, b)
		return st.goTo(&s, b.ID)
	})
	m.studioDid(r, s, "restream.studio.new", "made a broadcast", err)
	m.answerStudio(w, s, err)
}

// clipMax is the biggest picture a studio may leave for when there is no signal.
const clipMax = 8 << 20

// postStudioClip keeps a picture and puts it for when there is no signal.
func (m *Module) postStudioClip(w http.ResponseWriter, r *http.Request, s Studio) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, clipMax))
	if err != nil || m.slates == nil {
		fail(w, invalid("the picture has up to %d MB", clipMax>>20))
		return
	}
	var id string
	if id, err = m.slates.SaveImage(data); err == nil {
		err = m.change(func(st *state) error {
			i, err := st.broadcast(s.Broadcast)
			if err == nil {
				st.Broadcasts[i].Backup.Clip = id
			}
			return err
		})
	} else if errors.Is(err, slate.ErrImage) {
		err = invalid("%v", err)
	}
	m.studioDid(r, s, "restream.studio.change", "changed the picture without a signal", err)
	m.answerStudio(w, s, err)
}
