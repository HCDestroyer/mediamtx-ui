// Package astra converts an Astra configuration (its JSON export) into Nodo services.
//
// Only what Nodo can run is converted. Whatever is left out is reported as a warning on the service, so the
// operator can see what changed. Nothing here touches the running system: the caller decides what to create.
package astra

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
	"nodo/agent/internal/stabilizer"
	"nodo/agent/internal/ts"
)

// Options controls a conversion.
type Options struct {
	// Media is the media configuration used to check that every address can run on this machine.
	Media media.Config
	// Taken reports ids that already exist; such services are skipped, never overwritten.
	Taken func(id string) bool
	// NumberTaken reports channel numbers that existing services already use; the imported service then goes without one.
	NumberTaken func(n int) bool
	// Enable keeps the streams that are enabled in Astra enabled. Off by default: importing next to a running
	// Astra would make two senders write to the same multicast address.
	Enable bool
	// Passthrough marks every imported service as pass-through (no restructuring).
	Passthrough bool
}

// Status of one converted service.
const (
	StatusOK      = "ok"      // can be created as is
	StatusSkipped = "skipped" // left out on purpose (already exists, MPTS...)
	StatusError   = "error"   // cannot run here
)

// Item is the outcome for one Astra stream.
type Item struct {
	SourceID string           `json:"sourceId"`
	Name     string           `json:"name"`
	Status   string           `json:"status"`
	Error    string           `json:"error,omitempty"`
	Warnings []string         `json:"warnings,omitempty"`
	Service  *service.Service `json:"service,omitempty"`
}

// Result is a whole conversion.
type Result struct {
	Items []Item `json:"items"`
}

// Services returns the services that can be created.
func (r Result) Services() []service.Service {
	var out []service.Service
	for _, it := range r.Items {
		if it.Status == StatusOK && it.Service != nil {
			out = append(out, *it.Service)
		}
	}
	return out
}

// Convert reads an Astra JSON document.
func Convert(data []byte, opt Options) (Result, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return Result{}, fmt.Errorf("this is not valid JSON: %w", err)
	}
	raws, err := findStreams(root)
	if err != nil {
		return Result{}, err
	}
	var res Result
	used := map[string]bool{}
	nums := map[int]bool{}
	for _, raw := range raws {
		res.Items = append(res.Items, convertOne(raw, opt, used, nums))
	}
	return res, nil
}

