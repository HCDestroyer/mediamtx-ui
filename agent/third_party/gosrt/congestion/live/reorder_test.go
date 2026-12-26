package live

import (
	"net"
	"testing"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/packet"
	"github.com/stretchr/testify/require"
)

// A packet NAK'd again before its retransmission can have arrived is not sent twice.
func TestSendNAKOncePerRTT(t *testing.T) {
	retrans := 0
	s := NewSender(SendConfig{
		InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER),
		DropThreshold:         10_000_000,
		OnDeliver: func(p packet.Packet) {
			if p.Header().RetransmittedPacketFlag {
				retrans++
			}
		},
	})
	addr, _ := net.ResolveIPAddr("ip", "127.0.0.1")
	for i := 0; i < 10; i++ {
		p := packet.NewPacket(addr)
		p.Header().PktTsbpdTime = 1
		s.Push(p)
	}
	s.Tick(10)
	nak := []circular.Number{circular.New(3, packet.MAX_SEQUENCENUMBER), circular.New(5, packet.MAX_SEQUENCENUMBER)}

	s.NAK(nak) // no RTT known yet: always answered
	s.NAK(nak)
	require.Equal(t, 6, retrans)

	s.SetRTT(100_000)
	s.NAK(nak)
	require.Equal(t, 6, retrans, "within one RTT of the last retransmission")

	s.Tick(10 + 100_000)
	s.NAK(nak)
	require.Equal(t, 9, retrans, "one RTT later the retransmission may itself be lost")
	require.Equal(t, uint64(3), s.Stats().PktRetransSuppressed)
}

// reorderRun feeds 1000 packets/s for the given time; every 4th packet is held back by delay microseconds,
// lost ones never arrive. It returns how many sequence numbers were NAK'd, and how often each.
func reorderRun(t *testing.T, delay uint64, lost map[uint32]bool, seconds int) (naked int, perSeq map[uint32]int) {
	t.Helper()
	perSeq = map[uint32]int{}
	r := NewReceiver(ReceiveConfig{
		InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER),
		PeriodicACKInterval:   10_000,
		PeriodicNAKInterval:   20_000,
		ReorderMax:            30_000,
		OnSendNAK: func(list []circular.Number) {
			for i := 0; i < len(list); i += 2 {
				for s := list[i]; s.Lte(list[i+1]); s = s.Inc() {
					naked++
					perSeq[s.Val()]++
				}
			}
		},
	}).(*receiver)
	addr, _ := net.ResolveIPAddr("ip", "127.0.0.1")

	type arrival struct {
		at  uint64
		seq uint32
	}
	var held []arrival
	const latency = 120_000
	now := uint64(1_000_000)
	seq := uint32(0)
	for step := 0; step < seconds*100; step++ { // 10 ms ticks
		for i := 0; i < 10; i++ {
			at := now + uint64(i)*1_000
			// held-back packets that are due arrive first
			for len(held) > 0 && held[0].at <= at {
				p := packet.NewPacket(addr)
				p.Header().PacketSequenceNumber = circular.New(held[0].seq, packet.MAX_SEQUENCENUMBER)
				p.Header().PktTsbpdTime = held[0].at + latency
				r.Push(p)
				held = held[1:]
			}
			s := seq
			seq++
			if lost[s] {
				continue
			}
			if s%4 == 1 {
				held = append(held, arrival{at + delay, s})
				continue
			}
			p := packet.NewPacket(addr)
			p.Header().PacketSequenceNumber = circular.New(s, packet.MAX_SEQUENCENUMBER)
			p.Header().PktTsbpdTime = at + latency
			r.Push(p)
		}
		now += 10_000
		r.Tick(now)
	}
	return naked, perSeq
}

// Reordering alone, no loss: after the first reorders the receiver stops NAK'ing packets that are only late.
func TestRecvReorderNoNAKStorm(t *testing.T) {
	for _, delay := range []uint64{3_000, 15_000} {
		naked, _ := reorderRun(t, delay, nil, 5)
		// 5 s at 1000 pps = 1250 reordered packets; the old receiver NAK'd every one of them.
		require.Less(t, naked, 30, "delay %d µs", delay)
	}
}

// Real loss on a reordering path is still reported, and each lost packet only about once per round trip.
func TestRecvReorderStillReportsLoss(t *testing.T) {
	lost := map[uint32]bool{}
	for s := uint32(1000); s < 4000; s += 97 {
		if s%4 != 1 {
			lost[s] = true
		}
	}
	_, perSeq := reorderRun(t, 15_000, lost, 5)
	for s := range lost {
		require.NotZero(t, perSeq[s], "lost %d never NAK'd", s)
		// a lost packet stays missing for the whole 120 ms latency: one report per 40 ms is at most 4
		require.LessOrEqual(t, perSeq[s], 4, "lost %d NAK'd %d times", s, perSeq[s])
	}
}

// A packet that comes late, as almost every one does over several links, is not a lost one. One that had to be sent
// again, or never came, is.
func TestRecvLatePacketsAreNotLost(t *testing.T) {
	r := NewReceiver(ReceiveConfig{
		InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER),
		PeriodicACKInterval:   10_000,
		PeriodicNAKInterval:   20_000,
		ReorderMax:            30_000,
	})
	addr, _ := net.ResolveIPAddr("ip", "127.0.0.1")
	push := func(seq uint32, again bool) {
		p := packet.NewPacket(addr)
		p.Header().PacketSequenceNumber = circular.New(seq, packet.MAX_SEQUENCENUMBER)
		p.Header().PktTsbpdTime = 1_000_000
		p.Header().RetransmittedPacketFlag = again
		r.Push(p)
	}
	push(0, false)
	for s := uint32(1); s < 1000; s += 2 { // each pair the other way round
		push(s+1, false)
		push(s, false)
	}
	require.Equal(t, uint64(0), r.Stats().PktLoss)
	require.Equal(t, uint64(1001), r.Stats().PktUnique)

	push(1004, false) // 1001, 1002 and 1003 are missing
	require.Equal(t, uint64(3), r.Stats().PktLoss)
	push(1002, false)
	push(1002, false) // a copy changes nothing
	push(1001, true)
	require.Equal(t, uint64(2), r.Stats().PktLoss, "one sent again and one that never came")
}
