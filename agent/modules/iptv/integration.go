package iptv

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/audit"
)

// The integration API Argos calls (contract Argos ↔ Nodo, .claude/plan/contrato-nodo-iptv.md §3, §4.1). It lives on
// the IPTV listener under /integracion/ and is off until the operator turns it on in the panel, which generates the
// token and the signing secret (the receiver generates the secret, §3).

// ArgosConfig is the connection with Argos.
type ArgosConfig struct {
	// Enabled turns on /integracion/ (Argos → Nodo).
	Enabled bool `json:"enabled"`
	// Token is the system token Argos sends as Authorization: Bearer.
	Token string `json:"token,omitempty"`
	// Secret signs the calls (X-Webhook-Signature v1).
	Secret string `json:"secret,omitempty"`
	// AllowIPs are the addresses or networks Argos calls from; empty allows any (the token and signature still apply).
	AllowIPs []string `json:"allowIps,omitempty"`
	// URL, OutToken, OutSecret and CompanyID are for Nodo → Argos (contract §4.2).
	URL       string `json:"url,omitempty"`
	OutToken  string `json:"outToken,omitempty"`
	OutSecret string `json:"outSecret,omitempty"`
	CompanyID string `json:"companyId,omitempty"`
}

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// problem answers with an RFC 9457 problem (contract §3). code is the error's name ("iptv_usuario_ocupado").
func problem(w http.ResponseWriter, status int, code, detail string, fields ...map[string]string) {
	body := map[string]any{"type": "about:blank", "title": code, "status": status, "detail": detail, "code": code}
	if len(fields) > 0 && len(fields[0]) > 0 {
		var errs []map[string]string
		for k, v := range fields[0] {
			errs = append(errs, map[string]string{"field": k, "detail": v})
		}
		body["errors"] = errs
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// replays remembers the X-Webhook-Id of recent calls, so a call cannot be sent twice.
// The v1 signature covers the time and the body, not the method or the address: the integration's token must travel
// over TLS or a private network, and its allowed addresses should be filled in.
type replays struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (r *replays) fresh(id string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]time.Time{}
	}
	for k, t := range r.seen {
		if now.Sub(t) > 10*time.Minute {
			delete(r.seen, k)
		}
	}
	if _, dup := r.seen[id]; dup {
		return false
	}
	r.seen[id] = now
	return true
}

// Sign is the v1 signature of a call: hex HMAC-SHA256 of "timestamp.body".
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}

func allowedIP(list []string, ip string) bool {
	if len(list) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, e := range list {
		if p, err := netip.ParsePrefix(e); err == nil && p.Contains(addr) {
			return true
		}
		if a, err := netip.ParseAddr(e); err == nil && a.Unmap() == addr {
			return true
		}
	}
	return false
}

