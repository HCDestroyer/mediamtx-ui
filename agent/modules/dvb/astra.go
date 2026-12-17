package dvb

import (
	"strconv"
	"strings"

	"nodo/agent/internal/astra"
	idvb "nodo/agent/internal/dvb"
	"nodo/agent/internal/media"
)

// ReceiverItem is the outcome for one Astra dvb_tune entry.
type ReceiverItem struct {
	SourceID string        `json:"sourceId"`
	Status   string        `json:"status"`
	Error    string        `json:"error,omitempty"`
	Warnings []string      `json:"warnings,omitempty"`
	Adapter  *idvb.Adapter `json:"adapter,omitempty"`
}

// ConvertReceivers reads the "dvb_tune" section. Both layouts Astra writes are understood: separate
// frequency/polarization/symbolrate fields, or a single tp="freq:pol:sr".
func ConvertReceivers(data []byte) ([]ReceiverItem, error) {
	raws, err := astra.Section(data, "dvb_tune")
	if err != nil {
		return nil, err
	}
	var out []ReceiverItem
	for _, m := range raws {
		it := ReceiverItem{SourceID: astra.Str(m["id"]), Status: astra.StatusOK}
		a := idvb.Adapter{ID: strings.ToLower(it.SourceID), Name: astra.Str(m["name"]), Adapter: astra.Num(m["adapter"]), Frontend: astra.Num(m["device"])}
		t := &a.Tune
		switch strings.ToUpper(astra.Str(m["type"])) {
		case "S":
			t.System = "dvbs"
		default:
			t.System = "dvbs2"
		}
		t.FreqMHz, t.Pol, t.SymbolRateKsps = astra.Num(m["frequency"]), astra.Str(m["polarization"]), astra.Num(m["symbolrate"])
		if tp := astra.Str(m["tp"]); tp != "" {
			p := strings.Split(tp, ":")
			if len(p) == 3 {
				f, _ := strconv.Atoi(p[0])
				s, _ := strconv.Atoi(p[2])
				t.FreqMHz, t.Pol, t.SymbolRateKsps = f, p[1], s
			}
		}
		if t.Pol == "" {
			t.Pol = astra.Str(m["pol"])
		}
		t.Modulation, t.FEC, t.Rolloff = modulation(astra.Str(m["modulation"])), astra.Str(m["fec"]), astra.Str(m["rolloff"])
		if l := strings.Split(astra.Str(m["lnb"]), ":"); len(l) >= 1 && l[0] != "" {
			v := make([]int, 3)
			for i := 0; i < len(l) && i < 3; i++ {
				v[i], _ = strconv.Atoi(l[i])
			}
			switch {
			case v[1] > 0:
				t.LNB = idvb.LNB{Type: "custom", LOF1: v[0], LOF2: v[1], SLOF: v[2]}
			default:
				t.LNB = idvb.LNB{Type: "single", LOF1: v[0]}
			}
		}
		if port := astra.Num(m["diseqc"]); port > 0 {
			t.DiSEqC.Port = port
		}
		if sid := astra.Str(m["stream_id"]); sid != "" {
			if n, err := strconv.Atoi(sid); err == nil {
				t.StreamID = &n
			}
		}
		a.Normalize()
		if err := a.Validate(); err != nil {
			it.Status, it.Error = astra.StatusError, err.Error()
		}
		if !astra.Flag(m, "enable", true) {
			it.Warnings = append(it.Warnings, "disabled in Astra; it is imported anyway (a receiver only tunes while a service uses it)")
		}
		it.Adapter = &a
		out = append(out, it)
	}
	return out, nil
}

// modulation turns Astra's names (PSK8, APSK16, QPSK, 8PSK...) into Nodo's.
func modulation(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "psk8", "8psk":
		return "8psk"
	case "apsk16", "16apsk":
		return "16apsk"
	case "apsk32", "32apsk":
		return "32apsk"
	case "qpsk", "psk4", "4psk":
		return "qpsk"
	}
	return strings.ToLower(strings.TrimSpace(v))
}

// ---- module.AstraImporter ----

// AstraKey names the receivers in the import's answer.
func (m *Module) AstraKey() string { return "receivers" }

// ImportAstraConfig creates the receivers of an Astra export. Existing ids are never overwritten.
func (m *Module) ImportAstraConfig(data []byte, dryRun bool) (int, any, error) {
	recv, err := ConvertReceivers(data)
	if err != nil {
		return 0, nil, err
	}
	if recv == nil {
		recv = []ReceiverItem{}
	}
	created := 0
	for i := range recv {
		it := &recv[i]
		if it.Status != astra.StatusOK {
			continue
		}
		if m.reg.Has(it.Adapter.ID) {
			it.Status = astra.StatusSkipped
			it.Warnings = append(it.Warnings, "a receiver with this id already exists")
			continue
		}
		if dryRun {
			continue
		}
		if _, err := m.reg.Create(*it.Adapter); err != nil {
			it.Status, it.Error = astra.StatusError, err.Error()
			continue
		}
		created++
	}
	return created, recv, nil
}

// PrepareAstraServices lets the services of the same export point at its receivers before they exist.
func (m *Module) PrepareAstraServices(data []byte, cfg *media.Config) {
	recv, err := ConvertReceivers(data)
	if err != nil || len(recv) == 0 || cfg.DVB == nil {
		return
	}
	extra := map[string]bool{}
	for _, it := range recv {
		if it.Adapter != nil && it.Status == astra.StatusOK {
			extra[it.Adapter.ID] = true
		}
	}
	cfg.DVB = withReceivers{DVBSource: cfg.DVB, extra: extra}
}
