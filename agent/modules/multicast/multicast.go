// Package multicast is the site's multicast plan (plan §4.1): a range of groups, one group and port per channel,
// assigned once and kept, and the "multicast output" of each channel as a switch. Underneath the output is a normal
// udp:// or rtp:// output of the service, so the service editor shows it and nothing new runs in the data path.
//
// It also exports the plan for switches, the OLT and the hotel TVs, a playlist of udp://@ addresses for players in
// the LAN, and tells the multicast to HTTP gateway which groups exist (module.GroupSource).
package multicast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/module"
	"nodo/agent/internal/ts"
)

func init() { module.Register(&Module{}) }

const planFile = "multicast.json"

// Plan is the site's multicast settings and the group of each channel.
type Plan struct {
	// Range is where groups are taken from, such as 239.10.0.0/24.
	Range string `json:"range"`
	// Port is the UDP port of every group, unless a channel has its own.
	Port int `json:"port"`
	// TTL of the outputs; a LAN needs a few hops at most.
	TTL int `json:"ttl"`
	// Interface sends the groups out of this interface (a name such as eth1, or its address); empty lets the
	// system's routing table choose.
	Interface string `json:"interface,omitempty"`
	// RTP sends RTP instead of plain UDP (some STBs and OLT profiles want it).
	RTP bool `json:"rtp,omitempty"`
	// DSCP marks the packets for the network's QoS (34 is AF41, usual for video); 0 leaves them unmarked.
	DSCP int `json:"dscp,omitempty"`
	// LCN gives every channel that is on its channel number as the logical channel number of its transport
	// stream (a NIT), so television sets order the channels by themselves after a scan.
	LCN bool `json:"lcn,omitempty"`
	// Channels holds the group of each service by service id.
	Channels map[string]Assignment `json:"channels"`
}

// Assignment is the group of one channel.
type Assignment struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
	// Manual is set when the operator chose the address; a change of range then leaves it alone.
	Manual bool `json:"manual,omitempty"`
}

var (
	// ErrInvalid is a request the plan cannot take.
	ErrInvalid = errors.New("invalid")
	// ErrTaken is an address another channel or output already uses.
	ErrTaken = errors.New("taken")
)

func defaultPlan() Plan {
	return Plan{Range: "239.10.0.0/24", Port: 1234, TTL: 4, Channels: map[string]Assignment{}}
}

// Module is the multicast plan.
type Module struct {
	ctx     context.Context
	log     *slog.Logger
	dir     string
	media   *media.Config
	streams module.Streams

	// The network check: the test group being sent, and a limit on concurrent listens.
	testMu    sync.Mutex
	test      *testSender
	listeners chan struct{}

	mu   sync.Mutex
	plan Plan
}

func (m *Module) Name() string { return "multicast" }

func (m *Module) Setup(h *module.Host) error {
	m.log = h.Log.With("module", "multicast")
	m.ctx, m.media, m.listeners = h.Ctx, h.Media, make(chan struct{}, maxListeners)
	m.dir = h.DataDir
	p, err := loadPlan(filepath.Join(m.dir, planFile))
	if err != nil {
		return err
	}
	m.plan = p
	return nil
}

// Start assigns a group to every channel that has none, so the addresses exist before anyone turns them on.
func (m *Module) Start(s module.Streams) error {
	m.streams = s
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.assignLocked() {
		return m.saveLocked()
	}
	return nil
}

func loadPlan(path string) (Plan, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaultPlan(), nil
	}
	if err != nil {
		return Plan{}, err
	}
	p := defaultPlan()
	if err := json.Unmarshal(data, &p); err != nil {
		return Plan{}, fmt.Errorf("%s: %w", path, err)
	}
	if p.Channels == nil {
		p.Channels = map[string]Assignment{}
	}
	return p, nil
}