// integration checks a call from Argos and returns its body.
func (m *Module) integration(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	cfg := m.config().Argos
	if !cfg.Enabled || cfg.Token == "" || cfg.Secret == "" {
		http.NotFound(w, r)
		return nil, false
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !allowedIP(cfg.AllowIPs, host) {
		problem(w, http.StatusForbidden, "ip_no_permitida", "the address is not in the integration's list")
		return nil, false
	}
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(tok), []byte(cfg.Token)) != 1 {
		time.Sleep(200 * time.Millisecond)
		problem(w, http.StatusUnauthorized, "no_autorizado", "wrong or missing token")
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", "the body could not be read")
		return nil, false
	}
	ts := r.Header.Get("X-Webhook-Timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	now := m.store.now()
	if err != nil || now.Sub(time.Unix(sec, 0)).Abs() > 5*time.Minute {
		problem(w, http.StatusUnauthorized, "firma_vencida", "X-Webhook-Timestamp missing or more than 5 minutes off")
		return nil, false
	}
	if !hmac.Equal([]byte(r.Header.Get("X-Webhook-Signature")), []byte(Sign(cfg.Secret, ts, body))) {
		problem(w, http.StatusUnauthorized, "firma_invalida", "X-Webhook-Signature does not match")
		return nil, false
	}
	if id := r.Header.Get("X-Webhook-Id"); id != "" && !m.webhooks.fresh(id, now) {
		problem(w, http.StatusConflict, "llamada_repetida", "this X-Webhook-Id was already received")
		return nil, false
	}
	return body, true
}

// idempotent replays the answer of a repeated Idempotency-Key, and refuses the key with another body
// (409 clave_reutilizada). It returns a function that records the answer of a new call.
func (m *Module) idempotent(w http.ResponseWriter, r *http.Request, body []byte) (record func(status int, v any), done bool) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || r.Method == http.MethodGet {
		return func(status int, v any) { writeStatusJSON(w, status, v) }, false
	}
	sum := sha256.Sum256(append([]byte(r.Method+" "+r.URL.Path+"\n"), body...))
	digest := hex.EncodeToString(sum[:])
	var oldDigest, response string
	var status int
	err := m.store.db.QueryRow(`SELECT digest, status, response FROM idempotency WHERE key = ?`, key).Scan(&oldDigest, &status, &response)
	if err == nil {
		if oldDigest != digest {
			problem(w, http.StatusConflict, "clave_reutilizada", "the Idempotency-Key was used with another request")
			return nil, true
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Idempotent-Replayed", "true")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
		return nil, true
	}
	return func(status int, v any) {
		data, _ := json.Marshal(v)
		now := m.store.now().Unix()
		_, _ = m.store.db.Exec(`DELETE FROM idempotency WHERE created < ?`, now-48*3600)
		_, _ = m.store.db.Exec(`INSERT OR REPLACE INTO idempotency(key, digest, status, response, created) VALUES(?, ?, ?, ?, ?)`, key, digest, status, string(data), now)
		writeStatusJSON(w, status, v)
	}, false
}

func writeStatusJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// integrationRoutes adds the routes of contract §4.1 to the IPTV listener's mux.
// openAPI describes /integracion/ and the calls Nodo makes to Argos, for the Argos team (contract N-N1).
//
//go:embed openapi.yaml
var openAPI []byte

// deviceOpenAPI describes /nodo/v1, the API the apps call (served at /nodo/v1/openapi.yaml).
//
//go:embed device_openapi.yaml
var deviceOpenAPI []byte

// getOpenAPI serves the description while the integration is on; it holds no secret, so it needs no token.
func (m *Module) getOpenAPI(w http.ResponseWriter, r *http.Request) {
	if cfg := m.config().Argos; !cfg.Enabled || cfg.Token == "" || cfg.Secret == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(openAPI)
}

func (m *Module) integrationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /integracion/openapi.yaml", m.getOpenAPI)
	mux.HandleFunc("PUT /integracion/abonados/{servicio}", m.intPutSubscriber)
	mux.HandleFunc("POST /integracion/abonados/{servicio}/estado", m.intState)
	mux.HandleFunc("POST /integracion/abonados/{servicio}/credenciales", m.intCredentials)
	mux.HandleFunc("DELETE /integracion/abonados/{servicio}", m.intDelete)
	mux.HandleFunc("GET /integracion/abonados/{servicio}", m.intGetSubscriber)
	mux.HandleFunc("PUT /integracion/paquetes/{plan}", m.intPutPackage)
	mux.HandleFunc("GET /integracion/grupos-canales", m.intGroups)
}

type credentials struct {
	Usuario    string `json:"usuario"`
	Contrasena string `json:"contrasena"`
}

