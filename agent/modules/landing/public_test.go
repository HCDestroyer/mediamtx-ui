package landing

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

func TestPublicSiteHidesInactivePlansAndPayLinks(t *testing.T) {
	s := newSite(t)
	s.m.st.Plans[0].Active = false
	s.m.st.Plans[1].PayLink = "https://pay.example/secret"
	var ps PublicSite
	code, body := s.call("GET", "/api/sitio/site", nil, &ps)
	if code != 200 || strings.Contains(body, "pay.example") || strings.Contains(body, "telegram") {
		t.Fatalf("%d %s", code, body)
	}
	if len(ps.Plans) != 7 || ps.Plans[0].ID != "tv-crecimiento" {
		t.Fatalf("plans: %+v", ps.Plans)
	}
	// No transfer details yet: transfer is off. The link is on because a plan has one, even with no general url.
	s.m.st.Settings.Payments.Link.Enabled = true
	s.call("GET", "/api/sitio/site", nil, &ps)
	if ps.Payments.Transfer.Enabled || !ps.Payments.Link.Enabled || !ps.Payments.Contact.Enabled {
		t.Fatalf("payments: %+v", ps.Payments)
	}
	s.m.st.Plans[1].PayLink = ""
	s.m.st.Settings.Payments.Transfer.Details = "Banco Industrial 123"
	s.call("GET", "/api/sitio/site", nil, &ps)
	if !ps.Payments.Transfer.Enabled || ps.Payments.Link.Enabled {
		t.Fatalf("payments: %+v", ps.Payments)
	}
}

