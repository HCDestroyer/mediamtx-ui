package landing

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"nodo/agent/internal/httpx"
)

// publicRoutes adds the API the landing calls, without a session and with a limit per address.
func (m *Module) publicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sitio/site", m.publicSite)
	mux.HandleFunc("POST /api/sitio/leads", m.postLead)
	mux.HandleFunc("POST /api/sitio/orders", m.postOrder)
	mux.HandleFunc("GET /api/sitio/orders/{id}", m.getOrder)
	mux.HandleFunc("PUT /api/sitio/orders/{id}/receipt", m.putReceipt)
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// PublicSite is what the landing needs, without anything private.
type PublicSite struct {
	Content   Content    `json:"content"`
	Plans     []Plan     `json:"plans"`
	Downloads []Download `json:"downloads"`
	Payments  struct {
		Transfer struct {
			Enabled bool `json:"enabled"`
		} `json:"transfer"`
		Link struct {
			Enabled bool   `json:"enabled"`
			Label   string `json:"label"`
		} `json:"link"`
		Contact struct {
			Enabled bool   `json:"enabled"`
			Label   string `json:"label"`
		} `json:"contact"`
	} `json:"payments"`
}

// site is the public view of the state. The caller holds mu.
func (m *Module) site() PublicSite {
	var s PublicSite
	s.Content = m.st.Content
	s.Plans, s.Downloads = []Plan{}, m.publicDownloads()
	pay := m.st.Settings.Payments
	anyLink := pay.Link.URL != ""
	for _, p := range m.st.Plans {
		if !p.Active {
			continue
		}
		anyLink = anyLink || p.PayLink != ""
		p.PayLink = ""
		s.Plans = append(s.Plans, p)
	}
	s.Payments.Transfer.Enabled = pay.Transfer.Enabled && pay.Transfer.Details != ""
	s.Payments.Link.Enabled = pay.Link.Enabled && anyLink
	s.Payments.Link.Label = pay.Link.Label
	s.Payments.Contact.Enabled = pay.Contact.Enabled
	s.Payments.Contact.Label = pay.Contact.Label
	return s
}

func (m *Module) publicSite(w http.ResponseWriter, r *http.Request) {
	if !m.allow(w, r, false) {
		return
	}
	m.mu.Lock()
	s := m.site()
	m.mu.Unlock()
	w.Header().Set("Cache-Control", "no-cache")
	httpx.WriteJSON(w, http.StatusOK, s)
}

