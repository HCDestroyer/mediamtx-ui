// Package bond receives one SRT stream that a sender spreads over several network links at once (Wi-Fi, mobile data,
// a satellite antenna): it gathers the packets of every link and hands them, as if they had come by one, to an SRT
// listener, which puts them in order and asks again for the missing ones.
//
// The wire protocol is SRTLA, which phone apps and field encoders speak. This is an implementation of its own.
//
//	sender                                receiver
//	REG1 (its half of the group id)   →
//	                                  ←   REG2 (the whole id: the second half is the receiver's)
//	REG2 (whole id), once per link    →
//	                                  ←   REG3 (this link is in)
//	SRT packets, over any link        →   the listener
//	                                  ←   ACK: the last ten data packets that came by this link
//	keepalive                         ↔   the same packet back
//
// Joining a group needs its whole id, so nobody else can add packets to a stream. Who may send at all is up to SRT
// (stream id, passphrase), whose encryption goes from end to end.
package bond

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sort"
	"sync"
	"time"

	"golang.org/x/net/ipv4"
)

// Packet types. SRT's own control packets have the first bit set too, with lower numbers.
const (
	typeKeepalive = 0x9000
	typeAck       = 0x9100
	typeReg1      = 0x9200
	typeReg2      = 0x9201
	typeReg3      = 0x9202
	typeRegErr    = 0x9210 // no room now: try later
	typeNoGroup   = 0x9211 // the id is not known: start again with REG1

	srtAck      = 0x8002
	srtShutdown = 0x8005

	idLen   = 256
	regLen  = 2 + idLen
	ackSeqs = 10
	ackLen  = 4 + ackSeqs*4
)

const (
	maxGroups   = 8  // of a port, those being set up included
	maxLinks    = 16 // of a group
	linkIdle    = 10 * time.Second
	groupIdle   = 10 * time.Second // without links
	activeFor   = 3 * time.Second
	socketRoom  = 4 << 20
	bucketTicks = 5  // seconds of each point of a link's history
	maxHistory  = 60 // points
)

// Link is one of the ways a stream comes in by.
type Link struct {
	Remote string `json:"remote"` // address and port, as the network shows them here
	Since  int64  `json:"since"`  // unix seconds
	// Mbps is what it brings now, and Share its part (%) of what came in the last five seconds.
	Mbps  float64 `json:"mbps"`
	Share float64 `json:"share"`
	Bytes uint64  `json:"bytes"`
	// Active is false for a link that is there and brings nothing: it stopped, or the sender keeps it in reserve.
	Active  bool      `json:"active"`
	History []float64 `json:"history,omitempty"` // Mbps every five seconds, oldest first
}

type link struct {
	addr  netip.AddrPort
	from  net.IP // the local address it sends to: answers leave from it
	g     *group
	since time.Time
	last  time.Time // of anything
	data  time.Time // of the last data packet
	bytes uint64

	prev    uint64 // bytes at the last tick
	recent  [bucketTicks]uint64
	ticks   int
	history []float64

	ack  [ackLen]byte
	acks int
}

type group struct {
	id    [idLen]byte
	first netip.AddrPort // who asked for it
	local *net.UDPConn   // its own socket towards the SRT listener, which takes it for one sender
	links []*link
	last  *link // the one a packet came by last: a way that works now
	empty time.Time
}

// Receiver takes the links of a UDP port.
type Receiver struct {
	conn net.PacketConn
	v4   *ipv4.PacketConn // tells which of the host's addresses a packet came to; nil where it cannot
	to   *net.UDPAddr
	gate *Gate

	mu     sync.Mutex
	groups map[[idLen]byte]*group
	links  map[netip.AddrPort]*link
}

// Listen opens the UDP port the senders use. to is the address of the SRT listener behind it, and gate may keep streams
// to one link.
func Listen(addr string, to *net.UDPAddr, gate *Gate) (*Receiver, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	network := "udp"
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.To4() != nil {
		network = "udp4"
	}
	conn, err := net.ListenPacket(network, addr)
	if err != nil {
		return nil, err
	}
	if u, ok := conn.(*net.UDPConn); ok {
		_ = u.SetReadBuffer(socketRoom)
	}
	r := &Receiver{conn: conn, to: to, gate: gate, groups: map[[idLen]byte]*group{}, links: map[netip.AddrPort]*link{}}
	if network == "udp4" {
		p := ipv4.NewPacketConn(conn)
		if p.SetControlMessage(ipv4.FlagDst, true) == nil {
			r.v4 = p
		}
	}
	return r, nil
}

// Addr is the address it listens on.
func (r *Receiver) Addr() net.Addr { return r.conn.LocalAddr() }

