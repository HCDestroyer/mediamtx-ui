package landing

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/http"

	"nodo/agent/internal/web"
)

// The platforms ask every application for these pages, and read them without running scripts: they are plain HTML.

//go:embed legal.html
var legalHTML string

var legalPage = template.Must(template.New("legal").Parse(legalHTML))

const legalUpdated = "26 de diciembre de 2026"

var legalTitles = map[string]string{"privacidad": "Política de privacidad", "terminos": "Términos del servicio", "eliminar-datos": "Eliminar mis datos"}

func (m *Module) legalRoutes(mux *http.ServeMux) {
	for page, title := range legalTitles {
		mux.HandleFunc("GET /"+page, func(w http.ResponseWriter, _ *http.Request) { m.serveLegal(w, page, title) })
	}
}

// serveLegal answers also with the site off: an application of a platform still points here.
func (m *Module) serveLegal(w http.ResponseWriter, page, title string) {
	m.mu.Lock()
	c := m.st.Content
	m.mu.Unlock()
	v := map[string]string{"Page": page, "Title": title, "Updated": legalUpdated, "Brand": c.Brand.Name, "Address": c.Contact.Address, "Email": c.Contact.Email, "Phone": c.Contact.Phone}
	if v["Brand"] == "" {
		v["Brand"] = "Nodo"
	}
	var b bytes.Buffer
	if err := legalPage.Execute(&b, v); err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	web.SecurePage(h, web.Policy(b.Bytes()))
	_, _ = w.Write(b.Bytes())
}
