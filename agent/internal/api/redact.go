package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"nodo/agent/internal/auth"
	"nodo/agent/internal/media"
	"nodo/agent/internal/service"
)

// Whoever only looks sees the channels and their state, never the passwords inside the addresses: a viewer, the front
// desk and the technicians read the same lists as an operator, with the credentials hidden.

// hiddenSecret replaces a secret in an answer.
const hiddenSecret = "***"

// seesSecrets reports whether a caller may read the credentials kept in an area: who may change it, may read it whole.
func (s *Server) seesSecrets(r *http.Request, areas ...string) bool {
	_, role, ok := s.principal(r)
	return ok && s.roleSeesSecrets(role, areas...)
}

func (s *Server) roleSeesSecrets(role string, areas ...string) bool {
	if !strings.HasPrefix(role, auth.CustomPrefix) {
		return auth.Allows(role, auth.RoleOperator)
	}
	custom, found := s.cfg.Accounts.CustomRoleOf(role)
	if !found {
		return false
	}
	for _, a := range areas {
		if custom.Areas[a] == auth.AccessWrite {
			return true
		}
	}
	return false
}

// hideServiceSecrets returns the view with the credentials of its addresses hidden. The slices are copied: they belong
// to the running service.
func hideServiceSecrets(v service.View) service.View {
	in := append([]service.Input(nil), v.Service.Inputs...)
	for i := range in {
		in[i].URL = redactText(in[i].URL)
	}
	out := append([]service.Output(nil), v.Service.Outputs...)
	for i := range out {
		out[i].URL = redactText(out[i].URL)
	}
	v.Service.Inputs, v.Service.Outputs = in, out
	return v
}

var secretField = regexp.MustCompile(`(?i)(pass|secret|token|psk|streamkey|jwt|privatekey)`)

// redactText hides the credentials of every address in a text (a command may hold several).
func redactText(s string) string {
	if !strings.Contains(s, "://") && !strings.Contains(s, "=") {
		return s
	}
	words := strings.Split(s, " ")
	for i, w := range words {
		words[i] = media.Redact(w)
	}
	return strings.Join(words, " ")
}

// redactJSON hides secrets anywhere in a decoded JSON document.
func redactJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if str, ok := val.(string); ok && str != "" && secretField.MatchString(k) {
				x[k] = hiddenSecret
				continue
			}
			x[k] = redactJSON(val)
		}
	case []any:
		for i := range x {
			x[i] = redactJSON(x[i])
		}
	case string:
		return redactText(x)
	}
	return v
}

// maxRedact bounds what is held in memory to hide secrets; MediaMTX pages its lists, so an answer is far smaller.
const maxRedact = 16 << 20

// redactResponse rewrites a JSON answer of MediaMTX with its secrets hidden. An answer that cannot be read is not
// passed on: it might hold what it was meant to hide.
func redactResponse(resp *http.Response) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRedact))
	_ = resp.Body.Close()
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber() // byte counters do not fit a float64
		var doc any
		if err := dec.Decode(&doc); err != nil {
			return err
		}
		if data, err = json.Marshal(redactJSON(doc)); err != nil {
			return err
		}
	}
	resp.Body, resp.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
	resp.Header.Set("Content-Length", strconv.Itoa(len(data)))
	resp.Header.Del("Content-Encoding")
	return nil
}