// contactInput is what the visitor writes in the contact and order forms. Website is a trap field people never see.
type contactInput struct {
	Name     string `json:"name"`
	Company  string `json:"company"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Interest string `json:"interest"`
	Message  string `json:"message"`
	Website  string `json:"website"`
}

// clean trims the fields; a name and a way to answer (email or phone) are required.
func (in contactInput) clean() (contactInput, error) {
	out := contactInput{Name: cleanText(in.Name, 120), Company: cleanText(in.Company, 120), Phone: cleanText(in.Phone, 40),
		Interest: cleanText(in.Interest, 80), Message: cleanBlock(in.Message, 2000)}
	email, err := cleanEmail(in.Email)
	if err != nil {
		return out, err
	}
	out.Email = email
	if out.Name == "" {
		return out, fmt.Errorf("%w: falta el nombre", ErrInvalid)
	}
	if out.Email == "" && out.Phone == "" {
		return out, fmt.Errorf("%w: deja un correo o un teléfono para responderte", ErrInvalid)
	}
	return out, nil
}

func (m *Module) postLead(w http.ResponseWriter, r *http.Request) {
	if !m.allow(w, r, true) {
		return
	}
	var in contactInput
	if !decodePublic(w, r, &in) {
		return
	}
	if in.Website != "" { // a bot filled the trap: it looks sent, nothing is kept
		httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": randomHex(8)})
		return
	}
	c, err := in.clean()
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	if !m.allowNew(w, r, "leads") {
		m.mu.Unlock()
		return
	}
	if !m.leadRoom() {
		m.mu.Unlock()
		m.log.Warn("no room for another request: close or delete some", "max", maxLeads)
		refuse(w, http.StatusServiceUnavailable, 0, "ahora no podemos recibir más solicitudes por aquí, escríbenos por los datos de contacto")
		return
	}
	l := Lead{ID: randomHex(8), Created: m.now().Unix(), Name: c.Name, Company: c.Company, Email: c.Email, Phone: c.Phone,
		Interest: c.Interest, Message: c.Message, Status: "new"}
	m.st.Leads = append(m.st.Leads, l)
	err = m.save()
	n := m.st.Settings.Notify
	m.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	m.notify(n, "lead.new", leadText(l), map[string]any{"lead": l})
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": l.ID})
}

type orderInput struct {
	contactInput
	Plan   string `json:"plan"`
	Yearly bool   `json:"yearly"`
	Method string `json:"method"`
}

// OrderView is what the customer sees of an order.
type OrderView struct {
	ID              string  `json:"id"`
	Ref             string  `json:"ref"`
	Token           string  `json:"token,omitempty"`
	Status          string  `json:"status"`
	PlanName        string  `json:"planName"`
	Total           float64 `json:"total"`
	Currency        string  `json:"currency"`
	Period          string  `json:"period"`
	Yearly          bool    `json:"yearly"`
	Method          string  `json:"method"`
	PayLink         string  `json:"payLink,omitempty"`
	TransferDetails string  `json:"transferDetails,omitempty"`
	Receipt         bool    `json:"receipt"`
}

// view is what the customer sees of an order. The caller holds mu.
func (m *Module) view(o Order) OrderView {
	v := OrderView{ID: o.ID, Ref: o.Ref, Status: o.Status, PlanName: o.PlanName, Total: o.Total, Currency: o.Currency,
		Period: o.Period, Yearly: o.Yearly, Method: o.Method, Receipt: o.Receipt != nil}
	pay := m.st.Settings.Payments
	switch o.Method {
	case "link":
		link := pay.Link.URL
		if p, ok := m.plan(o.Plan); ok && p.PayLink != "" {
			link = p.PayLink
		}
		v.PayLink = withRef(link, o.Ref)
	case "transfer":
		v.TransferDetails = pay.Transfer.Details
	}
	return v
}

// methodOpen tells whether a payment method may be used for a plan. The caller holds mu.
func (m *Module) methodOpen(method string, p Plan) bool {
	pay := m.st.Settings.Payments
	switch method {
	case "transfer":
		return pay.Transfer.Enabled && pay.Transfer.Details != ""
	case "link":
		return pay.Link.Enabled && (p.PayLink != "" || pay.Link.URL != "")
	case "contact":
		return pay.Contact.Enabled
	}
	return false
}

func (m *Module) postOrder(w http.ResponseWriter, r *http.Request) {
	if !m.allow(w, r, true) {
		return
	}
	var in orderInput
	if !decodePublic(w, r, &in) {
		return
	}
	if in.Website != "" { // the trap: a believable answer, nothing kept
		httpx.WriteJSON(w, http.StatusCreated, OrderView{ID: randomHex(8), Ref: randomRef(), Status: "pending", Method: in.Method})
		return
	}
	c, err := in.clean()
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	p, ok := m.plan(in.Plan)
	switch {
	case !ok || !p.Active:
		m.mu.Unlock()
		fail(w, fmt.Errorf("%w: ese plan no está disponible", ErrInvalid))
		return
	case p.Price <= 0:
		m.mu.Unlock()
		fail(w, fmt.Errorf("%w: ese plan se cotiza: envía una solicitud", ErrInvalid))
		return
	case !m.methodOpen(in.Method, p):
		m.mu.Unlock()
		fail(w, fmt.Errorf("%w: esa forma de pago no está disponible", ErrInvalid))
		return
	}
	if !m.allowNew(w, r, "orders") {
		m.mu.Unlock()
		return
	}
	if !m.orderRoom() {
		m.mu.Unlock()
		m.log.Warn("no room for another order: delete the ones not needed", "max", maxOrders)
		refuse(w, http.StatusServiceUnavailable, 0, "ahora no podemos recibir más pedidos por aquí, escríbenos por los datos de contacto")
		return
	}
	now := m.now().Unix()
	yearly := in.Yearly && p.Period == "month"
	token := randomHex(24)
	o := Order{ID: randomHex(8), Ref: m.newRef(), Created: now, Updated: now, Plan: p.ID, PlanName: p.Name, Period: p.Period,
		Yearly: yearly, Total: orderTotal(p, yearly, m.st.Content.Pricing.YearlyDiscount), Currency: m.st.Content.Pricing.Currency,
		Method: in.Method, Customer: Customer{Name: c.Name, Company: c.Company, Email: c.Email, Phone: c.Phone}, Message: c.Message,
		Status: "pending", History: []OrderEvent{{At: now, Status: "pending", By: "cliente"}}}
	m.st.Orders = append(m.st.Orders, storedOrder{Order: o, TokenHash: hashToken(token)})
	err = m.save()
	v := m.view(o)
	n := m.st.Settings.Notify
	m.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	m.notify(n, "order.new", orderText(o), map[string]any{"order": o})
	v.Token = token
	httpx.WriteJSON(w, http.StatusCreated, v)
}

// customerOrder finds an order by id and the customer's token. The caller holds mu.
func (m *Module) customerOrder(r *http.Request) int {
	i := m.orderIndex(r.PathValue("id"))
	if i < 0 {
		return -1
	}
	want, got := m.st.Orders[i].TokenHash, hashToken(r.URL.Query().Get("t"))
	if subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		return -1
	}
	return i
}

func (m *Module) getOrder(w http.ResponseWriter, r *http.Request) {
	if !m.allow(w, r, false) {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.customerOrder(r)
	if i < 0 {
		fail(w, fmt.Errorf("%w: pedido no encontrado", ErrNotFound))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, m.view(m.st.Orders[i].Order))
}

// receiptType is the type of a receipt by its first bytes: JPEG, PNG, WebP or PDF; "" is anything else.
func receiptType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(b, []byte("%PDF-")):
		return "application/pdf"
	}
	return ""
}

func (m *Module) putReceipt(w http.ResponseWriter, r *http.Request) {
	if !m.allow(w, r, true) {
		return
	}
	m.mu.Lock()
	i := m.customerOrder(r)
	status := ""
	if i >= 0 {
		status = m.st.Orders[i].Status
	}
	m.mu.Unlock()
	if i < 0 {
		fail(w, fmt.Errorf("%w: pedido no encontrado", ErrNotFound))
		return
	}
	if status != "pending" && status != "review" {
		httpx.WriteError(w, http.StatusConflict, "este pedido ya no recibe comprobantes")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, receiptMax+1))
	if err != nil {
		fail(w, fmt.Errorf("%w: no se pudo leer el archivo", ErrInvalid))
		return
	}
	if len(body) > receiptMax {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "el comprobante pasa de 5 MB")
		return
	}
	ctype := receiptType(body)
	if ctype == "" {
		fail(w, fmt.Errorf("%w: el comprobante es una foto (JPG, PNG, WebP) o un PDF", ErrInvalid))
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if i = m.customerOrder(r); i < 0 { // deleted meanwhile
		fail(w, fmt.Errorf("%w: pedido no encontrado", ErrNotFound))
		return
	}
	o := &m.st.Orders[i].Order
	if !m.receiptRoom(o.ID, int64(len(body))) {
		m.log.Warn("no room for another receipt: delete orders not needed", "maxBytes", int64(receiptsMax))
		refuse(w, http.StatusServiceUnavailable, 0, "ahora no podemos guardar más comprobantes, envíalo por los datos de contacto con la referencia "+o.Ref)
		return
	}
	p := filepath.Join(m.dir, receiptDir, o.ID)
	if err := os.WriteFile(p+".tmp", body, 0o600); err != nil {
		fail(w, err)
		return
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		fail(w, err)
		return
	}
	now := m.now().Unix()
	o.Receipt = &Receipt{Type: ctype, Size: int64(len(body)), At: now}
	o.Updated = now
	if o.Status != "review" {
		o.Status = "review"
		o.History = append(o.History, OrderEvent{At: now, Status: "review", By: "cliente"})
	}
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	m.notify(m.st.Settings.Notify, "order.receipt", receiptText(*o), map[string]any{"order": *o})
	httpx.WriteJSON(w, http.StatusOK, m.view(*o))
}
