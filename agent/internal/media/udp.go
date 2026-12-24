package media

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/ts"
)

// findInterface resolves an interface given by name (eth0) or by one of its IP addresses.
func findInterface(spec string) (*net.Interface, error) {
	if spec == "" {
		return nil, nil
	}
	if ifi, err := net.InterfaceByName(spec); err == nil {
		return ifi, nil
	}
	if ip := net.ParseIP(spec); ip != nil {
		ifaces, _ := net.Interfaces()
		for i := range ifaces {
			addrs, _ := ifaces[i].Addrs()
			for _, a := range addrs {
				if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
					return &ifaces[i], nil
				}
			}
		}
	}
	return nil, fmt.Errorf("network interface %q not found", spec)
}

// ---- input ----

type udpInput struct {
	udp addr.UDP
	rtp bool
	ifi *net.Interface
}

func newUDPInput(a addr.Address) (Input, error) {
	u, err := addr.ParseUDP(a)
	if err != nil {
		return nil, err
	}
	ifi, err := findInterface(u.Interface)
	if err != nil {
		return nil, err
	}
	return &udpInput{udp: u, rtp: a.Scheme == "rtp", ifi: ifi}, nil
}

func (in *udpInput) Run(ctx context.Context, emit func([]byte)) error {
	local := &net.UDPAddr{IP: in.udp.IP, Port: in.udp.Port}
	var conn *net.UDPConn
	var err error
	if in.udp.Multicast() {
		conn, err = listenMulticast(in.ifi, local)
	} else {
		conn, err = net.ListenUDP("udp4", local)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	setReadBuffer(conn, 8<<20) // bursts of IPTV streams overrun the default kernel buffer

	defer context.AfterFunc(ctx, func() { conn.Close() })()
	buf := make([]byte, 65536)
	var align Aligner
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		payload := buf[:n]
		if in.rtp {
			if payload = rtpPayload(payload); payload == nil {
				continue
			}
		}
		align.Write(payload, emit)
	}
}

// rtpPayload strips the RTP header (CSRC list and extension included); nil when malformed.
func rtpPayload(p []byte) []byte {
	if len(p) < 12 || p[0]>>6 != 2 {
		return nil
	}
	off := 12 + int(p[0]&0x0F)*4
	if p[0]&0x10 != 0 {
		if len(p) < off+4 {
			return nil
		}
		off += 4 + int(binary.BigEndian.Uint16(p[off+2:]))*4
	}
	if off >= len(p) {
		return nil
	}
	return p[off:]
}

// ---- output ----

type udpOutput struct {
	udp     addr.UDP
	rtp     bool
	ifi     *net.Interface
	ttl     int
	perPack int
	// delay > 0 turns on the pacer (Astra's "sync"): the output leaves at the rate of the stream's own clock, delayed
	// by this much so a bursty source comes out even. 0 sends packets as they arrive.
	delay time.Duration
	// rateKbps > 0 paces at that fixed rate instead of the stream's PCR clock (#rate=).
	rateKbps int
	// tos is the IP type-of-service byte to set (from #dscp= or #tos=); -1 leaves the system default.
	tos int
}

// paceTick is how often the paced output wakes up to send what is due.
var paceTick = 5 * time.Millisecond

// udpSocketHook, when set by a test, sees the output socket right after it is configured.
var udpSocketHook func(*net.UDPConn)

func newUDPOutput(a addr.Address) (Output, error) {
	u, err := addr.ParseUDP(a)
	if err != nil {
		return nil, err
	}
	ifi, err := findInterface(u.Interface)
	if err != nil {
		return nil, err
	}
	ttl, err := a.Int("ttl", 32)
	if err != nil {
		return nil, err
	}
	per, err := a.Int("pkt", 7)
	if err != nil {
		return nil, err
	}
	if per < 1 || per > 7 || ttl < 1 || ttl > 255 {
		return nil, fmt.Errorf("pkt must be 1-7 (packets per datagram) and ttl 1-255")
	}
	// #pace=0 is the same as #no_sync; #pace=1 (the default) paces by the stream's clock.
	paced := true
	if _, off := a.Options["no_sync"]; off {
		paced = false
	}
	switch v, set := a.Options["pace"]; {
	case !set:
	case v == "0":
		paced = false
	case v == "1":
	default:
		return nil, fmt.Errorf("pace must be 0 or 1")
	}
	rate, err := a.Int("rate", 0)
	if err != nil {
		return nil, err
	}
	if rate < 0 || rate > 10_000_000 {
		return nil, fmt.Errorf("rate must be a bitrate in kbps (1-10000000)")
	}
	tos := -1
	if _, ok := a.Options["dscp"]; ok {
		d, err := a.Int("dscp", 0)
		if err != nil || d < 0 || d > 63 {
			return nil, fmt.Errorf("dscp must be 0-63")
		}
		tos = d << 2
	}
	if _, ok := a.Options["tos"]; ok {
		if tos >= 0 {
			return nil, fmt.Errorf("use dscp or tos, not both")
		}
		v, err := a.Int("tos", 0)
		if err != nil || v < 0 || v > 255 {
			return nil, fmt.Errorf("tos must be 0-255")
		}
		tos = v
	}
	var delay time.Duration
	if paced {
		ms, err := a.Int("delay", 400)
		if err != nil {
			return nil, err
		}
		if ms < 50 || ms > 5000 {
			return nil, fmt.Errorf("delay must be 50-5000 ms")
		}
		delay = time.Duration(ms) * time.Millisecond
	}
	if _, bad := a.Options["cbr"]; bad {
		return nil, fmt.Errorf("cbr is a property of the service profile (cbrKbps), not of one output")
	}
	return &udpOutput{udp: u, rtp: a.Scheme == "rtp", ifi: ifi, ttl: ttl, perPack: per, delay: delay, rateKbps: rate, tos: tos}, nil
}