type intSubscriber struct {
	ServicioID string       `json:"servicio_id"`
	ClienteID  string       `json:"cliente_id"`
	EmpresaID  string       `json:"empresa_id"`
	Nombre     string       `json:"nombre"`
	Contacto   string       `json:"contacto"`
	Zona       string       `json:"zona"`
	PlanID     string       `json:"plan_id"`
	Estado     string       `json:"estado"`
	AvisoMora  bool         `json:"aviso_mora"`
	Version    int64        `json:"version"`
	Credencial *credentials `json:"credenciales,omitempty"`
}

// intView is what Nodo answers about a linked subscriber (and GET returns for reconciliation).
type intView struct {
	ServicioID     string      `json:"servicio_id"`
	Usuario        string      `json:"usuario"`
	Estado         string      `json:"estado"`
	AvisoMora      bool        `json:"aviso_mora"`
	PlanID         string      `json:"plan_id"`
	Version        int64       `json:"version"`
	PrimerIngreso  *string     `json:"primer_ingreso"`
	UltimaConexion *string     `json:"ultima_conexion"`
	Equipos        []intDevice `json:"equipos"`
	Aplicado       bool        `json:"aplicado"` // false when the version was not newer and nothing changed
	ActualizadoEn  time.Time   `json:"actualizado_en"`
}

// intDevice is a working device of a linked subscriber, as GET /integracion/abonados reports it for reconciliation.
type intDevice struct {
	EquipoID     int64   `json:"equipo_id"`
	MAC          *string `json:"mac"`
	Serie        *string `json:"serie"`
	Modo         string  `json:"modo"`
	Tipo         string  `json:"tipo"`
	HabilitadoEn *string `json:"habilitado_en"`
	UltimaVezEn  *string `json:"ultima_conexion"`
}

func (m *Module) workingDevices(sub int64) []intDevice {
	out := []intDevice{}
	ds, err := m.store.Devices(DeviceFilter{State: DevEnabled, Subscriber: sub})
	if err != nil {
		return out
	}
	for _, d := range ds {
		out = append(out, intDevice{EquipoID: d.ID, MAC: nullable2(d.MAC), Serie: nullable2(d.Serial), Modo: d.Mode, Tipo: d.Kind,
			HabilitadoEn: rfc3339(d.EnabledAt), UltimaVezEn: rfc3339(d.LastSeen)})
	}
	return out
}

func rfc3339(unix int64) *string {
	if unix == 0 {
		return nil
	}
	s := time.Unix(unix, 0).UTC().Format(time.RFC3339)
	return &s
}

func (m *Module) view(v Subscriber, applied bool) intView {
	plan := ""
	if v.PackageID != 0 {
		if p, err := m.store.Package(v.PackageID); err == nil {
			plan = p.ArgosPlan
		}
	}
	return intView{ServicioID: v.ArgosService, Usuario: v.Username, Estado: v.State, AvisoMora: v.Overdue, PlanID: plan, Version: v.Version,
		PrimerIngreso: rfc3339(v.FirstLogin), UltimaConexion: rfc3339(v.LastSeen), Equipos: m.workingDevices(v.ID), Aplicado: applied,
		ActualizadoEn: time.Unix(v.Updated, 0).UTC()}
}

func credentialErrors(c *credentials) map[string]string {
	errs := map[string]string{}
	if !usernameRE.MatchString(strings.ToLower(c.Usuario)) {
		errs["iptv.usuario"] = "4 to 32 of a-z 0-9 . _ -"
	}
	if !validPassword(c.Contrasena) {
		errs["iptv.contrasena"] = "8 to 64 printable ASCII characters without spaces"
	}
	return errs
}

