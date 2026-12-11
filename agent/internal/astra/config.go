package astra

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"nodo/agent/internal/dvb"
	"nodo/agent/internal/softcam"
)

// ReceiverItem is the outcome for one Astra dvb_tune entry.
type ReceiverItem struct {
	SourceID string       `json:"sourceId"`
	Status   string       `json:"status"`
	Error    string       `json:"error,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
	Adapter  *dvb.Adapter `json:"adapter,omitempty"`
}

// CardItem is the outcome for one Astra softcam entry. It never carries the password or the key.
type CardItem struct {
	SourceID string           `json:"sourceId"`
	Status   string           `json:"status"`
	Error    string           `json:"error,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
	Setting  *softcam.Setting `json:"-"`
	Public   *softcam.Public  `json:"server,omitempty"`
}

func section(data []byte, key string) ([]map[string]any, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("this is not valid JSON: %w", err)
	}
	var out []map[string]any
	switch v := root[key].(type) {
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			}
		}
	case map[string]any:
		for id, e := range v {
			if m, ok := e.(map[string]any); ok {
				if _, has := m["id"]; !has {
					m["id"] = id
				}
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func flag(m map[string]any, key string, def bool) bool {
	switch v := m[key].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	}
	return def
}

// ConvertReceivers reads the "dvb_tune" section. Both layouts Astra writes are understood: separate
// frequency/polarization/symbolrate fields, or a single tp="freq:pol:sr".
func ConvertReceivers(data []byte) ([]ReceiverItem, error) {
	raws, err := section(data, "dvb_tune")
	if err != nil {
		return nil, err
	}
	var out []ReceiverItem
	for _, m := range raws {
		it := ReceiverItem{SourceID: str(m["id"]), Status: StatusOK}
		a := dvb.Adapter{ID: strings.ToLower(it.SourceID), Name: str(m["name"]), Adapter: num(m["adapter"]), Frontend: num(m["device"])}
		t := &a.Tune
		switch strings.ToUpper(str(m["type"])) {
		case "S":
			t.System = "dvbs"
		default:
			t.System = "dvbs2"
		}
		t.FreqMHz, t.Pol, t.SymbolRateKsps = num(m["frequency"]), str(m["polarization"]), num(m["symbolrate"])
		if tp := str(m["tp"]); tp != "" {
			p := strings.Split(tp, ":")
			if len(p) == 3 {
				f, _ := strconv.Atoi(p[0])
				s, _ := strconv.Atoi(p[2])
				t.FreqMHz, t.Pol, t.SymbolRateKsps = f, p[1], s
			}
		}
		if t.Pol == "" {
			t.Pol = str(m["pol"])
		}
		t.Modulation, t.FEC, t.Rolloff = modulation(str(m["modulation"])), str(m["fec"]), str(m["rolloff"])
		if l := strings.Split(str(m["lnb"]), ":"); len(l) >= 1 && l[0] != "" {
			v := make([]int, 3)
			for i := 0; i < len(l) && i < 3; i++ {
				v[i], _ = strconv.Atoi(l[i])
			}
			switch {
			case v[1] > 0:
				t.LNB = dvb.LNB{Type: "custom", LOF1: v[0], LOF2: v[1], SLOF: v[2]}
			default:
				t.LNB = dvb.LNB{Type: "single", LOF1: v[0]}
			}
		}
		if port := num(m["diseqc"]); port > 0 {
			t.DiSEqC.Port = port
		}
		if sid := str(m["stream_id"]); sid != "" {
			if n, err := strconv.Atoi(sid); err == nil {
				t.StreamID = &n
			}
		}
		a.Normalize()
		if err := a.Validate(); err != nil {
			it.Status, it.Error = StatusError, err.Error()
		}
		if !flag(m, "enable", true) {
			it.Warnings = append(it.Warnings, "disabled in Astra; it is imported anyway (a receiver only tunes while a service uses it)")
		}
		it.Adapter = &a
		out = append(out, it)
	}
	return out, nil
}

// ConvertSoftcams reads the "softcam" section (newcamd servers). Secrets stay inside Setting, which is never
// serialized to the API.
func ConvertSoftcams(data []byte) ([]CardItem, error) {
	raws, err := section(data, "softcam")
	if err != nil {
		return nil, err
	}
	var out []CardItem
	for _, m := range raws {
		it := CardItem{SourceID: str(m["id"]), Status: StatusOK}
		if t := str(m["type"]); t != "" && !strings.EqualFold(t, "newcamd") {
			it.Status, it.Error = StatusError, "only newcamd servers are supported (this one is "+t+")"
			out = append(out, it)
			continue
		}
		pass := str(m["pass"])
		if pass == "" {
			pass = str(m["password"])
		}
		s := softcam.Setting{ID: strings.ToLower(it.SourceID), Name: str(m["name"]), Host: str(m["host"]), Port: num(m["port"]),
			User: str(m["user"]), Password: pass, Key: str(m["key"])}
		if s.Key == "" {
			it.Warnings = append(it.Warnings, "no key in Astra: the common default key is used")
		}
		it.Setting = &s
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
