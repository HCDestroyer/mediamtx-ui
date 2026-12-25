package landing

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClientIPBehindProxy(t *testing.T) {
	for _, c := range []struct{ remote, forwarded, want string }{
		{"127.0.0.1:5000", "203.0.113.7", "203.0.113.7"},
		{"10.0.0.2:5000", "203.0.113.7", "203.0.113.7"},
		{"10.0.0.2:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"}, // the first hop is the visitor's own claim
		{"10.0.0.2:5000", "", "10.0.0.2"},
		{"10.0.0.2:5000", "not an address", "10.0.0.2"},
		{"203.0.113.9:5000", "198.51.100.1", "203.0.113.9"}, // not a proxy of ours
		{"127.0.0.1:5000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2::9]:5000", "", "2001:db8:1:2::/64"},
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

func (s *site) lead() (int, string) {
	s.t.Helper()
	return s.call("POST", "/api/sitio/leads", map[string]string{"name": "Ana", "phone": "1"}, nil)
}

func (s *site) order() (int, OrderView, string) {
	s.t.Helper()
	var v OrderView
	code, body := s.call("POST", "/api/sitio/orders", map[string]string{"plan": "hotel", "method": "transfer", "name": "Ana", "phone": "1"}, &v)
	return code, v, body
}

func TestNewEntriesPerHour(t *testing.T) {
	s := newSite(t)
	s.m.st.Settings.Payments.Transfer.Details = "Banco 123"
	for i := range newPerHourAddr {
		s.now = s.now.Add(10 * time.Second) // slowly: the limit per minute has nothing to say
		if code, _ := s.lead(); code != 201 {
			t.Fatalf("lead %d: %d", i, code)
		}
	}
	if code, _ := s.lead(); code != 429 {
		t.Fatalf("one address, over the hour: %d", code)
	}
	for i := newPerHourAddr; i < newPerHour; i++ {
		s.ip = fmt.Sprintf("10.0.1.%d", i)
		if code, _ := s.lead(); code != 201 {
			t.Fatalf("lead %d: %d", i, code)
		}
	}
	s.ip = "10.0.2.1"
	if code, body := s.lead(); code != 503 || !strings.Contains(body, "más tarde") {
		t.Fatalf("the whole site, over the hour: %d %s", code, body)
	}
	if code, _, body := s.order(); code != 201 { // orders have their own count
		t.Fatalf("order: %d %s", code, body)
	}
	s.now = s.now.Add(time.Hour)
	if code, _ := s.lead(); code != 201 {
		t.Fatalf("an hour later: %d", code)
	}
}

func TestAFullStoreKeepsWhatMatters(t *testing.T) {
	s := newSite(t)
	s.m.st.Settings.Payments.Transfer.Details = "Banco 123"
	fill := func(o Order) {
		s.m.st.Orders = nil
		for i := range maxOrders {
			o.ID = fmt.Sprintf("%016x", i)
			s.m.st.Orders = append(s.m.st.Orders, storedOrder{Order: o})
		}
	}
	long := s.now.AddDate(-1, 0, 0).Unix()
	receipt := &Receipt{Type: "image/png", Size: 10}
	for name, o := range map[string]Order{
		"paid":                    {Status: "paid", Updated: long},
		"in review":               {Status: "review", Updated: long, Receipt: receipt},
		"rejected with a receipt": {Status: "rejected", Updated: long, Receipt: receipt},
		"pending since yesterday": {Status: "pending", Updated: s.now.AddDate(0, 0, -1).Unix()},
		"pending with a note":     {Status: "pending", Updated: long, Note: "paga el lunes"},
	} {
		fill(o)
		if code, _, body := s.order(); code != 503 || !strings.Contains(body, "pedidos") {
			t.Errorf("%s: %d %s", name, code, body)
		}
		if len(s.m.st.Orders) != maxOrders {
			t.Errorf("%s: %d orders left", name, len(s.m.st.Orders))
		}
	}
	for name, o := range map[string]Order{
		"rejected without a receipt": {Status: "rejected", Updated: s.now.Unix()},
		"pending for months":         {Status: "pending", Updated: long},
	} {
		fill(Order{Status: "paid"})
		o.ID = "gone"
		s.m.st.Orders[4000].Order = o
		if code, _, body := s.order(); code != 201 {
			t.Errorf("%s: %d %s", name, code, body)
		}
		if len(s.m.st.Orders) != maxOrders || s.m.orderIndex("gone") >= 0 {
			t.Errorf("%s: it stayed", name)
		}
	}

	for i := range maxLeads {
		s.m.st.Leads = append(s.m.st.Leads, Lead{ID: fmt.Sprint(i), Status: "new", Created: s.now.Unix()})
	}
	if code, body := s.lead(); code != 503 || !strings.Contains(body, "solicitudes") {
		t.Fatalf("full of new requests: %d %s", code, body)
	}
	s.m.st.Leads[7].Status = "closed"
	if code, _ := s.lead(); code != 201 || s.m.leadIndex("7") >= 0 || s.m.leadIndex("0") < 0 {
		t.Fatalf("one closed: %d", code)
	}
}

func TestReceiptsHaveAQuota(t *testing.T) {
	s := newSite(t)
	s.m.st.Settings.Payments.Transfer.Details = "Banco 123"
	_, v, _ := s.order()
	path := "/api/sitio/orders/" + v.ID + "/receipt?t=" + v.Token
	s.m.st.Orders = append(s.m.st.Orders, storedOrder{Order: Order{ID: "big", Status: "paid", Receipt: &Receipt{Size: receiptsMax - 1}}})
	if code, body := s.call("PUT", path, pngBytes, nil); code != 503 || !strings.Contains(body, v.Ref) {
		t.Fatalf("over the quota: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(s.dir, receiptDir, v.ID)); !os.IsNotExist(err) {
		t.Fatal("it was kept all the same")
	}
	s.m.st.Orders[1].Receipt.Size = receiptsMax - int64(len(pngBytes))
	for range 2 { // sent again, it takes the place of its first one
		if code, body := s.call("PUT", path, pngBytes, nil); code != 200 {
			t.Fatalf("within the quota: %d %s", code, body)
		}
	}
}

func TestACrowdOfAddressesFreesNobody(t *testing.T) {
	now := time.Unix(1797650000, 0)
	m := &Module{rate: map[string]*window{}}
	for range newPerHourAddr + 1 {
		m.hit("n:203.0.113.7", newPerHourAddr, time.Hour, now)
	}
	for i := range 3 * maxRate {
		now = now.Add(time.Millisecond / 2)
		m.hit(fmt.Sprintf("n:crowd-%d", i), newPerHourAddr, time.Hour, now)
		if len(m.rate) > maxRate {
			t.Fatalf("%d addresses kept", len(m.rate))
		}
	}
	if ok, wait := m.hit("n:203.0.113.7", newPerHourAddr, time.Hour, now); ok || wait <= 0 {
		t.Fatal("the crowd set free the address being held back")
	}
}
