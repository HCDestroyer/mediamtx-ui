package booth

import (
	"nodo/radioenc/engine"
	"nodo/radioenc/wg"
)

// TunnelView is what the window shows of the booth's WireGuard link (never its keys).
type TunnelView struct {
	Joined bool       `json:"joined"`
	Error  string     `json:"error,omitempty"` // why the tunnel could not start
	Status *wg.Status `json:"status,omitempty"`
}

// startTunnel brings up the saved tunnel, if there is one, and gives it to the engine. b.mu is held.
func (b *Booth) startTunnel() {
	b.tunErr = ""
	if b.set.Tunnel == nil {
		return
	}
	var l *wg.Link // set before b.mu is let go, which saveTunnel waits for
	l, err := wg.Start(*b.set.Tunnel, func(st wg.State) error { return b.saveTunnel(&l, st) })
	if err != nil {
		b.tunErr = err.Error()
		return
	}
	b.link = l
	engine.SetTunnel(l)
	b.remoteInTunnel()
}

// saveTunnel keeps the tunnel's state when the link changes it (its own key, once registered).
func (b *Booth) saveTunnel(from **wg.Link, st wg.State) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set.Tunnel == nil || b.link == nil || b.link != *from {
		return nil // left meanwhile, or another one took its place
	}
	s := b.set
	s.Tunnel = &st
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	return nil
}

// takeLink detaches the running link so it can be closed without b.mu (its loop may be saving). b.mu is held.
func (b *Booth) takeLink() *wg.Link {
	l := b.link
	b.link = nil
	if l != nil {
		engine.SetTunnel(nil)
		b.rem.leaveTunnel()
	}
	return l
}

// JoinTunnel joins the server that gave the code, in place of any earlier tunnel.
func (b *Booth) JoinTunnel(code string) error {
	jc, err := wg.ParseJoinCode(code)
	if err != nil {
		return err
	}
	st := wg.FromCode(jc)
	b.mu.Lock()
	old := b.takeLink()
	s := b.set
	s.Tunnel = &st
	err = b.save(s)
	if err == nil {
		b.set = s
		b.startTunnel()
	}
	b.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return err
}

// LeaveTunnel takes the tunnel down and forgets it.
func (b *Booth) LeaveTunnel() error {
	b.mu.Lock()
	old := b.takeLink()
	s := b.set
	s.Tunnel = nil
	err := b.save(s)
	if err == nil {
		b.set, b.tunErr = s, ""
	}
	b.mu.Unlock()
	if old != nil {
		old.Close()
	}
	return err
}

// Tunnel says how the tunnel is doing.
func (b *Booth) Tunnel() TunnelView {
	b.mu.Lock()
	l := b.link
	v := TunnelView{Joined: b.set.Tunnel != nil, Error: b.tunErr}
	b.mu.Unlock()
	if l != nil {
		st := l.Status()
		v.Status = &st
	}
	return v
}
