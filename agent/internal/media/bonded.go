package media

import (
	"context"
	"fmt"
	"maps"
	"net"
	"sync"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/bond"
)

// srtla://:port#latency=2000&passphrase=...&streamid=...: one SRT stream that comes in by several network links at
// once (see package bond). The options are those of an SRT listener. The latency is higher by default: it is the time
// there is to put in order what comes by a fast link and by a satellite.
const bondedLatency = "2000"

type bondedInput struct {
	srtInput
	listen string
	gate   *bond.Gate

	port *bondedPort // nil unless it is open; only Run uses it

	mu sync.Mutex
	r  *bond.Receiver // while it runs
}

// bondedPort is the port of the links. It stays open for a while after a sender leaves: closing it would make the links
// find out that nobody answers and present themselves again, which takes seconds, each time a program stops and starts.
type bondedPort struct {
	r    *bond.Receiver
	to   string // the SRT listener behind it, always on the same port
	stop context.CancelFunc
	done chan struct{}
	err  error // when done
	idle *time.Timer
}

const bondedKeep = 20 * time.Second

func openBonded(ctx context.Context, listen string, to *net.UDPAddr, gate *bond.Gate) (*bondedPort, error) {
	r, err := bond.Listen(listen, to, gate)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	p := &bondedPort{r: r, to: to.String(), stop: cancel, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		p.err = r.Run(ctx)
	}()
	return p, nil
}

func (p *bondedPort) close() {
	p.stop()
	<-p.done
}

func newBondedInput(a addr.Address, gate *bond.Gate) (Input, error) {
	opts := maps.Clone(a.Options)
	if m := opts["mode"]; m != "" && m != "listener" {
		return nil, fmt.Errorf("srtla:// only waits for a sender: mode must be listener")
	}
	opts["mode"] = "listener"
	if opts["latency"] == "" {
		opts["latency"] = bondedLatency
	}
	a.Options = opts
	s, err := parseSRT(a)
	if err != nil {
		return nil, err
	}
	in := &bondedInput{listen: s.host, gate: gate}
	s.host = "127.0.0.1:0"
	in.s = s
	in.peers.behind = func() *bond.Receiver {
		in.mu.Lock()
		defer in.mu.Unlock()
		return in.r
	}
	return in, nil
}

func (in *bondedInput) Run(ctx context.Context, emit func([]byte)) error {
	if p := in.port; p != nil {
		if !p.idle.Stop() { // too long without a sender
			in.leave()
		}
	}
	during, cancel := context.WithCancel(ctx)
	defer cancel()
	in.s.host = "127.0.0.1:0"
	if in.port != nil {
		in.s.host = in.port.to
	}
	err := in.serve(during, emit, func(at net.Addr) error {
		if in.port == nil {
			to, ok := at.(*net.UDPAddr)
			if !ok {
				return fmt.Errorf("unexpected address %v", at)
			}
			p, err := openBonded(ctx, in.listen, to, in.gate)
			if err != nil {
				return err
			}
			in.port = p
			in.mu.Lock()
			in.r = p.r
			in.mu.Unlock()
		}
		go func(p *bondedPort) {
			select {
			case <-p.done:
				cancel()
			case <-during.Done():
			}
		}(in.port)
		return nil
	})
	if in.port == nil {
		return err
	}
	select {
	case <-in.port.done:
		if e := in.port.err; e != nil && ctx.Err() == nil {
			err = e
		}
		in.leave()
	default:
		if ctx.Err() != nil || during.Err() == nil && err == nil {
			in.leave()
		} else {
			in.port.idle = time.AfterFunc(bondedKeep, in.port.stop)
		}
	}
	return err
}

func (in *bondedInput) leave() {
	in.port.close()
	in.port = nil
	in.mu.Lock()
	in.r = nil
	in.mu.Unlock()
}
