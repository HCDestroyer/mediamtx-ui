package iptv

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"
	"unicode/utf8"
)

// The TV's account screens (contract §6). The device status tells the app which screen a subscriber's state calls
// for; for the payment reminder and the payment screen the app then asks GET /nodo/v1/equipo/cuenta, which for a
// subscriber of Argos reads GET /iptv/abonados/{servicio_id}/estado-cuenta (§4.2). Argos is asked only then, and
// its answer is kept a few minutes per service (its limit is 30 a minute per service); when Argos does not answer,
// the TV shows the last answer, marked stale, and the support phone.

// TV screens for a subscriber's state.
const (
	ScreenInstall  = "instalacion"  // pendiente: no channels, a message about the installation
	ScreenReminder = "recordatorio" // activo with an overdue invoice: channels and a payment reminder
	ScreenPayment  = "pago"         // corte: the payment screen
	ScreenNoAccess = "sin_acceso"   // baja
)

// screenFor maps a subscriber to the screen the TV shows, or "" for plain channels. A site never shows payment
// screens: its TVs ask the guest to call reception.
func screenFor(sub Subscriber) string {
	switch {
	case sub.State == StatePending:
		return ScreenInstall
	case sub.State == StateGone:
		return ScreenNoAccess
	case sub.Kind == KindSite:
		return ""
	case sub.State == StateCut:
		return ScreenPayment
	case sub.Overdue:
		return ScreenReminder
	}
	return ""
}

// Invoice is an overdue invoice as the TV shows it.
type Invoice struct {
	Number  string `json:"number"`
	Total   string `json:"total"`
	DueDate string `json:"dueDate"`
}

// Statement is what the payment screens show.
type Statement struct {
	Screen      string    `json:"screen"`
	Balance     string    `json:"balance,omitempty"`
	Currency    string    `json:"currency,omitempty"`
	Invoices    []Invoice `json:"invoices"`
	Reference   string    `json:"paymentReference,omitempty"`
	PaymentLink string    `json:"paymentLink,omitempty"` // empty when the company has no payment gateway
	// Instructions, Accounts and the QR come from Argos when it sends them, else from Nodo's payment setup.
	Instructions string       `json:"instructions,omitempty"`
	Accounts     []PayAccount `json:"accounts,omitempty"`
	QR           string       `json:"qr,omitempty"`      // text the TV shows as a QR code
	QRImage      string       `json:"qrImage,omitempty"` // a QR picture (data: URL), shown as it is
	Support      string       `json:"support,omitempty"`
	ExpiresAt    int64        `json:"expiresAt,omitempty"` // subscribers of Nodo: when the service ends
	UpdatedAt    int64        `json:"updatedAt,omitempty"`
	Stale        bool         `json:"stale,omitempty"` // Argos did not answer: this is the last known answer
	Unavailable  bool         `json:"unavailable,omitempty"`
}

// argosStatement is the answer of GET /iptv/abonados/{servicio_id}/estado-cuenta.
type argosStatement struct {
	Saldo     json.Number `json:"saldo"`
	Moneda    string      `json:"moneda"`
	Facturas  []argosBill `json:"facturas_vencidas"`
	Facturas2 []argosBill `json:"facturas"` // accepted too, in case Argos names it so
	Ref       string      `json:"referencia_pago"`
	Enlace    *string     `json:"enlace_pago"`
	// Optional (proposed for the contract): how the company takes payments, so the TV shows Argos's own data.
	Telefono      string         `json:"telefono_soporte"`
	Instrucciones string         `json:"instrucciones_pago"`
	Cuentas       []argosAccount `json:"cuentas_pago"`
	QR            string         `json:"qr_pago"`
}

type argosAccount struct {
	Banco   string `json:"banco"`
	Tipo    string `json:"tipo"`
	Numero  string `json:"numero"`
	Titular string `json:"titular"`
}

type argosBill struct {
	Numero      string      `json:"numero"`
	Total       json.Number `json:"total"`
	Vencimiento string      `json:"vencimiento"`
}

const statementFor = 5 * time.Minute

type cachedStatement struct {
	st      Statement
	fetched time.Time
}

// statements keeps Argos's answers per service, and makes one call at a time per service.
type statements struct {
	mu    sync.Mutex
	cache map[string]cachedStatement
	busy  map[string]*sync.Mutex
}

func (s *statements) lock(service string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy == nil {
		s.busy, s.cache = map[string]*sync.Mutex{}, map[string]cachedStatement{}
	}
	l := s.busy[service]
	if l == nil {
		l = &sync.Mutex{}
		s.busy[service] = l
	}
	return l
}

func (s *statements) get(service string) (cachedStatement, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cache[service]
	return c, ok
}

