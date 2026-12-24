package landing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"nodo/agent/internal/httpx"
	"nodo/agent/internal/module"
)

// Routes adds the landing, its public API and the panel's API, for administrators only. The route strings are
// written out whole so the history test of internal/api finds every change.
func (m *Module) Routes(r module.Router) {
	m.siteRoutes(r.Mux)
	m.publicRoutes(r.Mux)
	r.Mux.HandleFunc("GET /api/v1/landing/content", r.Admin(m.getContent))
	r.Mux.HandleFunc("PUT /api/v1/landing/content", r.Admin(m.putContent))
	r.Mux.HandleFunc("GET /api/v1/landing/plans", r.Admin(m.getPlans))
	r.Mux.HandleFunc("PUT /api/v1/landing/plans", r.Admin(m.putPlans))
	r.Mux.HandleFunc("GET /api/v1/landing/downloads", r.Admin(m.getDownloads))
	r.Mux.HandleFunc("PUT /api/v1/landing/downloads", r.Admin(m.putDownloads))
	r.Mux.HandleFunc("POST /api/v1/landing/downloads/{id}/files", r.Admin(m.postRelease))
	r.Mux.HandleFunc("DELETE /api/v1/landing/downloads/{id}/files/{version}", r.Admin(m.deleteRelease))
	r.Mux.HandleFunc("GET /api/v1/landing/settings", r.Admin(m.getSettings))
	r.Mux.HandleFunc("PUT /api/v1/landing/settings", r.Admin(m.putSettings))
	r.Mux.HandleFunc("POST /api/v1/landing/settings/test", r.Admin(m.testNotify))
	r.Mux.HandleFunc("GET /api/v1/landing/leads", r.Admin(m.listLeads))
	r.Mux.HandleFunc("PUT /api/v1/landing/leads/{id}", r.Admin(m.putLead))
	r.Mux.HandleFunc("DELETE /api/v1/landing/leads/{id}", r.Admin(m.deleteLead))
	r.Mux.HandleFunc("GET /api/v1/landing/orders", r.Admin(m.listOrders))
	r.Mux.HandleFunc("PUT /api/v1/landing/orders/{id}", r.Admin(m.putOrder))
	r.Mux.HandleFunc("DELETE /api/v1/landing/orders/{id}", r.Admin(m.deleteOrder))
	r.Mux.HandleFunc("GET /api/v1/landing/orders/{id}/receipt", r.Admin(m.getReceipt))
	r.Mux.HandleFunc("GET /api/v1/landing/media", r.Admin(m.listMedia))
	r.Mux.HandleFunc("POST /api/v1/landing/media", r.Admin(m.postMedia))
	r.Mux.HandleFunc("DELETE /api/v1/landing/media/{name}", r.Admin(m.deleteMedia))
	r.Mux.HandleFunc("GET /api/v1/landing/summary", r.Admin(m.summary))
	r.Mux.HandleFunc("POST /api/v1/landing/reset", r.Admin(m.reset))
}

// ---- content and plans ----

func (m *Module) getContent(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.st.Content)
}

func (m *Module) putContent(w http.ResponseWriter, r *http.Request) {
	var in Content
	if !httpx.DecodeBodyMax(w, r, &in, contentBody) {
		return
	}
	c, err := cleanContent(in)
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.Content = c
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (m *Module) getPlans(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, m.st.Plans)
}

func (m *Module) putPlans(w http.ResponseWriter, r *http.Request) {
	var in []Plan
	if !httpx.DecodeBodyMax(w, r, &in, contentBody) {
		return
	}
	plans, err := cleanPlans(in)
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.Plans = plans
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, plans)
}

// ---- settings ----

type notifyView struct {
	TelegramChat string `json:"telegramChat"`
	TelegramSet  bool   `json:"telegramSet"`
	Webhook      string `json:"webhook"`
}

type settingsView struct {
	Enabled  bool            `json:"enabled"`
	Payments PaymentSettings `json:"payments"`
	Notify   notifyView      `json:"notify"`
}

// settingsInput is what the panel sends: a token only when it changes ("" keeps it).
type settingsInput struct {
	Enabled  bool            `json:"enabled"`
	Payments PaymentSettings `json:"payments"`
	Notify   struct {
		TelegramChat  string `json:"telegramChat"`
		TelegramSet   bool   `json:"telegramSet"` // what GET answered, sent back; ignored
		TelegramToken string `json:"telegramToken"`
		ClearTelegram bool   `json:"clearTelegram"`
		Webhook       string `json:"webhook"`
	} `json:"notify"`
}

func viewSettings(s Settings) settingsView {
	return settingsView{Enabled: s.Enabled, Payments: s.Payments,
		Notify: notifyView{TelegramChat: s.Notify.TelegramChat, TelegramSet: s.Notify.TelegramToken != "", Webhook: s.Notify.Webhook}}
}

func (m *Module) getSettings(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, viewSettings(m.st.Settings))
}

func (m *Module) putSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsInput
	if !httpx.DecodeBodyMax(w, r, &in, 32<<10) {
		return
	}
	pay, err := cleanPayments(in.Payments)
	if err != nil {
		fail(w, err)
		return
	}
	token := strings.TrimSpace(in.Notify.TelegramToken)
	if token != "" && (len(token) > 100 || !strings.Contains(token, ":") || strings.ContainsAny(token, "/?# ")) {
		fail(w, fmt.Errorf("%w: the Telegram token looks like 123456:ABC… (from @BotFather)", ErrInvalid))
		return
	}
	hook, err := cleanURL(in.Notify.Webhook, "the webhook")
	if err != nil {
		fail(w, err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Settings{Enabled: in.Enabled, Payments: pay, Notify: m.st.Settings.Notify}
	s.Notify.TelegramChat, s.Notify.Webhook = cleanText(in.Notify.TelegramChat, 40), hook
	switch {
	case in.Notify.ClearTelegram:
		s.Notify.TelegramToken = ""
	case token != "":
		s.Notify.TelegramToken = token
	}
	m.st.Settings = s
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, viewSettings(s))
}

