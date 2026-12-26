package landing

import (
	"strings"
	"testing"
)

func TestLegalPages(t *testing.T) {
	s := newSite(t)
	s.m.st.Content.Contact.Email = "hola@tv.example"
	s.m.st.Content.Contact.Phone = "<script>"
	s.m.st.Settings.Enabled = false // a platform still points here
	for page, want := range map[string]string{"privacidad": "Cuando conectas Facebook", "terminos": "Lo que transmites", "eliminar-datos": "Integraciones comerciales"} {
		code, body := s.call("GET", "/"+page, nil, nil)
		if code != 200 || !strings.Contains(body, want) || !strings.Contains(body, "mailto:hola@tv.example") || strings.Contains(body, "<script>") {
			t.Errorf("%s: %d %.200s", page, code, body)
		}
	}
}
