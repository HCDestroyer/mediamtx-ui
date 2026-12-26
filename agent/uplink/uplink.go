// Package uplink sends one SRT stream by several network links at once (Wi-Fi, a cable, mobile data, a satellite
// antenna). An SRT caller (OBS, vMix, FFmpeg, a node's own output) dials its local port as if it were the server; each
// packet leaves by the link that has most room, and the receiver (package bond of a node, or any other that speaks
// SRTLA) puts the stream back together.
//
// SRT goes on from end to end: its encryption, its stream id and its retransmissions are those of the caller and the
// server. What is decided here is only the way of each packet.
package uplink

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"slices"
	"sync"
	"time"
)

// Packet types: see package bond.
const (
	typeKeepalive = 0x9000
	typeAck       = 0x9100
	typeReg1      = 0x9200
	typeReg2      = 0x9201
	typeReg3      = 0x9202
	typeRegErr    = 0x9210
	typeNoGroup   = 0x9211

	srtHandshake = 0x8000
	srtAck       = 0x8002
	srtNak       = 0x8003
	srtShutdown  = 0x8005

	idLen  = 256
	regLen = 2 + idLen
)

const (
	keepEvery  = 200 * time.Millisecond
	regEvery   = time.Second
	deadAfter  = 4 * time.Second // without a word a link registers again
	redial     = 3 * time.Second
	sourceGone = 3 * time.Second
	socketRoom = 4 << 20
	maxHistory = 60
	forceEvery = 50 * time.Millisecond
	againMost  = 3 * time.Second // older ones are no use to the receiver
)

// How a link takes part.
const (
	UseNormal  = ""        // it carries its share
	UseReserve = "reserve" // only what the others have no room for
	UseOff     = "off"
)

// Path is a way to the server.
type Path struct {
	ID   string // what tells it from the others; the interface's name
	Name string // for people
	Kind string // wifi, cable, mobile, usb, other
	Use  string
	// Dial opens it. Two paths must not leave by the same interface: they would share its capacity.
	Dial func(ctx context.Context, to *net.UDPAddr) (net.Conn, error)
	// Key changes when the way itself did (another address): the link is opened again.
	Key string
}

// Config says where to send.
type Config struct {
	Server string // host:port
	Listen string // for the SRT caller; empty takes any free port of this computer
	// Mirror sends every packet by every link: nothing is lost while one works, at the price of not adding their capacity.
	Mirror bool
	// Latency is that of the SRT connection: what is older is of no use to the receiver. 0 is two seconds.
	Latency time.Duration
}

// Sender takes the packets of an SRT caller and spreads them.
type Sender struct {
	cfg   Config
	local *net.UDPConn
	half  [idLen / 2]byte

	mu     sync.Mutex
	server *net.UDPAddr
	id     []byte // the whole group id; nil until the server gives it
	links  []*link
	caller *net.UDPAddr
	sends  bool      // the caller has sent some of its stream
	heard  time.Time // of the caller
	since  time.Time // the caller began
	turn   int       // which link asks for the group next
	asked  time.Time
	full   time.Time // the server said it has no room
	dns    string
	wait   []packet  // no link had room for them; at is when they came
	forced time.Time // the last packet went without room for it
	newest uint32    // the caller's time stamp of the last packet
	count  struct{ bytes, resent, naks uint64 }
	rate   meter

	measure *measuring    // nil unless the links are being measured
	behind  time.Duration // the longest a packet waited for room in this second
	past    [3]time.Duration
	late    uint64  // packets that waited until they were of no use
	taken   [6]mark // what the server had, a fifth of a second apart, the newest first
}

// Listen opens the port the SRT caller dials.
func Listen(cfg Config) (*Sender, error) {
	if _, _, err := net.SplitHostPort(cfg.Server); err != nil {
		return nil, err
	}
	at := cfg.Listen
	if at == "" {
		at = "127.0.0.1:0"
	}
	a, err := net.ResolveUDPAddr("udp4", at)
	if err != nil {
		return nil, err
	}
	local, err := net.ListenUDP("udp4", a)
	if err != nil {
		return nil, err
	}
	_ = local.SetReadBuffer(socketRoom)
	if cfg.Latency <= 0 {
		cfg.Latency = 2 * time.Second
	}
	s := &Sender{cfg: cfg, local: local}
	_, _ = rand.Read(s.half[:])
	return s, nil
}

// Addr is where the SRT caller dials.
func (s *Sender) Addr() string { return s.local.LocalAddr().String() }