// testNotify answers POST /api/v1/landing/settings/test: a test notice everywhere the saved settings say.
func (m *Module) testNotify(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	n := m.st.Settings.Notify
	m.mu.Unlock()
	if !(n.TelegramToken != "" && n.TelegramChat != "") && n.Webhook == "" {
		fail(w, fmt.Errorf("%w: set up Telegram (token and chat) or a webhook first, and save", ErrInvalid))
		return
	}
	text := "Prueba de avisos del sitio web de Nodo: si lee esto, las solicitudes y los pedidos llegan aquí."
	hook, _ := json.Marshal(map[string]string{"event": "test", "text": text})
	if err := send(r.Context(), n, text, hook); err != nil {
		httpx.WriteError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- leads ----

func (m *Module) listLeads(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Lead, 0, len(m.st.Leads))
	for i := len(m.st.Leads) - 1; i >= 0; i-- { // newest first
		out = append(out, m.st.Leads[i])
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type statusInput struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

func (m *Module) putLead(w http.ResponseWriter, r *http.Request) {
	var in statusInput
	if !httpx.DecodeBody(w, r, &in) {
		return
	}
	if in.Status != "" && in.Status != "new" && in.Status != "contacted" && in.Status != "closed" {
		fail(w, fmt.Errorf("%w: the status is new, contacted or closed", ErrInvalid))
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.leadIndex(r.PathValue("id"))
	if i < 0 {
		fail(w, fmt.Errorf("%w: no such request", ErrNotFound))
		return
	}
	l := &m.st.Leads[i]
	if in.Status != "" {
		l.Status = in.Status
	}
	l.Note = cleanBlock(in.Note, 2000)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, *l)
}

func (m *Module) deleteLead(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.leadIndex(r.PathValue("id"))
	if i < 0 {
		fail(w, fmt.Errorf("%w: no such request", ErrNotFound))
		return
	}
	m.st.Leads = append(m.st.Leads[:i], m.st.Leads[i+1:]...)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- orders ----

func (m *Module) listOrders(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Order, 0, len(m.st.Orders))
	for i := len(m.st.Orders) - 1; i >= 0; i-- { // newest first
		out = append(out, m.st.Orders[i].Order)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

var orderStatuses = map[string]bool{"pending": true, "review": true, "paid": true, "rejected": true, "cancelled": true}

// putOrder changes an order's status (any change: the administrator decides) and note; each change goes to its history.
func (m *Module) putOrder(w http.ResponseWriter, r *http.Request) {
	var in statusInput
	if !httpx.DecodeBody(w, r, &in) {
		return
	}
	if in.Status != "" && !orderStatuses[in.Status] {
		fail(w, fmt.Errorf("%w: the status is pending, review, paid, rejected or cancelled", ErrInvalid))
		return
	}
	by := module.Actor(r.Context())
	if by == "" {
		by = "panel"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.orderIndex(r.PathValue("id"))
	if i < 0 {
		fail(w, fmt.Errorf("%w: no such order", ErrNotFound))
		return
	}
	o := &m.st.Orders[i].Order
	now := m.now().Unix()
	if in.Status != "" && in.Status != o.Status {
		o.Status = in.Status
		o.History = append(o.History, OrderEvent{At: now, Status: in.Status, By: by})
	}
	o.Note, o.Updated = cleanBlock(in.Note, 2000), now
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, *o)
}

func (m *Module) deleteOrder(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.orderIndex(r.PathValue("id"))
	if i < 0 {
		fail(w, fmt.Errorf("%w: no such order", ErrNotFound))
		return
	}
	_ = os.Remove(filepath.Join(m.dir, receiptDir, m.st.Orders[i].ID))
	m.st.Orders = append(m.st.Orders[:i], m.st.Orders[i+1:]...)
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- summary and reset ----

// Summary is what the panel's menu badges show.
type Summary struct {
	NewLeads      int `json:"newLeads"`
	PendingOrders int `json:"pendingOrders"` // pending + review
	ReviewOrders  int `json:"reviewOrders"`
}

func (m *Module) summary(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var s Summary
	for _, l := range m.st.Leads {
		if l.Status == "new" {
			s.NewLeads++
		}
	}
	for _, o := range m.st.Orders {
		switch o.Status {
		case "review":
			s.ReviewOrders++
			s.PendingOrders++
		case "pending":
			s.PendingOrders++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

// reset answers POST /api/v1/landing/reset {part}: the content or the plans go back to the factory ones.
func (m *Module) reset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Part string `json:"part"`
	}
	if !httpx.DecodeBody(w, r, &in) {
		return
	}
	d := factory()
	m.mu.Lock()
	defer m.mu.Unlock()
	var out any
	switch in.Part {
	case "content":
		m.st.Content, out = d.Content, d.Content
	case "plans":
		m.st.Plans, out = d.Plans, d.Plans
	default:
		fail(w, fmt.Errorf("%w: the part is content or plans", ErrInvalid))
		return
	}
	if err := m.save(); err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