func (o *udpOutput) Run(ctx context.Context, in <-chan []byte) error {
	dest := &net.UDPAddr{IP: o.udp.IP, Port: o.udp.Port}
	// Not connected: the outgoing interface must be set before the first route lookup, and a connected socket would
	// have fixed its route (and its source address) at Dial time, before setMulticast.
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return err
	}
	defer conn.Close()
	setWriteBuffer(conn, 8<<20) // the default send buffer overflows with many outputs and drops datagrams
	if o.udp.Multicast() {
		if err := setMulticast(conn, o.ttl, o.ifi); err != nil {
			return err
		}
	}
	if o.tos >= 0 {
		if err := setTOS(conn, o.tos); err != nil {
			return fmt.Errorf("cannot set the type of service: %w", err)
		}
	}
	if udpSocketHook != nil {
		udpSocketHook(conn)
	}
	var seq uint16
	ssrc := rand.Uint32()
	start := time.Now()
	// write sends whole packets as datagrams of up to perPack packets.
	write := func(batch []byte) error {
		for len(batch) > 0 {
			n := min(len(batch), o.perPack*ts.PacketSize)
			datagram := batch[:n]
			if o.rtp {
				h := make([]byte, 12, 12+n)
				h[0], h[1] = 0x80, 33 // version 2, payload type 33 = MPEG-2 TS
				binary.BigEndian.PutUint16(h[2:], seq)
				binary.BigEndian.PutUint32(h[4:], uint32(time.Since(start).Seconds()*90000))
				binary.BigEndian.PutUint32(h[8:], ssrc)
				seq++
				datagram = append(h, datagram...)
			}
			if _, err := conn.WriteToUDP(datagram, dest); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
				return err
			}
			batch = batch[n:]
		}
		return nil
	}
	if o.delay == 0 {
		for {
			select {
			case <-ctx.Done():
				return nil
			case batch, ok := <-in:
				if !ok {
					return nil
				}
				if err := write(batch); err != nil {
					return err
				}
			}
		}
	}
	// Paced: packets are queued by their position on the stream's clock and leave on a 5 ms beat.
	pz := newRatePacer(o.delay, o.rateKbps, true)
	tick := time.NewTicker(paceTick)
	defer tick.Stop()
	var due []byte
	lastSent := time.Now()
	full := o.perPack * ts.PacketSize
	for {
		select {
		case <-ctx.Done():
			return nil
		case batch, ok := <-in:
			if !ok {
				return nil
			}
			pz.push(batch, time.Now())
		case now := <-tick.C:
			due = pz.pop(due, now)
			if n := len(due) / full * full; n > 0 {
				if err := write(due[:n]); err != nil {
					return err
				}
				due = append(due[:0], due[n:]...)
				lastSent = now
			}
			// A partial datagram waits for company, but not for long.
			if len(due) > 0 && now.Sub(lastSent) > 10*time.Millisecond {
				if err := write(due); err != nil {
					return err
				}
				due, lastSent = due[:0], now
			}
		}
	}
}

// ListenUDP opens the socket a udp:// or rtp:// input reads from (joining the group when it is multicast), for
// callers that need the sender of each datagram, such as a network check. RTPPayload strips RTP from what it reads.
func ListenUDP(u addr.UDP) (*net.UDPConn, error) {
	ifi, err := findInterface(u.Interface)
	if err != nil {
		return nil, err
	}
	local := &net.UDPAddr{IP: u.IP, Port: u.Port}
	var conn *net.UDPConn
	if u.Multicast() {
		conn, err = listenMulticast(ifi, local)
	} else {
		conn, err = net.ListenUDP("udp4", local)
	}
	if err != nil {
		return nil, err
	}
	setReadBuffer(conn, 8<<20)
	return conn, nil
}

// RTPPayload returns the transport stream an RTP datagram carries; nil when it is not RTP.
func RTPPayload(p []byte) []byte { return rtpPayload(p) }
