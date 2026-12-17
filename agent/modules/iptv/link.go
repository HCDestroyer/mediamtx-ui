package iptv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Linking (contract §2, §4.2 POST /iptv/vincular): a subscriber that exists only in Nodo — a migrated line, one
// created in the portal — is tied to an Argos service. Nodo asks Argos, Argos answers with its data, and from then on
// Argos owns the subscriber: its name, plan and state come from Argos and change only through §4.1. The user and
// password stay as they are (the password never travels to Argos); Argos learns the user, and a new password comes
// when Argos resets it. After linking, Nodo reports the devices already working and the first login, so Argos holds
// the same copy as for a subscriber it created.

// ErrArgos is an answer from Argos that refuses the link; its text is what Argos said.
var ErrArgos = errors.New("Argos refused")

type linkRequest struct {
	ServicioID string `json:"servicio_id"`
	Usuario    string `json:"usuario"`
	AbonadoID  int64  `json:"abonado_id"` // the subscriber's id in Nodo
	Nombre     string `json:"nombre,omitempty"`
	Contacto   string `json:"contacto,omitempty"`
}

// Link ties a subscriber of Nodo to an Argos service and applies what Argos answers.
func (m *Module) Link(ctx context.Context, id int64, service string) (Subscriber, error) {
	service = strings.TrimSpace(service)
	if service == "" || len(service) > 64 {
		return Subscriber{}, fmt.Errorf("%w: the Argos service id is 1 to 64 characters", ErrInvalid)
	}
	if !m.argosConnected() {
		return Subscriber{}, fmt.Errorf("%w: Nodo does not know how to call Argos yet (URL, outgoing token and secret)", ErrInvalid)
	}
	sub, err := m.store.Subscriber(id)
	if err != nil {
		return sub, err
	}
	switch {
	case sub.Linked():
		return sub, fmt.Errorf("%w: the subscriber is linked to Argos service %s already", ErrInUse, sub.ArgosService)
	case sub.Kind == KindSite:
		return sub, fmt.Errorf("%w: sites (hotels) stay out of Argos; they run in their own Nodo", ErrInvalid)
	}
	if other, err := m.store.SubscriberByArgos(service); err == nil {
		return sub, fmt.Errorf("%w: Argos service %s is linked to %s already", ErrInUse, service, other.Username)
	}
	body, _ := json.Marshal(linkRequest{ServicioID: service, Usuario: sub.Username, AbonadoID: sub.ID, Nombre: sub.Name, Contacto: sub.Contact})
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, _, data, err := m.callArgos(ctx, http.MethodPost, "/iptv/vincular", "nodo-"+hex.EncodeToString(b), body)
	if err != nil {
		return sub, fmt.Errorf("%w: Argos does not answer (%v); nothing changed", ErrArgos, err)
	}
	if status < 200 || status > 299 {
		return sub, fmt.Errorf("%w: HTTP %d %s", ErrArgos, status, problemDetail(data))
	}
	var in intSubscriber
	if err := json.Unmarshal(data, &in); err != nil {
		return sub, fmt.Errorf("%w: the answer is not the subscriber data (%v)", ErrArgos, err)
	}
	if in.ServicioID != "" && in.ServicioID != service {
		return sub, fmt.Errorf("%w: Argos answered for service %s", ErrArgos, in.ServicioID)
	}
	if !validState(in.Estado) {
		return sub, fmt.Errorf("%w: unknown estado %q", ErrArgos, in.Estado)
	}
	pkg, err := m.store.PackageByArgosPlan(in.PlanID)
	if err != nil {
		return sub, fmt.Errorf("%w: Argos plan %s is not synchronized to Nodo yet; Argos must send it first (PUT /integracion/paquetes)", ErrInvalid, in.PlanID)
	}
	next := sub
	next.Name, next.Contact, next.Zone, next.State, next.Overdue = in.Nombre, in.Contacto, in.Zona, in.Estado, in.AvisoMora
	next.PackageID, next.ArgosService, next.ArgosClient, next.ArgosCompany, next.Version = pkg.ID, service, in.ClienteID, in.EmpresaID, in.Version
	// What Argos bills is the plan: own bouquets, screens and an end date set in Nodo no longer apply.
	next.Kind, next.Bouquets, next.Screens, next.ExpiresAt = KindHome, nil, 0, 0
	if next.Version <= sub.Version {
		next.Version = sub.Version + 1
	}
	v, err := m.store.UpdateSubscriber(next)
	if err != nil {
		return sub, err
	}
	m.log.Info("IPTV subscriber linked to Argos", "user", v.Username, "service", service)
	if !m.store.CanWatch(v) {
		m.screens.kick(v.ID)
	}
	if ds, err := m.store.Devices(DeviceFilter{State: DevEnabled, Subscriber: v.ID}); err == nil {
		for _, d := range ds {
			m.deviceEvent(d, ActEnabled)
		}
	}
	if v.FirstLogin != 0 {
		m.reportFirstLoginAt(v, time.Unix(v.FirstLogin, 0))
	}
	return v, nil
}