func (m *Module) intPutSubscriber(w http.ResponseWriter, r *http.Request) {
	body, ok := m.integration(w, r)
	if !ok {
		return
	}
	reply, done := m.idempotent(w, r, body)
	if done {
		return
	}
	var in intSubscriber
	if err := json.Unmarshal(body, &in); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", err.Error())
		return
	}
	in.ServicioID = r.PathValue("servicio")
	if !validState(in.Estado) {
		problem(w, http.StatusUnprocessableEntity, "estado_invalido", "estado must be pendiente, activo, corte or baja", map[string]string{"estado": "unknown"})
		return
	}
	pkg, err := m.store.PackageByArgosPlan(in.PlanID)
	if err != nil {
		problem(w, http.StatusUnprocessableEntity, "iptv_plan_sin_sincronizar", "the plan was not synchronized to Nodo yet (PUT /integracion/paquetes first)", map[string]string{"plan_id": "unknown"})
		return
	}
	if in.Credencial != nil {
		if errs := credentialErrors(in.Credencial); len(errs) > 0 {
			problem(w, http.StatusUnprocessableEntity, "credenciales_invalidas", "the credentials are out of format", errs)
			return
		}
	}
	cur, err := m.store.SubscriberByArgos(in.ServicioID)
	switch {
	case errors.Is(err, ErrNotFound):
		if in.Credencial == nil {
			problem(w, http.StatusUnprocessableEntity, "credenciales_requeridas", "a new subscriber needs credenciales", map[string]string{"credenciales": "required"})
			return
		}
		v, err := m.store.CreateSubscriber(Subscriber{Username: in.Credencial.Usuario, Password: in.Credencial.Contrasena, Name: in.Nombre, Contact: in.Contacto,
			Zone: in.Zona, State: in.Estado, Overdue: in.AvisoMora, PackageID: pkg.ID, ArgosService: in.ServicioID, ArgosClient: in.ClienteID,
			ArgosCompany: in.EmpresaID, Version: in.Version, Kind: KindHome}, true)
		if errors.Is(err, ErrExists) && strings.Contains(err.Error(), "user") {
			problem(w, http.StatusUnprocessableEntity, "iptv_usuario_ocupado", "the user is taken in this Nodo", map[string]string{"iptv.usuario": "taken"})
			return
		}
		if err != nil {
			problem(w, http.StatusUnprocessableEntity, "rechazado", err.Error())
			return
		}
		m.recordArgos(r, "iptv.argos.subscriber.create", "Argos created subscriber "+v.Username+" (service "+in.ServicioID+")", "credenciales: ***")
		reply(http.StatusCreated, m.view(v, true))
	case err != nil:
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
	default:
		next := cur
		next.Name, next.Contact, next.Zone, next.State, next.Overdue = in.Nombre, in.Contacto, in.Zona, in.Estado, in.AvisoMora
		next.PackageID, next.ArgosClient, next.ArgosCompany, next.Version = pkg.ID, in.ClienteID, in.EmpresaID, in.Version
		v, err := m.store.UpdateSubscriber(next)
		if errors.Is(err, ErrStaleUpdate) {
			reply(http.StatusOK, m.view(cur, false))
			return
		}
		if err != nil {
			problem(w, http.StatusUnprocessableEntity, "rechazado", err.Error())
			return
		}
		if in.Credencial != nil {
			if err := m.store.SetPassword(v.ID, in.Credencial.Usuario, in.Credencial.Contrasena, true); err != nil {
				if errors.Is(err, ErrExists) {
					problem(w, http.StatusUnprocessableEntity, "iptv_usuario_ocupado", "the user is taken in this Nodo", map[string]string{"iptv.usuario": "taken"})
					return
				}
				problem(w, http.StatusUnprocessableEntity, "rechazado", err.Error())
				return
			}
			m.screens.kick(v.ID)
			v, _ = m.store.Subscriber(v.ID)
		}
		if !m.store.CanWatch(v) {
			m.screens.kick(v.ID)
		}
		detail := []string{"estado: " + v.State, fmt.Sprintf("version: %d", v.Version)}
		if in.Credencial != nil {
			detail = append(detail, "credenciales: ***")
		}
		m.recordArgos(r, "iptv.argos.subscriber.update", "Argos changed subscriber "+v.Username+" (service "+in.ServicioID+")", detail...)
		reply(http.StatusOK, m.view(v, true))
	}
}

