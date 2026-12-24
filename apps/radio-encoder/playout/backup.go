package playout

import (
	"encoding/json"
	"fmt"
)

// SettingsFiles are the automation's files a booth's backup carries, next to its settings.
var SettingsFiles = []string{"library.json", "auto.json", "carts.json", "events.json", "clocks.json", "ads.json", "lists.json", "ident.json", "time.json", "mic.json", "relays.json"}

// CheckSettingsFile reads one of them and gives it back with only what this program knows. The queue comes stopped and
// without the log of what was played, which is this computer's.
func CheckSettingsFile(name string, raw []byte) ([]byte, error) {
	var v any
	switch name {
	case "library.json":
		v = &libraryFile{}
	case "auto.json":
		v = &playerFile{}
	case "carts.json":
		v = &[]CartPage{}
	case "events.json":
		v = &[]Event{}
	case "clocks.json":
		v = &[]Clock{}
	case "ads.json":
		v = &Ads{}
	case "lists.json":
		v = &[]List{}
	case "relays.json":
		v = &[]RelayStation{}
	case "ident.json":
		v = &Ident{}
	case "time.json":
		v = &TimeVoice{}
	case "mic.json":
		s := defaultMic
		v = &s
	default:
		return nil, fmt.Errorf("%s: unknown file", name)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if p, ok := v.(*playerFile); ok {
		p.Playing, p.Log = false, nil
	}
	return json.Marshal(v)
}