func (m *Module) saveLocked() error {
	data, err := json.MarshalIndent(m.plan, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(m.dir, planFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// validSettings checks everything but the channels.
func validSettings(p Plan) error {
	prefix, err := netip.ParsePrefix(p.Range)
	if err != nil || !prefix.Addr().Is4() {
		return fmt.Errorf("%w: the range must be an IPv4 network such as 239.10.0.0/24", ErrInvalid)
	}
	if !prefix.Addr().IsMulticast() {
		return fmt.Errorf("%w: %s is not a multicast range (224.0.0.0/4)", ErrInvalid, p.Range)
	}
	if prefix.Bits() < 16 || prefix.Bits() > 30 {
		return fmt.Errorf("%w: the range must be between /16 and /30", ErrInvalid)
	}
	if reservedLocal.Overlaps(prefix) {
		return fmt.Errorf("%w: 224.0.0.0/24 is for the network's own protocols", ErrInvalid)
	}
	if p.Port < 1 || p.Port > 65535 {
		return fmt.Errorf("%w: the port must be 1-65535", ErrInvalid)
	}
	if p.TTL < 1 || p.TTL > 255 {
		return fmt.Errorf("%w: TTL must be 1-255", ErrInvalid)
	}
	if p.DSCP < 0 || p.DSCP > 63 {
		return fmt.Errorf("%w: DSCP must be 0-63", ErrInvalid)
	}
	if strings.ContainsAny(p.Interface, "@#&/ ") {
		return fmt.Errorf("%w: the interface is a name such as eth1 or an address", ErrInvalid)
	}
	// The outputs could not open on an interface the host lacks; refuse it here rather than leave the plan and the
	// services disagreeing.
	if p.Interface != "" {
		if _, err := lookupInterface(p.Interface); err != nil {
			return fmt.Errorf("%w: interface %s does not exist on this host", ErrInvalid, p.Interface)
		}
	}
	return nil
}

var reservedLocal = netip.MustParsePrefix("224.0.0.0/24")

// key is how two outputs are compared: group and port.
func key(ip string, port int) string { return ip + ":" + strconv.Itoa(port) }

// outputURL is the address of a channel's multicast output.
func (p Plan) outputURL(a Assignment) string {
	scheme := "udp"
	if p.RTP {
		scheme = "rtp"
	}
	host := a.IP + ":" + strconv.Itoa(a.Port)
	if p.Interface != "" {
		host = p.Interface + "@" + host
	}
	opts := "ttl=" + strconv.Itoa(p.TTL)
	if p.DSCP > 0 {
		opts += "&dscp=" + strconv.Itoa(p.DSCP)
	}
	return scheme + "://" + host + "#" + opts
}

// multicastOf reads the group of an output address; ok is false for anything that is not a multicast udp/rtp output.
func multicastOf(raw string) (ip string, port int, rtp bool, ok bool) {
	a, err := addr.Parse(raw)
	if err != nil || (a.Scheme != "udp" && a.Scheme != "rtp") {
		return "", 0, false, false
	}
	u, err := addr.ParseUDP(a)
	if err != nil || !u.Multicast() {
		return "", 0, false, false
	}
	return u.IP.String(), u.Port, a.Scheme == "rtp", true
}

// used maps every multicast group:port the services send to, to the services that send it.
func (m *Module) used() map[string][]string {
	out := map[string][]string{}
	if m.streams == nil {
		return out
	}
	for _, c := range m.streams.Channels() {
		urls, _ := m.streams.Outputs(c.ID)
		for _, u := range urls {
			if ip, port, _, ok := multicastOf(u); ok {
				out[key(ip, port)] = append(out[key(ip, port)], c.ID)
			}
		}
	}
	return out
}

// assignLocked gives a group to channels without one, in channel order, skipping addresses taken by other channels
// of the plan and by outputs written by hand. Assignments of services that no longer exist are dropped, unless
// manual. It reports whether the plan changed.
func (m *Module) assignLocked() bool {
	if m.streams == nil {
		return false
	}
	chans := m.streams.Channels()
	exists := map[string]bool{}
	for _, c := range chans {
		exists[c.ID] = true
	}
	changed := false
	for id, a := range m.plan.Channels {
		if !exists[id] && !a.Manual {
			delete(m.plan.Channels, id)
			changed = true
		}
	}
	taken := map[string]bool{}
	for _, a := range m.plan.Channels {
		taken[key(a.IP, a.Port)] = true
	}
	for k := range m.used() {
		taken[k] = true
	}
	prefix, err := netip.ParsePrefix(m.plan.Range)
	if err != nil {
		return changed
	}
	next := prefix.Masked().Addr()
	for _, c := range chans {
		if _, ok := m.plan.Channels[c.ID]; ok {
			continue
		}
		for ; prefix.Contains(next); next = next.Next() {
			b := next.As4()
			if b[3] == 0 || b[3] == 255 || taken[key(next.String(), m.plan.Port)] {
				continue // .0 and .255 confuse some switches and STBs
			}
			break
		}
		if !prefix.Contains(next) {
			m.log.Warn("the multicast range is full", "range", m.plan.Range, "channel", c.ID)
			break
		}
		m.plan.Channels[c.ID] = Assignment{IP: next.String(), Port: m.plan.Port}
		taken[key(next.String(), m.plan.Port)] = true
		next = next.Next()
		changed = true
	}
	return changed
}

// ChannelView is a channel with its group, as the panel shows it.
type ChannelView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Number    int    `json:"number,omitempty"`
	ServiceID int    `json:"serviceId,omitempty"`
	Running   bool   `json:"running"`
	Hidden    bool   `json:"hidden"`
	IP        string `json:"ip,omitempty"`
	Port      int    `json:"port,omitempty"`
	Manual    bool   `json:"manual,omitempty"`
	// On is true when the service has the output of its group.
	On bool `json:"on"`
	// Others are the service's other multicast outputs, written by hand.
	Others []string `json:"others,omitempty"`
	// LCN is the logical channel number the channel's transport stream carries; 0 when none.
	LCN int `json:"lcn,omitempty"`
	// Conflict names the service that also sends to this group:port.
	Conflict string `json:"conflict,omitempty"`
}

// View is the plan as the panel shows it.
type View struct {
	Range     string        `json:"range"`
	Port      int           `json:"port"`
	TTL       int           `json:"ttl"`
	Interface string        `json:"interface,omitempty"`
	RTP       bool          `json:"rtp"`
	DSCP      int           `json:"dscp"`
	LCN       bool          `json:"lcn"`
	Channels  []ChannelView `json:"channels"`
	Warnings  []Warning     `json:"warnings"`
	Capacity  int           `json:"capacity"` // groups the range holds
}

func (m *Module) view() (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.assignLocked() {
		if err := m.saveLocked(); err != nil {
			return View{}, err
		}
	}
	p := m.plan
	v := View{Range: p.Range, Port: p.Port, TTL: p.TTL, Interface: p.Interface, RTP: p.RTP, DSCP: p.DSCP, LCN: p.LCN, Channels: []ChannelView{}, Warnings: append([]Warning{}, warnings(p)...)}
	if prefix, err := netip.ParsePrefix(p.Range); err == nil {
		v.Capacity = capacity(prefix)
	}
	if m.streams == nil {
		return v, nil
	}
	used := m.used()
	for _, c := range m.streams.Channels() {
		cv := ChannelView{ID: c.ID, Name: c.Name, Number: c.Number, Running: c.Running, Hidden: c.Hidden, ServiceID: m.streams.ServiceID(c.ID), LCN: m.streams.LCN(c.ID)}
		a, ok := p.Channels[c.ID]
		if ok {
			cv.IP, cv.Port, cv.Manual = a.IP, a.Port, a.Manual
			for _, other := range used[key(a.IP, a.Port)] {
				if other != c.ID {
					cv.Conflict = other
				}
			}
		}
		urls, _ := m.streams.Outputs(c.ID)
		for _, u := range urls {
			ip, port, _, isMC := multicastOf(u)
			switch {
			case !isMC:
			case ok && ip == a.IP && port == a.Port:
				cv.On = true
			default:
				cv.Others = append(cv.Others, u)
			}
		}
		if p.LCN && cv.On && !c.Hidden && (c.Number < 1 || c.Number > ts.MaxLCN) {
			v.Warnings = append(v.Warnings, Warning{Code: WarnNoLCN, Value: c.Name})
		}
		v.Channels = append(v.Channels, cv)
	}
	return v, nil
}

// capacity is how many groups a range gives, without the .0 and .255 addresses.
func capacity(p netip.Prefix) int {
	n := 1 << (32 - p.Bits())
	if p.Bits() <= 24 {
		n -= 2 * (n / 256)
	}
	return n
}

// Warning is a setting that works but often means a mistake, or a change that could not be applied. The panel
// writes the text from Code; Value is the detail (an interface, a TTL, a channel and its error).
type Warning struct {
	Code  string `json:"code"`
	Value string `json:"value,omitempty"`
}

// Warning codes.
const (
	WarnOutsidePrivate = "range_outside_239"  // the range is outside 239.0.0.0/8
	WarnTTLHigh        = "ttl_high"           // the TTL crosses many routers
	WarnNoInterface    = "no_interface"       // the default route picks the interface
	WarnIfaceMissing   = "interface_missing"  // the interface is gone from the host
	WarnIfaceDown      = "interface_down"     // the interface is down
	WarnIfaceNoMcast   = "interface_no_mcast" // the interface does not do multicast
	WarnUpdateFailed   = "update_failed"      // a channel's output could not be changed
	WarnNoLCN          = "no_lcn"             // a channel that is on has no number a NIT can carry (1-1023)
)

// warnings are settings that work but often mean a mistake.
func warnings(p Plan) []Warning {
	var w []Warning
	if prefix, err := netip.ParsePrefix(p.Range); err == nil && !netip.MustParsePrefix("239.0.0.0/8").Contains(prefix.Addr()) {
		w = append(w, Warning{Code: WarnOutsidePrivate, Value: p.Range})
	}
	if p.TTL > 16 {
		w = append(w, Warning{Code: WarnTTLHigh, Value: strconv.Itoa(p.TTL)})
	}
	if p.Interface == "" {
		w = append(w, Warning{Code: WarnNoInterface})
	} else if ifi, err := lookupInterface(p.Interface); err != nil {
		w = append(w, Warning{Code: WarnIfaceMissing, Value: p.Interface})
	} else {
		if ifi.Flags&net.FlagUp == 0 {
			w = append(w, Warning{Code: WarnIfaceDown, Value: p.Interface})
		}
		if ifi.Flags&net.FlagMulticast == 0 {
			w = append(w, Warning{Code: WarnIfaceNoMcast, Value: p.Interface})
		}
	}
	return w
}

// lookupInterface finds an interface by name or by one of its addresses.
func lookupInterface(spec string) (*net.Interface, error) {
	if ip := net.ParseIP(spec); ip != nil {
		ifaces, err := net.Interfaces()
		if err != nil {
			return nil, err
		}
		for i := range ifaces {
			addrs, _ := ifaces[i].Addrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
					return &ifaces[i], nil
				}
			}
		}
		return nil, fmt.Errorf("no interface has %s", spec)
	}
	return net.InterfaceByName(spec)
}