func (m *Module) linked(w http.ResponseWriter, r *http.Request) (Subscriber, bool) {
	v, err := m.store.SubscriberByArgos(r.PathValue("servicio"))
	if errors.Is(err, ErrNotFound) {
		problem(w, http.StatusNotFound, "abonado_no_existe", "no subscriber is linked to this servicio_id")
		return v, false
	}
	if err != nil {
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return v, false
	}
	return v, true
}

func (m *Module) intState(w http.ResponseWriter, r *http.Request) {
	body, ok := m.integration(w, r)
	if !ok {
		return
	}
	reply, done := m.idempotent(w, r, body)
	if done {
		return
	}
	var in struct {
		Estado    string `json:"estado"`
		AvisoMora bool   `json:"aviso_mora"`
		Version   int64  `json:"version"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", err.Error())
		return
	}
	if !validState(in.Estado) {
		problem(w, http.StatusUnprocessableEntity, "estado_invalido", "estado must be pendiente, activo, corte or baja", map[string]string{"estado": "unknown"})
		return
	}
	cur, ok := m.linked(w, r)
	if !ok {
		return
	}
	next := cur
	next.State, next.Overdue, next.Version = in.Estado, in.AvisoMora, in.Version
	v, err := m.store.UpdateSubscriber(next)
	if errors.Is(err, ErrStaleUpdate) {
		reply(http.StatusOK, m.view(cur, false))
		return
	}
	if err != nil {
		problem(w, http.StatusUnprocessableEntity, "rechazado", err.Error())
		return
	}
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
	m.recordArgos(r, "iptv.argos.subscriber.state", fmt.Sprintf("Argos set subscriber %s to %s", v.Username, v.State),
		fmt.Sprintf("aviso_mora: %v", v.Overdue), fmt.Sprintf("version: %d", v.Version))
	reply(http.StatusOK, m.view(v, true))
}

func (m *Module) intCredentials(w http.ResponseWriter, r *http.Request) {
	body, ok := m.integration(w, r)
	if !ok {
		return
	}
	reply, done := m.idempotent(w, r, body)
	if done {
		return
	}
	var in struct {
		credentials
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", err.Error())
		return
	}
	if errs := credentialErrors(&in.credentials); len(errs) > 0 {
		problem(w, http.StatusUnprocessableEntity, "credenciales_invalidas", "the credentials are out of format", errs)
		return
	}
	cur, ok := m.linked(w, r)
	if !ok {
		return
	}
	if in.Version != 0 && in.Version <= cur.Version {
		reply(http.StatusOK, m.view(cur, false))
		return
	}
	if err := m.store.SetPassword(cur.ID, in.Usuario, in.Contrasena, true); err != nil {
		if errors.Is(err, ErrExists) {
			problem(w, http.StatusUnprocessableEntity, "iptv_usuario_ocupado", "the user is taken in this Nodo", map[string]string{"iptv.usuario": "taken"})
			return
		}
		problem(w, http.StatusUnprocessableEntity, "rechazado", err.Error())
		return
	}
	if in.Version != 0 {
		cur.Version = in.Version
		if _, err := m.store.db.Exec(`UPDATE subscribers SET version = ? WHERE id = ?`, in.Version, cur.ID); err != nil {
			problem(w, http.StatusInternalServerError, "error_interno", err.Error())
			return
		}
	}
	m.screens.kick(cur.ID)
	v, _ := m.store.Subscriber(cur.ID)
	m.recordArgos(r, "iptv.argos.subscriber.credentials", "Argos reset the password of subscriber "+v.Username, "contrasena: ***")
	reply(http.StatusOK, m.view(v, true))
}

func (m *Module) intDelete(w http.ResponseWriter, r *http.Request) {
	body, ok := m.integration(w, r)
	if !ok {
		return
	}
	reply, done := m.idempotent(w, r, body)
	if done {
		return
	}
	cur, err := m.store.SubscriberByArgos(r.PathValue("servicio"))
	if errors.Is(err, ErrNotFound) {
		reply(http.StatusOK, map[string]any{"eliminado": false}) // already gone: repeating a delete is fine
		return
	}
	if err != nil {
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return
	}
	if err := m.store.DeleteSubscriber(cur.ID); err != nil {
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return
	}
	m.screens.kick(cur.ID)
	m.recordArgos(r, "iptv.argos.subscriber.delete", "Argos deleted subscriber "+cur.Username+" (service "+cur.ArgosService+")")
	reply(http.StatusOK, map[string]any{"eliminado": true})
}

func (m *Module) intGetSubscriber(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.integration(w, r); !ok {
		return
	}
	v, ok := m.linked(w, r)
	if !ok {
		return
	}
	writeStatusJSON(w, http.StatusOK, m.view(v, true))
}

func (m *Module) intPutPackage(w http.ResponseWriter, r *http.Request) {
	body, ok := m.integration(w, r)
	if !ok {
		return
	}
	reply, done := m.idempotent(w, r, body)
	if done {
		return
	}
	var in struct {
		PlanID     string  `json:"plan_id"`
		EmpresaID  *string `json:"empresa_id"`
		Nombre     string  `json:"nombre"`
		Pantallas  int     `json:"pantallas"`
		EquiposMax *int    `json:"equipos_max"`
		Grupos     []int64 `json:"grupos"`
		Activo     bool    `json:"activo"`
		Version    int64   `json:"version"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		problem(w, http.StatusBadRequest, "cuerpo_invalido", err.Error())
		return
	}
	plan := r.PathValue("plan")
	p := Package{Name: in.Nombre, Screens: in.Pantallas, Bouquets: in.Grupos, Active: in.Activo, ArgosPlan: plan, Version: in.Version}
	if in.EmpresaID != nil {
		p.CompanyID = *in.EmpresaID
	}
	if in.EquiposMax != nil {
		p.MaxDevices = *in.EquiposMax
	}
	cur, err := m.store.PackageByArgosPlan(plan)
	switch {
	case err == nil:
		if in.Version != 0 && in.Version <= cur.Version {
			reply(http.StatusOK, map[string]any{"plan_id": plan, "version": cur.Version, "aplicado": false})
			return
		}
		p.ID = cur.ID
	case !errors.Is(err, ErrNotFound):
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return
	}
	p, err = m.store.PutPackage(p)
	if err != nil {
		field := map[string]string{}
		if strings.Contains(err.Error(), "bouquet") {
			field["grupos"] = "unknown channel group"
		}
		problem(w, http.StatusUnprocessableEntity, "paquete_invalido", err.Error(), field)
		return
	}
	m.recordArgos(r, "iptv.argos.package", "Argos synchronized plan "+plan+" as package "+p.Name, fmt.Sprintf("version: %d", p.Version))
	reply(http.StatusOK, map[string]any{"plan_id": plan, "paquete_id": p.ID, "version": p.Version, "aplicado": true})
}

func (m *Module) intGroups(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.integration(w, r); !ok {
		return
	}
	all, err := m.store.Bouquets()
	if err != nil {
		problem(w, http.StatusInternalServerError, "error_interno", err.Error())
		return
	}
	out := make([]map[string]any, 0, len(all))
	for _, b := range all {
		out = append(out, map[string]any{"id": b.ID, "nombre": b.Name, "canales": len(b.Channels)})
	}
	writeStatusJSON(w, http.StatusOK, out)
}

// recordArgos writes a change Argos made to the agent's history. Passwords never go there: only "***".
func (m *Module) recordArgos(r *http.Request, action, msg string, detail ...string) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	m.audit.Add(audit.Entry{Kind: audit.KindChange, Actor: "argos", IP: host, Action: action, Message: msg, Detail: detail})
}
