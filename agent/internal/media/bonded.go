package media

import (
	"context"
	"fmt"
	"maps"
	"net"
	"sync"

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

	mu sync.Mutex
	r  *bond.Receiver // while it runs
}

func newBondedInput(a addr.Address) (Input, error) {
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
	in := &bondedInput{listen: s.host}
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	failed := make(chan error, 1)
	err := in.serve(ctx, emit, func(at net.Addr) error {
		to, ok := at.(*net.UDPAddr)
		if !ok {
			return fmt.Errorf("unexpected address %v", at)
		}
		r, err := bond.Listen(in.listen, to)
		if err != nil {
			return err
		}
		in.mu.Lock()
		in.r = r
		in.mu.Unlock()
		wg.Go(func() {
			if err := r.Run(ctx); err != nil {
				failed <- err
				cancel()
			}
		})
		return nil
	})
	in.mu.Lock()
	in.r = nil
	in.mu.Unlock()
	select {
	case e := <-failed:
		return e
	default:
		return err
	}
}