// setSettings changes the plan's settings. With reassign, channels whose automatic group is out of the new range
// (or on the old default port) get a new one. Channels that are on have their output rewritten.
func (m *Module) setSettings(in Plan, reassign bool) (View, error) {
	if err := validSettings(in); err != nil {
		return View{}, err
	}
	m.mu.Lock()
	old := m.plan
	on := m.onLocked()
	next := old
	next.Range, next.Port, next.TTL, next.Interface, next.RTP, next.DSCP, next.LCN = in.Range, in.Port, in.TTL, in.Interface, in.RTP, in.DSCP, in.LCN
	next.Channels = map[string]Assignment{}
	prefix := netip.MustParsePrefix(in.Range)
	for id, a := range old.Channels {
		ip, _ := netip.ParseAddr(a.IP)
		if reassign && !a.Manual && (!prefix.Contains(ip) || a.Port == old.Port && old.Port != in.Port) {
			continue // assignLocked gives it a new one
		}
		next.Channels[id] = a
	}
	m.plan = next
	m.assignLocked()
	if err := m.saveLocked(); err != nil {
		m.plan = old
		m.mu.Unlock()
		return View{}, err
	}
	// Rewrite the outputs of the channels that were on: the address, TTL or interface may have changed.
	var errs []string
	lcnOff := old.LCN && !next.LCN
	for id, oldA := range on {
		if err := m.replaceOutputLocked(id, oldA, true, lcnOff); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
		}
	}
	m.mu.Unlock()
	v, err := m.view()
	if err != nil {
		return v, err
	}
	for _, e := range errs {
		v.Warnings = append(v.Warnings, Warning{Code: WarnUpdateFailed, Value: e})
	}
	return v, nil
}