// findStreams locates the list of streams: Astra keeps it under "make_stream" (older exports use "streams"),
// either as a list or as an object keyed by id.
func findStreams(root any) ([]map[string]any, error) {
	var node any = root
	if m, ok := root.(map[string]any); ok {
		node = nil
		for _, key := range []string{"make_stream", "streams", "stream", "channels"} {
			if v, ok := m[key]; ok {
				node = v
				break
			}
		}
		if node == nil {
			return nil, fmt.Errorf("no streams found: expected a \"make_stream\" list in the file")
		}
	}
	var out []map[string]any
	switch v := node.(type) {
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if m, ok := v[k].(map[string]any); ok {
				if _, has := m["id"]; !has {
					m["id"] = k
				}
				out = append(out, m)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the file has no streams")
	}
	return out, nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func num(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	}
	return 0
}

// list reads a list of strings; an entry may also be an object with a "url" field.
func list(v any) []string {
	var out []string
	switch t := v.(type) {
	case string:
		if s := strings.TrimSpace(t); s != "" {
			out = append(out, s)
		}
	case []any:
		for _, e := range t {
			if m, ok := e.(map[string]any); ok {
				if s := str(m["url"]); s != "" {
					out = append(out, s)
				}
				continue
			}
			if s := str(e); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func makeID(src, name string, used map[string]bool) string {
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(src), "-"), "-")
	if base == "" {
		base = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	}
	if base == "" {
		base = "service"
	}
	if len(base) > 36 {
		base = strings.Trim(base[:36], "-")
	}
	id := base
	for n := 2; used[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	used[id] = true
	return id
}

// ignored lists Astra keys that are known and have no equivalent here, with the reason shown to the operator.
var ignored = map[string]string{
	"transcode":        "transcoding is not supported",
	"filter":           "PID filters are not supported: the output profile defines the PIDs",
	"filter~":          "PID filters are not supported: the output profile defines the PIDs",
	"no_eit":           "EIT is never forwarded",
	"pass_nit":         "NIT is not forwarded; the modulator or the receiver builds it",
	"pass_sdt":         "SDT is always regenerated",
	"pass_eit":         "EIT is never forwarded",
	"set_tsid":         "the transport stream id is not set",
	"http_keep_active": "HTTP keep-active is not supported",
}

func convertOne(raw map[string]any, opt Options, used map[string]bool, usedNumbers map[int]bool) Item {
	name := str(raw["name"])
	srcID := str(raw["id"])
	if name == "" {
		name = srcID
	}
	it := Item{SourceID: srcID, Name: name}

	typ := strings.ToLower(str(raw["type"]))
	if typ != "" && typ != "spts" {
		it.Status = StatusSkipped
		it.Error = fmt.Sprintf("type %q is not supported: only single-program (SPTS) streams are imported", typ)
		return it
	}

	var warn []string
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if why, ok := ignored[k]; ok && raw[k] != nil && raw[k] != false {
			warn = append(warn, fmt.Sprintf("%s: %s", k, why))
		}
	}

	s := &service.Service{Enabled: opt.Enable, Passthrough: opt.Passthrough}
	if e, ok := raw["enable"].(bool); ok && !e {
		s.Enabled = false
	}
	s.Name = name

	pnr := num(raw["pnr"])
	setPNR := num(raw["set_pnr"])

	if c := str(raw["cam"]); c != "" {
		s.Descramble, s.Cam = true, c
	}

	// Inputs: keep the ones that can run here.
	for _, u := range list(raw["input"]) {
		a, err := addr.Parse(u)
		if err != nil {
			warn = append(warn, fmt.Sprintf("input %q dropped: %v", redact(u), err))
			continue
		}
		// Astra picks the card server per input with #cam=<id>; here it is a property of the service.
		if c, ok := a.Options["cam"]; ok {
			u = dropOption(u, "cam")
			if a, err = addr.Parse(u); err != nil {
				warn = append(warn, fmt.Sprintf("input %q dropped: %v", redact(u), err))
				continue
			}
			s.Descramble = true
			switch {
			case s.Cam == "" && c != "":
				s.Cam = c
			case c != "" && s.Cam != c:
				warn = append(warn, fmt.Sprintf("cam=%s: a service uses one card server, %s is kept", c, s.Cam))
			}
		}
		if _, err := media.NewInput(a, opt.Media); err != nil {
			warn = append(warn, fmt.Sprintf("input %q dropped: %v", redact(u), err))
			continue
		}
		if p, err := a.Int("pnr", 0); err == nil && p != 0 && pnr == 0 {
			pnr = p
		}
		s.Inputs = append(s.Inputs, service.Input{URL: u})
	}
	if len(s.Inputs) == 0 {
		it.Status = StatusError
		it.Error = "no input of this stream can run here"
		it.Warnings = warn
		return it
	}

	// Outputs: keep the ones that can run here. A "cbr" option belongs to the profile in Nodo.
	cbr := 0
	for _, u := range list(raw["output"]) {
		a, err := addr.Parse(u)
		if err != nil {
			warn = append(warn, fmt.Sprintf("output %q dropped: %v", redact(u), err))
			continue
		}
		if v, ok := a.Options["cbr"]; ok {
			if k, ok := cbrKbps(v); ok {
				if cbr != 0 && cbr != k {
					warn = append(warn, "outputs with different cbr values: the highest one is used for the whole service")
				}
				if k > cbr {
					cbr = k
				}
				warn = append(warn, fmt.Sprintf("cbr=%s read as %d kbps (Astra writes it in Mbit/s); check it", v, k))
			}
			u = dropOption(u, "cbr")
			a, _ = addr.Parse(u)
		}
		if _, err := media.NewOutput(a, opt.Media); err != nil {
			warn = append(warn, fmt.Sprintf("output %q dropped: %v", redact(u), err))
			continue
		}
		s.Outputs = append(s.Outputs, service.Output{URL: u})
	}
	if len(list(raw["output"])) > 0 && len(s.Outputs) == 0 {
		warn = append(warn, "none of its outputs can run here: the service will only be available through HTTP play")
	}

	// Output structure.
	sid := setPNR
	if sid == 0 {
		sid = pnr
	}
	if sid == 0 {
		sid = 1
	}
	prof := stabilizer.Profile{
		ServiceID: uint16(sid),
		PMTPID:    4096,
		Name:      name,
		Provider:  str(raw["service_provider"]),
		CBRKbps:   cbr,
	}
	if n := str(raw["service_name"]); n != "" {
		prof.Name = n
	}
	streams, pmtPID, mapWarn := profileStreams(splitList(raw["map"]))
	warn = append(warn, mapWarn...)
	prof.Streams = streams
	if pmtPID != 0 {
		prof.PMTPID = pmtPID
	}
	s.Profile = prof

	// Backup.
	switch strings.ToLower(str(raw["backup_type"])) {
	case "", "active", "passive":
		s.Backup.Mode = service.ModeActive
		if strings.ToLower(str(raw["backup_type"])) == "passive" {
			warn = append(warn, "backup_type passive is not supported: active mode is used")
		}
	case "disabled":
		s.Backup.Mode = service.ModeManual
	}
	if d := num(raw["backup_return_delay"]); d > 0 {
		s.Backup.ReturnDelaySec = d
	}

	if n := num(raw["lcn"]); n > 0 && n <= service.MaxNumber {
		switch {
		case usedNumbers[n] || (opt.NumberTaken != nil && opt.NumberTaken(n)):
			warn = append(warn, fmt.Sprintf("lcn %d is already used by another service: imported without a channel number", n))
		default:
			s.Number = n
			usedNumbers[n] = true
		}
	}

	s.ID = makeID(srcID, name, used)
	if opt.Taken != nil && opt.Taken(s.ID) {
		it.Status = StatusSkipped
		it.Error = fmt.Sprintf("a service with id %q already exists", s.ID)
		it.Warnings = warn
		return it
	}
	s.Normalize()
	if err := s.Validate(opt.Media); err != nil {
		it.Status = StatusError
		it.Error = err.Error()
		it.Warnings = warn
		return it
	}
	it.Status = StatusOK
	it.Warnings = warn
	it.Service = s
	return it
}

// profileStreams reads Astra's "map" entries ("video=256", "audio=257", "256=300"). Without any, the
// output gets one video on PID 256 and one audio on PID 257, which is what most receivers expect.
func profileStreams(maps []string) ([]stabilizer.OutStream, uint16, []string) {
	var out []stabilizer.OutStream
	var warn []string
	var pmtPID uint16
	seen := map[uint16]bool{}
	for _, m := range maps {
		key, val, ok := strings.Cut(m, "=")
		if !ok {
			key, val, ok = strings.Cut(m, ".")
		}
		pid, err := strconv.ParseUint(strings.TrimSpace(val), 0, 16)
		if k := strings.ToLower(strings.TrimSpace(key)); ok && err == nil && (k == "pcr" || isNumber(k)) {
			// The PCR rides on the video PID here, and "in=out" pairs repeat what the kind entries already say.
			continue
		}
		if !ok || err != nil || pid < 0x20 || pid > 0x1FFE || seen[uint16(pid)] {
			warn = append(warn, fmt.Sprintf("map entry %q not understood and ignored", m))
			continue
		}
		var sel stabilizer.Selector
		switch k := strings.ToLower(strings.TrimSpace(key)); {
		case k == "pmt":
			pmtPID = uint16(pid)
			continue
		case strings.HasPrefix(k, "video"):
			sel = stabilizer.Selector{Kind: ts.KindVideo}
		case strings.HasPrefix(k, "audio"):
			sel = stabilizer.Selector{Kind: ts.KindAudio, FallbackAny: true}
		case strings.HasPrefix(k, "sub"):
			sel = stabilizer.Selector{Kind: ts.KindSubtitle}
		default:
			warn = append(warn, fmt.Sprintf("map entry %q names a PID, not a stream kind: ignored", m))
			continue
		}
		seen[uint16(pid)] = true
		out = append(out, stabilizer.OutStream{PID: uint16(pid), Selector: sel})
	}
	if len(out) == 0 {
		out = []stabilizer.OutStream{
			{PID: 256, Selector: stabilizer.Selector{Kind: ts.KindVideo}},
			{PID: 257, Selector: stabilizer.Selector{Kind: ts.KindAudio, FallbackAny: true}},
		}
		if len(maps) > 0 {
			warn = append(warn, "default output structure used: video on PID 256 and audio on PID 257")
		}
	}
	return out, pmtPID, warn
}

func isNumber(s string) bool {
	_, err := strconv.ParseUint(s, 0, 16)
	return err == nil
}

// splitList reads a list that Astra may write as one comma separated string.
func splitList(v any) []string {
	var out []string
	for _, e := range list(v) {
		for _, p := range strings.Split(e, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// cbrKbps reads Astra's cbr option, which is in Mbit/s (4 or 4.5). A value of 1000 or more is taken as kbps.
func cbrKbps(v string) (int, bool) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return 0, false
	}
	if f >= 1000 {
		return int(f), true
	}
	return int(f*1000 + 0.5), true
}

func dropOption(u, key string) string {
	body, opts, ok := strings.Cut(u, "#")
	if !ok {
		return u
	}
	var keep []string
	for _, p := range strings.Split(opts, "&") {
		if k, _, _ := strings.Cut(p, "="); k != key {
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		return body
	}
	return body + "#" + strings.Join(keep, "&")
}

var credentials = regexp.MustCompile(`//[^/@]*:[^/@]*@`)

// redact hides user:password in an address before it is shown in a message.
func redact(u string) string { return credentials.ReplaceAllString(u, "//***@") }
