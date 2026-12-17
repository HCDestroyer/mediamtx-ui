package astra

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The receivers (dvb_tune) and card servers (softcam) of an Astra export are converted by the modules that own them
// (agent/modules/dvb and agent/modules/descramble) with these helpers, so this package depends on neither.

// Section reads one top-level section of an Astra export, as a list or as an object keyed by id (the id is then
// copied into each entry that lacks one).
func Section(data []byte, key string) ([]map[string]any, error) {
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

// Flag reads a boolean that Astra may write as true/false, 0/1 or "1"/"true"; def when absent.
func Flag(m map[string]any, key string, def bool) bool {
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

// Str reads a string (or a number written as one).
func Str(v any) string { return str(v) }

// Num reads an integer (or a string that holds one).
func Num(v any) int { return num(v) }