// onLocked lists the channels whose output is on, with the assignment they are on with.
func (m *Module) onLocked() map[string]Assignment {
	out := map[string]Assignment{}
	if m.streams == nil {
		return out
	}
	for id, a := range m.plan.Channels {
		urls, err := m.streams.Outputs(id)
		if err != nil {
			continue
		}
		for _, u := range urls {
			if ip, port, _, ok := multicastOf(u); ok && ip == a.IP && port == a.Port {
				out[id] = a
				break
			}
		}
	}
	return out
}

// replaceOutputLocked removes the output of the old group (old settings) and, when on, adds the current one.
// With the plan's LCN on, a channel turned on also gets its number as the LCN; lcnOff (the plan's LCN was just
// turned off) removes the LCN the plan had put.
func (m *Module) replaceOutputLocked(id string, oldA Assignment, on, lcnOff bool) error {
	urls, err := m.streams.Outputs(id)
	if err != nil {
		return err
	}
	number := 0
	for _, c := range m.streams.Channels() {
		if c.ID == id {
			number = c.Number
		}
	}
	cur, lcn := m.streams.LCN(id), -1
	switch {
	case on && m.plan.LCN && number >= 1 && number <= ts.MaxLCN:
		lcn = number
	case lcnOff && cur != 0 && cur == number:
		lcn = 0
	}
	next := make([]string, 0, len(urls)+1)
	for _, u := range urls {
		if ip, port, _, ok := multicastOf(u); ok && ip == oldA.IP && port == oldA.Port {
			continue
		}
		next = append(next, u)
	}
	if on {
		a, ok := m.plan.Channels[id]
		if !ok {
			return fmt.Errorf("%w: the channel has no group", ErrInvalid)
		}
		next = append(next, m.plan.outputURL(a))
	}
	if equal(urls, next) && (lcn < 0 || lcn == cur) {
		return nil
	}
	return m.streams.SetOutputs(id, next, lcn)
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ChannelChange is what the panel sends for one channel: its group (empty keeps it) and the output switch.
type ChannelChange struct {
	IP   string `json:"ip,omitempty"`
	Port int    `json:"port,omitempty"`
	On   *bool  `json:"on,omitempty"`
}

func (m *Module) setChannel(id string, ch ChannelChange) (ChannelView, error) {
	m.mu.Lock()
	if m.streams == nil {
		m.mu.Unlock()
		return ChannelView{}, fmt.Errorf("%w: the services are not ready", ErrInvalid)
	}
	if _, err := m.streams.Outputs(id); err != nil {
		m.mu.Unlock()
		return ChannelView{}, err
	}
	m.assignLocked()
	old, had := m.plan.Channels[id]
	wasOn := had && m.isOnLocked(id, old)
	a := old
	if ch.IP != "" || ch.Port != 0 {
		if ch.IP != "" {
			ip, err := netip.ParseAddr(ch.IP)
			if err != nil || !ip.Is4() || !ip.IsMulticast() || reservedLocal.Contains(ip) {
				m.mu.Unlock()
				return ChannelView{}, fmt.Errorf("%w: %s is not a usable multicast group", ErrInvalid, ch.IP)
			}
			a.IP = ip.String()
		}
		if ch.Port != 0 {
			if ch.Port < 1 || ch.Port > 65535 {
				m.mu.Unlock()
				return ChannelView{}, fmt.Errorf("%w: the port must be 1-65535", ErrInvalid)
			}
			a.Port = ch.Port
		}
		if a.Port == 0 {
			a.Port = m.plan.Port
		}
		k := key(a.IP, a.Port)
		for other, b := range m.plan.Channels {
			if other != id && key(b.IP, b.Port) == k {
				m.mu.Unlock()
				return ChannelView{}, fmt.Errorf("%w: %s is the group of %s", ErrTaken, k, other)
			}
		}
		for _, svc := range m.used()[k] {
			if svc != id {
				m.mu.Unlock()
				return ChannelView{}, fmt.Errorf("%w: %s already sends to %s", ErrTaken, svc, k)
			}
		}
		a.Manual = a != old || old.Manual
		m.plan.Channels[id] = a
	}
	on := wasOn
	if ch.On != nil {
		on = *ch.On
	}
	if err := m.saveLocked(); err != nil {
		m.plan.Channels[id] = old
		m.mu.Unlock()
		return ChannelView{}, err
	}
	if err := m.replaceOutputLocked(id, old, on, false); err != nil {
		if had {
			m.plan.Channels[id] = old
		}
		_ = m.saveLocked()
		m.mu.Unlock()
		return ChannelView{}, err
	}
	m.mu.Unlock()
	v, err := m.view()
	if err != nil {
		return ChannelView{}, err
	}
	for _, c := range v.Channels {
		if c.ID == id {
			return c, nil
		}
	}
	return ChannelView{}, fmt.Errorf("%w: unknown channel", ErrInvalid)
}

func (m *Module) isOnLocked(id string, a Assignment) bool {
	urls, err := m.streams.Outputs(id)
	if err != nil {
		return false
	}
	for _, u := range urls {
		if ip, port, _, ok := multicastOf(u); ok && ip == a.IP && port == a.Port {
			return true
		}
	}
	return false
}

// setAll turns the output of every visible channel on or off.
func (m *Module) setAll(on bool) (View, []string) {
	v, err := m.view()
	if err != nil {
		return v, []string{err.Error()}
	}
	var errs []string
	for _, c := range v.Channels {
		if c.Hidden || c.On == on || c.IP == "" || (on && c.Conflict != "") {
			continue
		}
		state := on
		if _, err := m.setChannel(c.ID, ChannelChange{On: &state}); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", c.ID, err))
		}
	}
	v, _ = m.view()
	return v, errs
}

// Groups lists the groups the services send to: the plan's channels that are on and any multicast output written
// by hand (module.GroupSource, for the gateway).
func (m *Module) Groups() []module.Group {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.streams == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []module.Group
	for _, c := range m.streams.Channels() {
		urls, _ := m.streams.Outputs(c.ID)
		for _, u := range urls {
			if ip, port, rtp, ok := multicastOf(u); ok && !seen[key(ip, port)] {
				seen[key(ip, port)] = true
				out = append(out, module.Group{Channel: c.ID, IP: ip, Port: port, RTP: rtp})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP+strconv.Itoa(out[i].Port) < out[j].IP+strconv.Itoa(out[j].Port) })
	return out
}