func TestLeadsAndTheHoneypot(t *testing.T) {
	s := newSite(t)
	var out map[string]string
	if code, body := s.call("POST", "/api/sitio/leads", map[string]string{"name": "Bot", "email": "b@b.co", "website": "http://spam"}, &out); code != 201 || out["id"] == "" {
		t.Fatalf("honeypot: %d %s", code, body)
	}
	if len(s.m.st.Leads) != 0 {
		t.Fatal("the trap kept a lead")
	}
	for name, in := range map[string]map[string]string{
		"no name":    {"email": "a@b.co"},
		"no contact": {"name": "Ana"},
		"bad email":  {"name": "Ana", "email": "ana@"},
	} {
		if code, _ := s.call("POST", "/api/sitio/leads", in, nil); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	long := strings.Repeat("x", 3000)
	if code, _ := s.call("POST", "/api/sitio/leads", map[string]string{"name": "  Ana \n Pérez ", "phone": "5555", "message": long}, nil); code != 201 {
		t.Fatal(code)
	}
	l := s.m.st.Leads[0]
	if l.Name != "Ana Pérez" || len(l.Message) != 2000 || l.Status != "new" {
		t.Fatalf("lead: %+v", l)
	}
	var sum Summary
	s.call("GET", "/api/v1/landing/summary", nil, &sum)
	if sum.NewLeads != 1 {
		t.Fatalf("summary: %+v", sum)
	}
}

func TestOrdersReceiptsAndStatus(t *testing.T) {
	s := newSite(t)
	s.m.st.Settings.Payments.Transfer.Details = "Banco Industrial 123"
	order := func(plan, method string, yearly bool) (int, OrderView) {
		var v OrderView
		code, _ := s.call("POST", "/api/sitio/orders", map[string]any{"plan": plan, "method": method, "yearly": yearly, "name": "Ana",
			"email": "ana@sol.gt"}, &v)
		return code, v
	}
	for name, c := range map[string][2]string{
		"quote plan":   {"tv-operador", "transfer"},
		"unknown plan": {"nope", "transfer"},
		"link off":     {"hotel", "link"},
		"bad method":   {"hotel", "cash"},
	} {
		if code, _ := order(c[0], c[1], false); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	s.m.st.Plans[0].Active = false
	if code, _ := order("tv-inicio", "transfer", false); code != 400 {
		t.Errorf("inactive plan: %d", code)
	}

	code, v := order("hotel", "transfer", true)
	if code != 201 || v.Token == "" || v.Total != 13740 || !v.Yearly || v.TransferDetails != "Banco Industrial 123" || v.PayLink != "" ||
		v.Status != "pending" || !strings.HasPrefix(v.Ref, "N-") || len(v.Ref) != 7 {
		t.Fatalf("order %d: %+v", code, v)
	}
	if strings.Contains(string(mustRead(t, filepath.Join(s.dir, stateFile))), v.Token) {
		t.Fatal("the token is stored in clear")
	}
	var got OrderView
	if code, _ := s.call("GET", "/api/sitio/orders/"+v.ID+"?t="+v.Token, nil, &got); code != 200 || got.Token != "" || got.Ref != v.Ref {
		t.Fatalf("status %d: %+v", code, got)
	}
	if code, _ := s.call("GET", "/api/sitio/orders/"+v.ID+"?t=wrong", nil, nil); code != 404 {
		t.Fatalf("wrong token: %d", code)
	}
	if code, _ := s.call("PUT", "/api/sitio/orders/"+v.ID+"/receipt?t=wrong", pngBytes, nil); code != 404 {
		t.Fatalf("receipt with a wrong token: %d", code)
	}
	if code, _ := s.call("PUT", "/api/sitio/orders/"+v.ID+"/receipt?t="+v.Token, []byte("<html>hola</html>"), nil); code != 400 {
		t.Fatalf("receipt of a wrong type: %d", code)
	}
	if code, body := s.call("PUT", "/api/sitio/orders/"+v.ID+"/receipt?t="+v.Token, pngBytes, &got); code != 200 || got.Status != "review" || !got.Receipt {
		t.Fatalf("receipt %d: %s", code, body)
	}
	code, body := s.call("GET", "/api/v1/landing/orders/"+v.ID+"/receipt", nil, nil)
	if code != 200 || body != string(pngBytes) {
		t.Fatalf("receipt download %d", code)
	}

	var o Order
	if code, body := s.call("PUT", "/api/v1/landing/orders/"+v.ID, map[string]string{"status": "paid", "note": "ok"}, &o); code != 200 ||
		o.Status != "paid" || len(o.History) != 3 || o.History[2].By != "ana" || o.History[1].By != "cliente" {
		t.Fatalf("mark paid %d: %s", code, body)
	}
	if code, _ := s.call("PUT", "/api/sitio/orders/"+v.ID+"/receipt?t="+v.Token, pngBytes, nil); code != 409 {
		t.Fatalf("receipt after paid: %d", code)
	}
	var list []map[string]any
	_, body = s.call("GET", "/api/v1/landing/orders", nil, &list)
	if len(list) != 1 || strings.Contains(body, "tokenHash") {
		t.Fatalf("orders: %s", body)
	}
	if code, _ := s.call("DELETE", "/api/v1/landing/orders/"+v.ID, nil, nil); code != 204 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(s.dir, receiptDir, v.ID)); !os.IsNotExist(err) {
		t.Fatal("the receipt outlived its order")
	}
}

func TestPayLinkCarriesTheReference(t *testing.T) {
	s := newSite(t)
	s.m.st.Settings.Payments.Link.Enabled = true
	s.m.st.Settings.Payments.Link.URL = "https://pay.example/general?x=1"
	s.m.st.Plans[3].PayLink = "https://pay.example/hotel/{ref}"
	var v OrderView
	s.call("POST", "/api/sitio/orders", map[string]any{"plan": "hotel", "method": "link", "name": "Ana", "phone": "1"}, &v)
	if v.PayLink != "https://pay.example/hotel/"+v.Ref {
		t.Fatalf("plan link: %+v", v)
	}
	s.call("POST", "/api/sitio/orders", map[string]any{"plan": "radio-basica", "method": "link", "name": "Ana", "phone": "1"}, &v)
	if v.PayLink != "https://pay.example/general?x=1&ref="+v.Ref || v.TransferDetails != "" {
		t.Fatalf("general link: %+v", v)
	}
	if got := withRef("https://p.co/a#top", "N-AAAAA"); got != "https://p.co/a?ref=N-AAAAA#top" {
		t.Fatal(got)
	}
}

func TestPublicWritesAreLimited(t *testing.T) {
	s := newSite(t)
	for i := range writesPerMinute {
		if code, _ := s.call("POST", "/api/sitio/leads", map[string]string{"name": "Ana", "phone": "1"}, nil); code != 201 {
			t.Fatalf("write %d: %d", i, code)
		}
	}
	if code, _ := s.call("POST", "/api/sitio/orders", map[string]string{"plan": "hotel"}, nil); code != 429 {
		t.Fatalf("over the limit: %d", code)
	}
	s.ip = "198.51.100.2" // another address has its own count
	if code, _ := s.call("POST", "/api/sitio/leads", map[string]string{"name": "Ana", "phone": "1"}, nil); code != 201 {
		t.Fatalf("other address: %d", code)
	}
	s.now = s.now.Add(rateWindow)
	s.ip = "203.0.113.7"
	if code, _ := s.call("POST", "/api/sitio/leads", map[string]string{"name": "Ana", "phone": "1"}, nil); code != 201 {
		t.Fatalf("a minute later: %d", code)
	}
	big := map[string]string{"name": "Ana", "phone": "1", "message": strings.Repeat("x", publicBody)}
	if code, _ := s.call("POST", "/api/sitio/leads", big, nil); code != 400 {
		t.Fatalf("body over 16 KB: %d", code)
	}
}

func TestMediaUploadAndTraversal(t *testing.T) {
	s := newSite(t)
	var f MediaFile
	if code, body := s.call("POST", "/api/v1/landing/media?name=../../Logo%20Hotel.PNG", pngBytes, &f); code != 201 ||
		!strings.HasPrefix(f.Name, "logo-hotel-") || !strings.HasSuffix(f.Name, ".png") || f.Type != "image/png" {
		t.Fatalf("upload %d: %s", code, body)
	}
	if code, _ := s.call("POST", "/api/v1/landing/media", []byte("#!/bin/sh\necho"), nil); code != 400 {
		t.Fatalf("not an image: %d", code)
	}
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	var sf MediaFile
	s.call("POST", "/api/v1/landing/media?name=icon.svg", svg, &sf)
	if sf.Type != "image/svg+xml" {
		t.Fatalf("svg: %+v", sf)
	}
	if code, body := s.call("GET", "/sitio/media/"+f.Name, nil, nil); code != 200 || body != string(pngBytes) {
		t.Fatalf("serve: %d", code)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "secret.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/sitio/media/..%2Fsecret.png", "/sitio/media/..%2F..%2Flanding.json", "/sitio/media/%2e%2e%2fsecret.png",
		"/sitio/media/..%5Csecret.png", "/sitio/media/x.json", "/sitio/media/../landing.json"} {
		if code, body := s.call("GET", p, nil, nil); code == 200 && !strings.Contains(body, "<html") {
			t.Errorf("%s answered %d", p, code)
		}
	}
	var list []MediaFile
	s.call("GET", "/api/v1/landing/media", nil, &list)
	if len(list) != 2 {
		t.Fatalf("media: %+v", list)
	}
	if code, _ := s.call("DELETE", "/api/v1/landing/media/"+f.Name, nil, nil); code != 204 {
		t.Fatal(code)
	}
	if code, _ := s.call("DELETE", "/api/v1/landing/media/..%2Flanding.json", nil, nil); code != 404 {
		t.Fatalf("delete traversal: %d", code)
	}
	if _, err := os.Stat(filepath.Join(s.dir, stateFile)); err != nil {
		t.Fatal(err)
	}
}

func TestResetBringsBackTheFactoryPlans(t *testing.T) {
	s := newSite(t)
	s.call("PUT", "/api/v1/landing/plans", []Plan{{ID: "x", Name: "X", Period: "once"}}, nil)
	var plans []Plan
	if code, _ := s.call("POST", "/api/v1/landing/reset", map[string]string{"part": "plans"}, &plans); code != 200 || len(plans) != 8 {
		t.Fatalf("%d %d", code, len(plans))
	}
	if code, _ := s.call("POST", "/api/v1/landing/reset", map[string]string{"part": "orders"}, nil); code != 400 {
		t.Fatal(code)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestClientIPBehindProxy(t *testing.T) {
	for _, c := range []struct{ remote, forwarded, want string }{
		{"127.0.0.1:5000", "203.0.113.7", "203.0.113.7"},
		{"10.0.0.2:5000", "203.0.113.7", "203.0.113.7"},
		{"10.0.0.2:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"}, // the first hop is the visitor's own claim
		{"10.0.0.2:5000", "", "10.0.0.2"},
		{"10.0.0.2:5000", "not an address", "10.0.0.2"},
		{"203.0.113.9:5000", "198.51.100.1", "203.0.113.9"}, // not a proxy of ours
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, %q) = %s, want %s", c.remote, c.forwarded, got, c.want)
		}
	}
}