// SetPaths says which links there are now; it may be called at any time, as links come and go.
func (s *Sender) SetPaths(paths []Path) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next []*link
	for _, p := range paths {
		i := slices.IndexFunc(s.links, func(l *link) bool {
			return l.p.ID == p.ID && l.p.Key == p.Key && (l.p.Use == UseOff) == (p.Use == UseOff)
		})
		if i >= 0 {
			s.links[i].p = p
			next = append(next, s.links[i])
			continue
		}
		next = append(next, newLink(p))
	}
	for _, l := range s.links {
		if !slices.Contains(next, l) {
			l.close()
		}
	}
	s.links = next
}

// Run sends until ctx ends or the local port fails.
func (s *Sender) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(ctx, func() {
		s.local.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, l := range s.links {
			l.close()
		}
	})()
	go s.keep(ctx)
	buf := make([]byte, 2048)
	for {
		n, from, err := s.local.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			time.Sleep(2 * time.Millisecond) // Windows tells here that the caller closed its port
			continue
		}
		if n >= 16 {
			s.spread(buf[:n], from, time.Now())
		}
	}
}

// spread sends a packet of the caller.
func (s *Sender) spread(p []byte, from *net.UDPAddr, now time.Time) {
	kind := binary.BigEndian.Uint16(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.caller == nil || !s.caller.IP.Equal(from.IP) || s.caller.Port != from.Port {
		// One caller at a time: another takes the place only when the first is silent, or never got to send anything.
		if kind != srtHandshake || s.caller != nil && s.sends && now.Sub(s.heard) < sourceGone {
			return
		}
		s.caller, s.since, s.sends = from, now, false
		for _, l := range s.links {
			clear(l.flight)
		}
		s.wait = nil
		s.measure = nil // what is real goes first
	}
	s.heard = now
	if p[0]&0x80 != 0 {
		if kind == srtShutdown {
			s.caller, s.heard = nil, time.Time{}
			s.toAll(p)
			return
		}
		if l := s.pick(now, false, 0); l != nil {
			l.write(p)
		}
		return
	}
	s.sends = true
	s.count.bytes += uint64(len(p))
	seq := binary.BigEndian.Uint32(p)
	again := p[4]&0x04 != 0
	if again {
		s.count.resent++
	}
	x := packet{seq: seq, at: now, b: bytes.Clone(p)}
	if s.cfg.Mirror {
		for _, l := range s.links {
			if l.usable(now) {
				l.send(x, now)
			}
		}
		return
	}
	stamp := binary.BigEndian.Uint32(p[8:]) // microseconds, of the caller's clock
	if !again {
		s.newest = stamp
	}
	if again {
		if age := time.Duration(int32(s.newest-stamp)) * time.Microsecond; age > s.cfg.Latency/3 && s.hurry(x, now) {
			return
		}
		s.repeat(x, now)
	} else {
		s.wait = append(s.wait, x)
	}
	s.drain(now)
}

// repeat puts a packet that is sent again ahead of those that go for the first time: it is more urgent.
func (s *Sender) repeat(x packet, now time.Time) {
	if s.coming(x.seq, now) {
		return
	}
	x.at = now
	i := slices.IndexFunc(s.wait, func(w packet) bool { return !w.repeated() })
	if i < 0 {
		i = len(s.wait)
	}
	s.wait = slices.Insert(s.wait, i, x)
}

// hurry sends a packet that will soon be too late by every link that has room to spare, and says whether there was one.
// Those without room would only lose more.
func (s *Sender) hurry(x packet, now time.Time) bool {
	if len(s.wait) > 0 {
		return false
	}
	sent := false
	for _, l := range s.links {
		if l.usable(now) && l.room(now) && l.p.Use != UseReserve {
			l.send(x, now)
			sent = true
		}
	}
	return sent
}

// coming says whether a packet that is asked for again is on its way already: it waits here, or travels by a link that
// takes long. Sending it once more would only take the room of others.
func (s *Sender) coming(seq uint32, now time.Time) bool {
	for _, x := range s.wait {
		if x.seq == seq {
			return true
		}
	}
	for _, l := range s.links {
		// A link that owes two answers may be dead already: what it carries is not counted on.
		if x, ok := l.flight[seq]; ok && l.ready && now.Sub(l.heard) < 2*keepEvery && now.Sub(x.at) < l.rtt*9/8+20*time.Millisecond {
			return true
		}
	}
	return false
}

// drain sends what waits, while the links have room. What waited half of the time there is goes
// anyway, in case a link gives more than it seems, but one now and then: many would overflow it and be lost together.
func (s *Sender) drain(now time.Time) {
	n := 0
	for ; n < len(s.wait); n++ {
		x := s.wait[n]
		if time.Duration(int32(s.newest-binary.BigEndian.Uint32(x.b[8:])))*time.Microsecond > s.cfg.Latency {
			s.late++
			continue // too late for the receiver
		}
		l := s.pick(now, x.repeated(), x.seq)
		if l == nil {
			break
		}
		if !l.room(now) {
			if now.Sub(x.at) < s.cfg.Latency/2 || now.Sub(s.forced) < forceEvery {
				break
			}
			s.forced = now
		}
		l.send(x, now)
	}
	if n < len(s.wait) {
		s.behind = max(s.behind, now.Sub(s.wait[n].at))
	}
	s.wait = slices.Delete(s.wait, 0, n)
}

// rescue sends again what was on its way by the links that went silent, before the receiver has to ask for it.
func (s *Sender) rescue(now time.Time) {
	for _, l := range s.links {
		if len(l.flight) == 0 || l.usable(now) {
			continue
		}
		var some []packet
		for _, x := range l.flight {
			if now.Sub(x.at) < againMost {
				x.at, x.twice = now, true
				some = append(some, x)
			}
		}
		clear(l.flight)
		if s.cfg.Mirror || s.measure != nil {
			continue
		}
		slices.SortFunc(some, func(a, b packet) int {
			if before(a.seq, b.seq) {
				return -1
			}
			return 1
		})
		s.wait = append(some, s.wait...)
	}
	s.drain(now)
}

func (s *Sender) toAll(p []byte) {
	for _, l := range s.links {
		if l.ready {
			l.write(p)
		}
	}
}

// pick chooses the link of the next packet. One sent again goes by the way that arrives first, and not by the one that
// lost it while there is another.
func (s *Sender) pick(now time.Time, again bool, seq uint32) *link {
	var best *link
	var top float64
	for tier := 0; tier < 3 && best == nil; tier++ {
		for _, l := range s.links {
			if !l.usable(now) || tier < 2 && !l.room(now) || tier == 0 && l.p.Use == UseReserve {
				continue
			}
			score := l.window / float64(len(l.flight)+1)
			if again {
				if score = 1 / (l.rtt.Seconds() + 0.005); l.lostSeq(seq) {
					score /= 1000
				}
			}
			if best == nil || score > top {
				best, top = l, score
			}
		}
	}
	if best == nil { // all of them silent: whichever is registered, in case it wakes up
		for _, l := range s.links {
			if l.ready && (best == nil || l.heard.After(best.heard)) {
				best = l
			}
		}
	}
	return best
}

// keep opens the links, registers them and measures them.
func (s *Sender) keep(ctx context.Context) {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	var resolved, ticked time.Time
	for {
		now := time.Now()
		if s.lost(now) && now.Sub(resolved) > redial {
			resolved = now
			s.resolve(ctx)
		}
		s.open(ctx, now)
		s.register(now) // and what waits goes on
		s.weigh(now)
		if now.Sub(ticked) >= time.Second {
			ticked = now
			s.tick(now)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// lost says whether no link answers.
func (s *Sender) lost(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.links {
		if l.ready && now.Sub(l.heard) < deadAfter {
			return false
		}
	}
	return true
}

func (s *Sender) resolve(ctx context.Context) {
	a, err := lookup(ctx, s.cfg.Server)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.dns = err.Error()
		return
	}
	s.dns = ""
	if s.server != nil && s.server.IP.Equal(a.IP) {
		return
	}
	s.server, s.id = a, nil
	for i, l := range s.links { // to the new address
		l.close()
		s.links[i] = newLink(l.p)
	}
}

func lookup(ctx context.Context, server string) (*net.UDPAddr, error) {
	host, port, err := net.SplitHostPort(server)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := net.DefaultResolver.LookupPort(ctx, "udp", port)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	return &net.UDPAddr{IP: ips[0], Port: n}, nil
}

func (s *Sender) open(ctx context.Context, now time.Time) {
	s.mu.Lock()
	to := s.server
	var closed []*link
	for _, l := range s.links {
		if to != nil && l.conn == nil && !l.gone && l.p.Use != UseOff && now.Sub(l.tried) > redial {
			l.tried = now
			closed = append(closed, l)
		}
	}
	s.mu.Unlock()
	for _, l := range closed {
		c, err := l.p.Dial(ctx, to)
		s.mu.Lock()
		switch {
		case err != nil:
			l.err = err.Error()
		case l.gone || ctx.Err() != nil:
			c.Close()
		default:
			if u, ok := c.(interface{ SetReadBuffer(int) error }); ok {
				_ = u.SetReadBuffer(socketRoom)
			}
			l.err, l.conn, l.heard = "", c, now
			go s.answers(l, c)
		}
		s.mu.Unlock()
	}
}

func (s *Sender) register(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.rescue(now)
	open := 0
	for _, l := range s.links {
		if l.conn == nil {
			continue
		}
		open++
		if l.ready && now.Sub(l.heard) > deadAfter {
			l.reset() // the server forgets it too
		}
		switch {
		case l.ready && now.Sub(l.kept) >= keepEvery:
			l.expire(now)
			l.kept = now
			l.write(binary.BigEndian.AppendUint64(short(typeKeepalive), uint64(now.UnixNano())))
		case !l.ready && s.id != nil && now.Sub(l.asked) >= regEvery:
			l.asked = now
			l.write(append(short(typeReg2), s.id...))
		}
		s.fill(l, now)
	}
	if s.id == nil && open > 0 && now.Sub(s.asked) >= regEvery {
		s.asked = now
		for range s.links { // by one link each time: the first may be the one that does not work
			l := s.links[s.turn%len(s.links)]
			s.turn++
			if l.conn != nil {
				l.write(append(append(short(typeReg1), s.half[:]...), make([]byte, idLen/2)...))
				break
			}
		}
	}
}

func short(kind uint16) []byte { return binary.BigEndian.AppendUint16(nil, kind) }

// answers takes what comes back by a link.
func (s *Sender) answers(l *link, c net.Conn) {
	buf := make([]byte, 2048)
	for {
		n, err := c.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.mu.Lock()
			if l.conn != c {
				s.mu.Unlock()
				return
			}
			if !refused(err) { // the interface went away
				l.err = err.Error()
				l.shut()
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if n >= 2 {
			s.answer(l, buf[:n], time.Now())
		}
	}
}

func (s *Sender) answer(l *link, p []byte, now time.Time) {
	kind := binary.BigEndian.Uint16(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case typeReg2, typeReg3, typeRegErr, typeNoGroup, typeKeepalive, typeAck:
		// Only what answers to something sent by this link tells that it takes packets. What the SRT receiver says comes
		// by every link, also by one that lost its way up, as mobile data often does.
		l.heard, l.err = now, ""
	}
	switch kind {
	case typeReg2:
		if len(p) == regLen && s.id == nil && bytes.Equal(p[2:2+idLen/2], s.half[:]) {
			s.id, s.full = bytes.Clone(p[2:]), time.Time{}
			for _, x := range s.links {
				x.asked = time.Time{}
			}
		}
	case typeReg3:
		if !l.ready {
			l.ready, l.since = true, now
			l.kept = time.Time{}
		}
	case typeRegErr:
		s.full = now
	case typeNoGroup:
		if !l.ready && s.id != nil { // the server started again, or forgot us
			s.id = nil
			_, _ = rand.Read(s.half[:])
			for _, x := range s.links {
				x.reset()
			}
		}
	case typeKeepalive:
		if len(p) >= 10 {
			l.measure(now.Sub(time.Unix(0, int64(binary.BigEndian.Uint64(p[2:])))), now)
		}
	case typeAck:
		lost := l.acked(p, now)
		if s.measure != nil {
			s.fill(l, now)
			return
		}
		for _, x := range lost {
			s.repeat(x, now)
		}
		s.drain(now)
	default:
		if p[0]&0x80 != 0 {
			s.fromServer(kind, p, now)
		}
		if s.caller != nil {
			_, _ = s.local.WriteToUDP(p, s.caller)
		}
	}
}

// fromServer learns from what the SRT receiver says before the caller gets it.
func (s *Sender) fromServer(kind uint16, p []byte, now time.Time) {
	switch kind {
	case srtAck:
		if len(p) < 20 {
			return
		}
		upTo := binary.BigEndian.Uint32(p[16:])
		for _, l := range s.links {
			l.known(upTo)
		}
	case srtNak:
		s.count.naks++
		eachLost(p[16:], func(seq uint32) {
			for _, l := range s.links {
				l.missing(seq, now)
			}
		})
	}
}

func before(a, b uint32) bool { return a != b && (b-a)&0x7FFFFFFF < 1<<30 }

// eachLost goes through the list of a loss report: single numbers, and ranges whose first has the high bit set.
func eachLost(b []byte, f func(uint32)) {
	const most = 4096 // of a range: a report is no reason to stop sending
	for i := 0; i+4 <= len(b); i += 4 {
		v := binary.BigEndian.Uint32(b[i:])
		if v&0x80000000 == 0 {
			f(v)
			continue
		}
		if i += 4; i+4 > len(b) {
			return
		}
		from, to := v&0x7FFFFFFF, binary.BigEndian.Uint32(b[i:])&0x7FFFFFFF
		for n := 0; n < most; n++ {
			f(from)
			if from == to {
				break
			}
			from = (from + 1) & 0x7FFFFFFF
		}
	}
}
