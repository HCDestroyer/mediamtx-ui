package media

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/bond"
	"nodo/agent/uplink"
)

// srtla://host:port#latency=2000&passphrase=...&streamid=...&links=eth0,eth1: the stream sent by several of the server's
// network interfaces at once (see package uplink). Without links it uses every one that has a way out.
type bondedOutput struct {
	server string
	opts   addr.Address
	links  []string
	// latency is that of the SRT connection.
	latency time.Duration

	mu sync.Mutex
	o  *srtOutput // while it runs
	s  *uplink.Sender
}

func newBondedOutput(a addr.Address) (Output, error) {
	opts := maps.Clone(a.Options)
	if m := opts["mode"]; m != "" && m != "caller" {
		return nil, fmt.Errorf("srtla:// only sends to a server that waits: mode must be caller")
	}
	opts["mode"] = "caller"
	if opts["latency"] == "" {
		opts["latency"] = bondedLatency
	}
	a.Options = opts
	s, err := parseSRT(a)
	if err != nil {
		return nil, err
	}
	b := &bondedOutput{server: s.host, opts: a, latency: s.cfg.Latency}
	for l := range strings.SplitSeq(opts["links"], ",") {
		if l = strings.TrimSpace(l); l != "" {
			b.links = append(b.links, l)
		}
	}
	if _, err := newSRTOutput(a); err != nil {
		return nil, err
	}
	return b, nil
}

// paths are the interfaces to send by, as they are now.
func (b *bondedOutput) paths() ([]uplink.Path, error) {
	all, err := uplink.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []uplink.Path
	for _, i := range all {
		wanted := i.Gateway && !i.Virtual
		if len(b.links) > 0 {
			wanted = false
			for _, l := range b.links {
				wanted = wanted || l == i.ID
			}
		}
		if wanted {
			out = append(out, i.Path(uplink.UseNormal))
		}
	}
	return out, nil
}

func (b *bondedOutput) Run(ctx context.Context, in <-chan []byte) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	paths, err := b.paths()
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("no network interface to send by")
	}
	s, err := uplink.Listen(uplink.Config{Server: b.server, Latency: b.latency})
	if err != nil {
		return err
	}
	s.SetPaths(paths)
	a := b.opts
	a.Rest = s.Addr()
	o, err := newSRTOutput(a)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.o, b.s = o.(*srtOutput), s
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.o, b.s = nil, nil
		b.mu.Unlock()
	}()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	wg.Go(func() { _ = s.Run(ctx) })
	wg.Go(func() { // cables and modems come and go
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if p, err := b.paths(); err == nil && len(p) > 0 {
					s.SetPaths(p)
				}
			}
		}
	})
	// The links first: an SRT call before the first is ready would only wait for its time out.
	for wait := time.Now().Add(6 * time.Second); !s.Status().Connected; {
		if time.Now().After(wait) {
			return fmt.Errorf("the server does not answer by any link")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-in: // what comes meanwhile is not live any more
		case <-time.After(100 * time.Millisecond):
		}
	}
	return o.Run(ctx, in)
}

// LinkStats is that of the SRT connection, with each link it goes by.
func (b *bondedOutput) LinkStats() *LinkStats {
	b.mu.Lock()
	o, s := b.o, b.s
	b.mu.Unlock()
	if o == nil {
		return nil
	}
	st := o.LinkStats()
	if st == nil || len(st.Conns) == 0 {
		return st
	}
	c := &st.Conns[0]
	c.Remote = b.server
	for _, l := range s.Status().Links {
		c.Links = append(c.Links, bondLink(l))
	}
	return st
}

func bondLink(l uplink.LinkStatus) bond.Link {
	return bond.Link{Remote: l.Name, Mbps: l.Mbps, Share: l.Share, Bytes: l.Bytes, Active: l.State == uplink.StateLive, History: l.History}
}
