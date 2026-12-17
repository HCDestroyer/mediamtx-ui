package descramble

import (
	"strings"

	"nodo/agent/internal/astra"
	"nodo/agent/internal/media"
	"nodo/agent/internal/softcam"
)

// CardItem is the outcome for one Astra softcam entry. It never carries the password or the key.
type CardItem struct {
	SourceID string           `json:"sourceId"`
	Status   string           `json:"status"`
	Error    string           `json:"error,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
	Setting  *softcam.Setting `json:"-"`
	Public   *softcam.Public  `json:"server,omitempty"`
}

// ConvertSoftcams reads the "softcam" section (newcamd servers). Secrets stay inside Setting, which is never
// serialized to the API.
func ConvertSoftcams(data []byte) ([]CardItem, error) {
	raws, err := astra.Section(data, "softcam")
	if err != nil {
		return nil, err
	}
	var out []CardItem
	for _, m := range raws {
		it := CardItem{SourceID: astra.Str(m["id"]), Status: astra.StatusOK}
		if t := astra.Str(m["type"]); t != "" && !strings.EqualFold(t, "newcamd") {
			it.Status, it.Error = astra.StatusError, "only newcamd servers are supported (this one is "+t+")"
			out = append(out, it)
			continue
		}
		pass := astra.Str(m["pass"])
		if pass == "" {
			pass = astra.Str(m["password"])
		}
		s := softcam.Setting{ID: strings.ToLower(it.SourceID), Name: astra.Str(m["name"]), Host: astra.Str(m["host"]), Port: astra.Num(m["port"]),
			User: astra.Str(m["user"]), Password: pass, Key: astra.Str(m["key"])}
		if s.Key == "" {
			it.Warnings = append(it.Warnings, "no key in Astra: the common default key is used")
		}
		it.Setting = &s
		out = append(out, it)
	}
	return out, nil
}

// ---- module.AstraImporter ----

// AstraKey names the card servers in the import's answer.
func (m *Module) AstraKey() string { return "servers" }

// ImportAstraConfig adds the card servers of an Astra export to the saved ones (whose secrets stay: an empty password
// keeps the saved one). Existing ids are never overwritten. Passwords and keys are never part of the answer.
func (m *Module) ImportAstraConfig(data []byte, dryRun bool) (int, any, error) {
	cards, err := ConvertSoftcams(data)
	if err != nil {
		return 0, nil, err
	}
	if cards == nil {
		cards = []CardItem{}
	}
	var keep []softcam.Setting
	have := map[string]bool{}
	for _, p := range m.store.Public() {
		keep = append(keep, softcam.Setting{ID: p.ID, Name: p.Name, Host: p.Host, Port: p.Port, User: p.User})
		have[p.ID] = true
	}
	var add []int
	for i := range cards {
		it := &cards[i]
		if it.Status != astra.StatusOK {
			continue
		}
		if have[it.Setting.ID] {
			it.Status = astra.StatusSkipped
			it.Warnings = append(it.Warnings, "a server with this id already exists")
			continue
		}
		add = append(add, i)
	}
	created := 0
	if len(add) > 0 {
		next := keep
		for _, i := range add {
			next = append(next, *cards[i].Setting)
		}
		if err := m.store.Validate(next); err != nil {
			for _, i := range add {
				cards[i].Status, cards[i].Error = astra.StatusError, err.Error()
			}
		} else if !dryRun {
			if err := m.store.Replace(next); err != nil {
				for _, i := range add {
					cards[i].Status, cards[i].Error = astra.StatusError, err.Error()
				}
			} else {
				created = len(add)
				m.apply()
			}
		}
	}
	for i := range cards {
		if st := cards[i].Setting; st != nil {
			cards[i].Public = &softcam.Public{ID: st.ID, Name: st.Name, Host: st.Host, Port: st.Port, User: st.User,
				HasPassword: st.Password != "", HasKey: st.Key != ""}
		}
	}
	return created, cards, nil
}

// PrepareAstraServices does nothing: services do not refer to card servers by id in an Astra export.
func (m *Module) PrepareAstraServices([]byte, *media.Config) {}
