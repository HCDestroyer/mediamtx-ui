package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSONAndError(t *testing.T) {
	w := httptest.NewRecorder()
	WriteJSON(w, http.StatusCreated, map[string]int{"n": 1})
	if w.Code != 201 || w.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(w.Body.String()) != `{"n":1}` {
		t.Fatalf("%d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	w = httptest.NewRecorder()
	WriteError(w, http.StatusTeapot, "nope")
	if w.Code != 418 || strings.TrimSpace(w.Body.String()) != `{"error":"nope"}` {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}

func TestDecodeBody(t *testing.T) {
	type in struct{ A int }
	try := func(body string, limit int64) (bool, int) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var v in
		ok := DecodeBodyMax(w, r, &v, limit)
		return ok, w.Code
	}
	if ok, _ := try(`{"A":1}`, 100); !ok {
		t.Error("a valid body was refused")
	}
	if ok, code := try(`{"B":1}`, 100); ok || code != 400 {
		t.Errorf("unknown field: %v %d", ok, code)
	}
	if ok, code := try(`not json`, 100); ok || code != 400 {
		t.Errorf("bad json: %v %d", ok, code)
	}
	if ok, code := try(`{"A":1,"pad":"`+strings.Repeat("x", 200)+`"}`, 50); ok || code != 400 {
		t.Errorf("too large: %v %d", ok, code)
	}
	w := httptest.NewRecorder()
	var v in
	if !DecodeBody(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"A":2}`)), &v) || v.A != 2 {
		t.Error("DecodeBody")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Canal 1 HD":              "canal-1-hd",
		"  --Ñandú & Co.--  ":     "and-co",
		"":                        "",
		strings.Repeat("ab ", 30): "ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-ab-a",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}