func (s *statements) put(service string, c cachedStatement) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache[service] = c
}

// statement builds what the payment screens show for a subscriber: Argos's answer (or Nodo's own data), completed
// with the payment setup.
func (m *Module) statement(ctx context.Context, sub Subscriber) Statement {
	return m.withPayment(m.accountStatement(ctx, sub), sub)
}

func (m *Module) accountStatement(ctx context.Context, sub Subscriber) Statement {
	st := Statement{Screen: screenFor(sub), Invoices: []Invoice{}, Support: m.config().SupportPhone}
	if st.Screen != ScreenPayment && st.Screen != ScreenReminder {
		return st // nothing to pay: Argos is not asked
	}
	if !sub.Linked() {
		st.ExpiresAt = sub.ExpiresAt // billed by Nodo: the TV shows the end date and the support phone
		return m.billingStatement(st, sub)
	}
	if !m.argosConnected() {
		st.Unavailable = true
		return st
	}
	lock := m.accounts.lock(sub.ArgosService)
	lock.Lock()
	defer lock.Unlock()
	now := m.store.now()
	if c, ok := m.accounts.get(sub.ArgosService); ok && now.Sub(c.fetched) < statementFor {
		return withScreen(c.st, st)
	}
	fresh, ok := m.fetchStatement(ctx, sub)
	if !ok {
		if c, had := m.accounts.get(sub.ArgosService); had {
			last := withScreen(c.st, st)
			last.Stale = true
			return last
		}
		st.Unavailable = true
		return st
	}
	fresh.UpdatedAt = now.Unix()
	m.accounts.put(sub.ArgosService, cachedStatement{st: fresh, fetched: now})
	return withScreen(fresh, st)
}

// withScreen puts the current screen on a kept answer, and the support phone when Argos sent none.
func withScreen(kept, now Statement) Statement {
	kept.Screen = now.Screen
	if kept.Support == "" {
		kept.Support = now.Support
	}
	return kept
}

func (m *Module) fetchStatement(ctx context.Context, sub Subscriber) (Statement, bool) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	status, _, data, err := m.callArgos(ctx, http.MethodGet, "/iptv/abonados/"+url.PathEscape(sub.ArgosService)+"/estado-cuenta", "", nil)
	if err != nil || status != http.StatusOK {
		m.log.Warn("Argos account statement unavailable", "service", sub.ArgosService, "status", status, "error", err)
		return Statement{}, false
	}
	var in argosStatement
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		m.log.Warn("Argos account statement unreadable", "service", sub.ArgosService, "error", err)
		return Statement{}, false
	}
	bills := in.Facturas
	if len(bills) == 0 {
		bills = in.Facturas2
	}
	out := Statement{Balance: in.Saldo.String(), Currency: clean(in.Moneda, 8), Reference: clean(in.Ref, 64), Invoices: make([]Invoice, 0, len(bills))}
	if in.Enlace != nil && validLink(*in.Enlace) {
		out.PaymentLink = *in.Enlace
	}
	out.Support, out.Instructions = clean(in.Telefono, 40), clean(in.Instrucciones, 200)
	if utf8.RuneCountInString(in.QR) <= maxQRText {
		out.QR = clean(in.QR, maxQRText)
	}
	for _, a := range in.Cuentas {
		if len(out.Accounts) == maxPayAccounts {
			break
		}
		if acc := (PayAccount{Bank: clean(a.Banco, 60), Kind: clean(a.Tipo, 30), Number: clean(a.Numero, 40), Holder: clean(a.Titular, 80)}); acc.Number != "" {
			out.Accounts = append(out.Accounts, acc)
		}
	}
	for i, b := range bills {
		if i == 24 {
			break
		}
		out.Invoices = append(out.Invoices, Invoice{Number: clean(b.Numero, 32), Total: b.Total.String(), DueDate: clean(b.Vencimiento, 32)})
	}
	return out, true
}

// validLink accepts only an https address: the TV turns it into a QR code.
func validLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && len(s) <= 512
}

// deviceAccount answers GET /nodo/v1/equipo/cuenta for the device's subscriber.
func (m *Module) deviceAccount(w http.ResponseWriter, r *http.Request) {
	d, ok := m.device(w, r, bearer(r))
	if !ok {
		return
	}
	if d.State != DevEnabled || d.SubscriberID == 0 {
		problem(w, http.StatusConflict, "equipo_no_habilitado", "the device is not enabled for a subscriber")
		return
	}
	sub, err := m.store.Subscriber(d.SubscriberID)
	if err != nil {
		problem(w, http.StatusNotFound, "abonado_no_existe", "the device's subscriber is gone")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeStatusJSON(w, http.StatusOK, m.statement(r.Context(), sub))
}
