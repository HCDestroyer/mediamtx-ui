package booth

import (
	"log"
	"net"
	"sync"
)

// The remote control from any network: a phone and the booth that joined the same Nodo server reach each other through
// it (its relay, agent/internal/tunnel/relay.go). The phone has to be paired all the same, and the certificate is the
// one it knows.

// inbox is a listener that is handed its connections.
type inbox struct {
	addr net.Addr
	c    chan net.Conn
	done chan struct{}
	once sync.Once
}

func (i *inbox) Accept() (net.Conn, error) {
	select {
	case c := <-i.c:
		return c, nil
	case <-i.done:
		return nil, net.ErrClosed
	}
}

func (i *inbox) Close() error   { i.once.Do(func() { close(i.done) }); return nil }
func (i *inbox) Addr() net.Addr { return i.addr }

// remoteInTunnel opens the remote control's port inside the tunnel, when there are both. b.mu is held.
func (b *Booth) remoteInTunnel() {
	r := b.rem
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.srv == nil || b.link == nil {
		return
	}
	// The port stays open for as long as the tunnel: closed, its last connections would keep it taken for a minute.
	if r.tun == nil {
		ln, err := b.link.Listen(b.set.Remote.Port)
		if err != nil {
			log.Printf("remote control in the tunnel: %v", err)
			return
		}
		r.tun = ln
		go r.takeFromTunnel(ln)
	}
	if r.inbox == nil {
		in, srv := &inbox{addr: r.tun.Addr(), c: make(chan net.Conn), done: make(chan struct{})}, r.srv
		r.inbox = in
		go func() { _ = srv.ServeTLS(in, "", "") }()
	}
}

func (r *remote) takeFromTunnel(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		r.mu.Lock()
		in := r.inbox
		r.mu.Unlock()
		if in == nil { // the remote control is off
			_ = c.Close()
			continue
		}
		select {
		case in.c <- c:
		case <-in.done:
			_ = c.Close()
		}
	}
}

// leaveTunnel stops taking phones from the tunnel, which is going down.
func (r *remote) leaveTunnel() {
	r.mu.Lock()
	ln := r.tun
	r.tun = nil
	r.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
}

// tunnelAddress is where phones find this booth through the tunnel, "" when it is in none.
func (b *Booth) tunnelAddress() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.link == nil {
		return ""
	}
	return b.link.Address().String()
}
