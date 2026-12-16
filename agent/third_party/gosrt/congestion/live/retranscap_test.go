package live

import (
	"net"
	"testing"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/packet"
	"github.com/stretchr/testify/require"
)

// capRun sends 1000 packets/s of 1000 bytes (1 MB/s) with ticks every 10 ms. From second 1 on, nakEvery ticks the
// receiver reports every packet still in the loss list as missing, as a receiver behind a saturated queue does.
// It returns the retransmitted bytes per second of the run and the sender.
func capRun(t *testing.T, overhead int64, seconds int, nakEvery int) ([]uint64, *sender) {
	t.Helper()
	perSecond := make([]uint64, seconds)
	var now uint64 = 1_000_000
	start := now
	clock := now
	s := NewSender(SendConfig{
		InitialSequenceNumber: circular.New(0, packet.MAX_SEQUENCENUMBER),
		DropThreshold:         2_000_000,
		OverheadBW:            overhead,
		OnDeliver: func(p packet.Packet) {
			if p.Header().RetransmittedPacketFlag {
				perSecond[(clock-start)/1_000_000] += p.Len()
			}
		},
	}).(*sender)
	s.SetRTT(1_000)
	addr, _ := net.ResolveIPAddr("ip", "127.0.0.1")
	payload := make([]byte, 1000)
	seq := uint32(0)
	for step := 0; step < seconds*100; step++ {
		for i := 0; i < 10; i++ {
			p := packet.NewPacket(addr)
			p.SetData(payload)
			p.Header().PktTsbpdTime = now + uint64(i)*1_000
			s.Push(p)
			seq++
		}
		now += 10_000
		clock = now - 1 // the last tick of a second still counts in that second
		s.Tick(clock)
		if clock-start >= 1_000_000 && step%nakEvery == 0 {
			s.NAK([]circular.Number{circular.New(0, packet.MAX_SEQUENCENUMBER), circular.New(seq-1, packet.MAX_SEQUENCENUMBER)})
		}
	}
	return perSecond, s
}

// Everything reported lost on every tick: without the cap the sender resends its whole loss list each RTT
// (many times the input); with OverheadBW 25 it adds at most 25 % of the input once the budget is spent.
func TestSendRetransCappedAtOverhead(t *testing.T) {
	free, _ := capRun(t, 0, 4, 1)
	require.Greater(t, free[3], uint64(5_000_000), "upstream behavior: no limit")

	capped, s := capRun(t, 25, 4, 1)
	for sec := 2; sec < 4; sec++ { // second 1 may also spend the initial burst
		require.LessOrEqual(t, capped[sec], uint64(260_000), "second %d", sec)
		require.Greater(t, capped[sec], uint64(200_000), "second %d: the allowed overhead is used", sec)
	}
	require.NotZero(t, s.Stats().PktRetransCapped)
}

// A short outage is repaired at once: the budget holds a quarter of a second of input with the default overhead.
func TestSendRetransBurstWithinBudget(t *testing.T) {
	_, s := capRun(t, 25, 3, 1_000_000) // no NAKs: the budget fills up
	retrans := 0
	s.deliver = func(p packet.Packet) {
		if p.Header().RetransmittedPacketFlag {
			retrans++
		}
	}
	last := s.nextSequenceNumber.Val() - 20 // well behind the packets not sent yet
	s.NAK([]circular.Number{circular.New(last-200, packet.MAX_SEQUENCENUMBER), circular.New(last-1, packet.MAX_SEQUENCENUMBER)})
	require.Equal(t, 200, retrans, "200 ms of input fits in the 250 ms budget")
	require.Zero(t, s.Stats().PktRetransCapped)
}
