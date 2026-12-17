package srt

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/congestion"
	"github.com/datarhei/gosrt/congestion/live"
	"github.com/datarhei/gosrt/packet"
)

type countingSender struct {
	congestion.Sender
	ticks atomic.Int64
}

func (s *countingSender) Tick(now uint64) { s.ticks.Add(1) }

func hubConn(ctx context.Context) (*srtConn, *countingSender) {
	snd := &countingSender{Sender: live.NewSender(live.SendConfig{InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER)})}
	c := &srtConn{
		ctx:   ctx,
		start: time.Now(),
		recv:  live.NewReceiver(live.ReceiveConfig{InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER)}),
		snd:   snd,
	}
	return c, snd
}

func shardRunning(h *tickHub) int {
	n := 0
	for _, s := range h.shards {
		s.mu.Lock()
		if s.running {
			n++
		}
		s.mu.Unlock()
	}
	return n
}

// Connections are ticked about every 10 ms; removed and closed ones stop, and idle shards stop their goroutine.
func TestTickHub(t *testing.T) {
	h := newTickHub(2)
	ctx, cancel := context.WithCancel(context.Background())
	a, sa := hubConn(context.Background())
	b, sb := hubConn(ctx)
	c, sc := hubConn(context.Background())
	h.add(a)
	h.add(b)
	h.add(c)

	time.Sleep(200 * time.Millisecond)
	for name, s := range map[string]*countingSender{"a": sa, "b": sb, "c": sc} {
		if n := s.ticks.Load(); n < 10 || n > 30 {
			t.Fatalf("%s ticked %d times in 200 ms, want about 20", name, n)
		}
	}

	h.remove(a)
	cancel() // b closed without remove: the hub drops it by itself
	time.Sleep(50 * time.Millisecond)
	na, nb := sa.ticks.Load(), sb.ticks.Load()
	time.Sleep(100 * time.Millisecond)
	if sa.ticks.Load() != na || sb.ticks.Load() != nb {
		t.Fatal("a removed or closed connection is still ticked")
	}
	if sc.ticks.Load() < 20 {
		t.Fatal("the remaining connection stopped ticking")
	}

	h.remove(c)
	time.Sleep(50 * time.Millisecond)
	if n := shardRunning(h); n != 0 {
		t.Fatalf("%d shard goroutines still running with no connections", n)
	}

	d, sd := hubConn(context.Background()) // and they start again
	h.add(d)
	time.Sleep(60 * time.Millisecond)
	if sd.ticks.Load() == 0 {
		t.Fatal("a shard did not restart for a new connection")
	}
	h.remove(d)
}