// Run receives until ctx ends or the port fails.
func (r *Receiver) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(ctx, func() { r.conn.Close() })()
	defer r.closeAll()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				r.tick(now)
			}
		}
	}()
	buf := make([]byte, 2048)
	for {
		n, from, dst, err := r.read(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			// A link that vanished may come back as an error of the socket: it says nothing about the others.
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Millisecond):
			}
			continue
		}
		r.handle(buf[:n], from, dst)
	}
}

func (r *Receiver) read(buf []byte) (n int, from netip.AddrPort, dst net.IP, err error) {
	var a net.Addr
	if r.v4 != nil {
		var cm *ipv4.ControlMessage
		n, cm, a, err = r.v4.ReadFrom(buf)
		if cm != nil {
			dst = cm.Dst
		}
	} else {
		n, a, err = r.conn.ReadFrom(buf)
	}
	if u, ok := a.(*net.UDPAddr); ok {
		p := u.AddrPort()
		from = netip.AddrPortFrom(p.Addr().Unmap(), p.Port())
	}
	return n, from, dst, err
}

// send answers from the address the sender wrote to: a host with several would otherwise pick another one, and the
// sender's network would drop it.
func (r *Receiver) send(b []byte, to netip.AddrPort, from net.IP) {
	a := net.UDPAddrFromAddrPort(to)
	if r.v4 != nil && from != nil {
		if _, err := r.v4.WriteTo(b, &ipv4.ControlMessage{Src: from}, a); err == nil {
			return
		}
	}
	_, _ = r.conn.WriteTo(b, a)
}

func short(kind uint16) []byte { return binary.BigEndian.AppendUint16(nil, kind) }

func (r *Receiver) handle(p []byte, from netip.AddrPort, dst net.IP) {
	if len(p) < 2 {
		return
	}
	kind := binary.BigEndian.Uint16(p)
	switch kind {
	case typeReg1:
		if len(p) == regLen {
			r.send(r.newGroup(p, from), from, dst)
		}
		return
	case typeReg2:
		if len(p) == regLen {
			r.send(r.join(p, from, dst), from, dst)
		}
		return
	}
	now := time.Now()
	r.mu.Lock()
	l := r.links[from]
	if l == nil {
		r.mu.Unlock()
		return // whoever did not register is not heard
	}
	l.last = now
	if kind >= typeKeepalive && kind < typeKeepalive+0x1000 {
		r.mu.Unlock()
		if kind == typeKeepalive { // the sender measures the way with it
			r.send(p, from, dst)
		}
		return
	}
	g := l.g
	g.last, l.from = l, dst
	l.bytes += uint64(len(p))
	var ack []byte
	if p[0]&0x80 == 0 && len(p) >= 16 {
		l.data = now
		if l.acks == 0 {
			binary.BigEndian.PutUint32(l.ack[:], typeAck<<16)
		}
		copy(l.ack[4+4*l.acks:], p[:4])
		if l.acks++; l.acks == ackSeqs {
			l.acks, ack = 0, bytes.Clone(l.ack[:])
		}
	}
	r.mu.Unlock()
	_, _ = g.local.Write(p)
	if ack != nil {
		r.send(ack, from, dst)
	}
}

// newGroup makes room for a sender, and gives the answer to it.
func (r *Receiver) newGroup(p []byte, from netip.AddrPort) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, g := range r.groups { // the answer was lost and it asks again
		if g.first == from && len(g.links) == 0 && bytes.Equal(g.id[:idLen/2], p[2:2+idLen/2]) {
			return append(short(typeReg2), g.id[:]...)
		}
	}
	if len(r.groups) >= maxGroups {
		return short(typeRegErr)
	}
	g := &group{first: from, empty: time.Now()}
	copy(g.id[:], p[2:2+idLen/2])
	if _, err := rand.Read(g.id[idLen/2:]); err != nil {
		return short(typeRegErr)
	}
	local, err := net.DialUDP("udp", nil, r.to)
	if err != nil {
		return short(typeRegErr)
	}
	_ = local.SetReadBuffer(socketRoom)
	g.local = local
	r.groups[g.id] = g
	go r.back(g)
	return append(short(typeReg2), g.id[:]...)
}

