package configbundle

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
)

// missingText explains, for the sections of modules this package knows by name, what a node without that module
// lacks. It is only text: the core does not depend on the modules.
var missingText = map[string]string{
	"dvb":     "this node has no satellite receivers: the section was ignored",
	"softcam": "this node has no card servers: the section was ignored",
}

// missing is the warning for a section no module of this node handles.
func missing(key string) string {
	if t, ok := missingText[key]; ok {
		return t
	}
	return "this node has no module for the " + key + " section: it was ignored"
}

// documentFields is Document without its JSON methods.
type documentFields Document

// coreKeys are the JSON names of Document's own fields.
var coreKeys = func() map[string]bool {
	keys := map[string]bool{}
	t := reflect.TypeOf(documentFields{})
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}()

// MarshalJSON writes the core fields, then the modules' sections in the order of their keys.
func (d Document) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(documentFields(d))
	if err != nil || len(d.Sections) == 0 {
		return b, err
	}
	keys := make([]string, 0, len(d.Sections))
	for k := range d.Sections {
		if !coreKeys[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Write(b[:len(b)-1]) // without the closing brace
	first := bytes.Equal(bytes.TrimSpace(b), []byte("{}"))
	for _, k := range keys {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		name, _ := json.Marshal(k)
		buf.Write(name)
		buf.WriteByte(':')
		buf.Write(d.Sections[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON reads the core fields and keeps every other top-level key as a module's section.
func (d *Document) UnmarshalJSON(b []byte) error {
	var f documentFields
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*d = Document(f)
	d.Sections = nil
	for k, v := range all {
		if coreKeys[k] || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			continue
		}
		if d.Sections == nil {
			d.Sections = map[string]json.RawMessage{}
		}
		d.Sections[k] = v
	}
	return nil
}
