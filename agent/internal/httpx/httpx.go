// Package httpx holds the JSON helpers every HTTP handler of the agent uses, the core API's and the modules' alike,
// so a module answers exactly like the rest of the API.
package httpx

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// WriteJSON sends v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError sends {"error": msg}.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// DecodeBodyMax reads a JSON body of at most limit bytes into v, refusing unknown fields. On failure it has already
// answered 400 and returns false.
func DecodeBodyMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// DecodeBody is DecodeBodyMax with the API's usual 16 KiB limit.
func DecodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return DecodeBodyMax(w, r, v, 1<<14)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a name into an id: lower case letters, digits and dashes, at most 40 characters.
func Slug(name string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}