func (r *Receiver) join(p []byte, from netip.AddrPort, dst net.IP) []byte {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.groups[[idLen]byte(p[2:regLen])]
	if g == nil {
		return short(typeNoGroup)
	}
	if l := r.links[from]; l != nil {
		if l.g == g {
			l.last, l.from = now, dst
			return short(typeReg3)
		}
		r.drop(l, now) // the same address with a new stream: the sender started again
	}
	if len(g.links) >= maxLinks {
		return short(typeRegErr)
	}
	// A link that went quiet does not count: the stream may go on by another one.
	busy := false
	for _, x := range g.links {
		busy = busy || now.Sub(x.last) < activeFor
	}
	if busy && !r.gate.take(g) {
		return short(typeRegErr)
	}
	l := &link{addr: from, from: dst, g: g, since: now, last: now}
	g.links = append(g.links, l)
	if g.last == nil {
		g.last = l
	}
	r.links[from] = l
	return short(typeReg3)
}

// drop takes a link out. The caller holds the lock.
func (r *Receiver) drop(l *link, now time.Time) {
	g := l.g
	delete(r.links, l.addr)
	for i, x := range g.links {
		if x == l {
			g.links = append(g.links[:i], g.links[i+1:]...)
			break
		}
	}
	if g.last == l {
		g.last = nil
		for _, x := range g.links {
			if g.last == nil || x.last.After(g.last.last) {
				g.last = x
			}
		}
	}
	if len(g.links) == 0 {
		g.empty = now
	}
}

// back takes what the SRT listener answers to the sender. An acknowledgement goes by every link: whichever brings it
// first frees the sender's buffer. The rest goes by the link that was heard last; a request for missing packets would
// have them sent once per copy.
func (r *Receiver) back(g *group) {
	buf := make([]byte, 2048)
	type way struct {
		to   netip.AddrPort
		from net.IP
	}
	var ways []way
	for {
		n, err := g.local.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(5 * time.Millisecond) // the listener is not there yet
			continue
		}
		if n < 2 {
			continue
		}
		kind := binary.BigEndian.Uint16(buf)
		ways = ways[:0]
		r.mu.Lock()
		if kind == srtAck || kind == srtShutdown {
			for _, l := range g.links {
				ways = append(ways, way{l.addr, l.from})
			}
		} else if g.last != nil {
			ways = append(ways, way{g.last.addr, g.last.from})
		}
		r.mu.Unlock()
		for _, w := range ways {
			r.send(buf[:n], w.to, w.from)
		}
	}
}

// tick runs once a second: it measures the links and forgets those that left.
func (r *Receiver) tick(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.links {
		l.recent[l.ticks%bucketTicks] = l.bytes - l.prev
		l.prev = l.bytes
		if l.ticks++; l.ticks%bucketTicks == 0 {
			if l.history = append(l.history, l.mbps()); len(l.history) > maxHistory {
				l.history = append(l.history[:0], l.history[1:]...)
			}
		}
		if now.Sub(l.last) > linkIdle {
			r.drop(l, now)
		}
	}
	for id, g := range r.groups {
		if len(g.links) == 0 && now.Sub(g.empty) > groupIdle {
			delete(r.groups, id)
			r.gate.leave(g)
			g.local.Close()
		}
	}
}

func (r *Receiver) closeAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, g := range r.groups {
		delete(r.groups, id)
		r.gate.leave(g)
		g.local.Close()
	}
	clear(r.links)
}

func (l *link) sum() (n uint64) {
	for _, b := range l.recent {
		n += b
	}
	return n
}

func (l *link) mbps() float64 {
	return float64(l.sum()) * 8 / 1e6 / float64(max(1, min(l.ticks, bucketTicks)))
}

// Links are the ways the stream seen from the SRT listener as peer comes in by, the busiest first. With no peer, those
// of the stream heard last.
func (r *Receiver) Links(peer net.Addr) []Link {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.find(peer)
	if g == nil {
		return nil
	}
	var total uint64
	for _, l := range g.links {
		total += l.sum()
	}
	out := make([]Link, 0, len(g.links))
	for _, l := range g.links {
		x := Link{Remote: l.addr.String(), Since: l.since.Unix(), Mbps: l.mbps(), Bytes: l.bytes, Active: now.Sub(l.data) < activeFor, History: append([]float64(nil), l.history...)}
		if total > 0 {
			x.Share = 100 * float64(l.sum()) / float64(total)
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out
}

// Remote is the sender's address behind one the SRT listener sees; "" when it is not one of these.
func (r *Receiver) Remote(peer net.Addr) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if g := r.find(peer); peer != nil && g != nil {
		return g.first.String()
	}
	return ""
}

func (r *Receiver) find(peer net.Addr) *group {
	var best *group
	for _, g := range r.groups {
		if peer != nil {
			if g.local.LocalAddr().String() == peer.String() {
				return g
			}
			continue
		}
		if g.last != nil && (best == nil || g.last.last.After(best.last.last)) {
			best = g
		}
	}
	return best
}
