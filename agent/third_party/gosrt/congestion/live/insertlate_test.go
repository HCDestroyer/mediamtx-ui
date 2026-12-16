package live

import (
	"container/list"
	"math/rand"
	"testing"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/packet"
)

// naiveLate is the original forward scan of Push for packets that arrive below the highest sequence seen.
func naiveLate(l *list.List, pkt packet.Packet) (dup, inserted bool) {
	for e := l.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)
		if p.Header().PacketSequenceNumber == pkt.Header().PacketSequenceNumber {
			return true, false
		} else if p.Header().PacketSequenceNumber.Gt(pkt.Header().PacketSequenceNumber) {
			l.InsertBefore(pkt, e)
			return false, true
		}
	}
	return false, false
}

func seqs(l *list.List) []uint32 {
	var out []uint32
	for e := l.Front(); e != nil; e = e.Next() {
		out = append(out, e.Value.(packet.Packet).Header().PacketSequenceNumber.Val())
	}
	return out
}

// Searching from the back must leave the same list and the same counters as the forward scan, including near the
// sequence number wrap-around.
func TestInsertLateMatchesForwardScan(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for round := 0; round < 200; round++ {
		base := uint32(rng.Intn(60))
		if round%2 == 0 {
			base = packet.MAX_SEQUENCENUMBER - 30 - uint32(rng.Intn(10))
		}
		a := &receiver{packetList: list.New()}
		b := list.New()
		var gaps []uint32
		seq := base
		for i := 0; i < 80; i++ {
			seq = (seq + 1) & packet.MAX_SEQUENCENUMBER
			n := circular.New(seq, packet.MAX_SEQUENCENUMBER)
			if rng.Intn(4) == 0 {
				gaps = append(gaps, seq)
				continue
			}
			for _, l := range []*list.List{a.packetList, b} {
				p := packet.NewPacket(nil)
				p.Header().PacketSequenceNumber = n
				l.PushBack(p)
			}
		}
		for k := 0; k < 120; k++ {
			var s uint32
			if len(gaps) > 0 && rng.Intn(3) != 0 {
				s = gaps[rng.Intn(len(gaps))] // fills a gap, or repeats one
			} else {
				s = (base + 1 + uint32(rng.Intn(80))) & packet.MAX_SEQUENCENUMBER // may duplicate a present one
			}
			n := circular.New(s, packet.MAX_SEQUENCENUMBER)
			pa, pb := packet.NewPacket(nil), packet.NewPacket(nil)
			pa.Header().PacketSequenceNumber = n
			pb.Header().PacketSequenceNumber = n

			before := a.statistics
			a.insertLate(pa, 0)
			dup, ins := naiveLate(b, pb)

			gotDup := a.statistics.PktDuplicate != before.PktDuplicate
			gotIns := a.statistics.PktBuf != before.PktBuf
			if gotDup != dup || gotIns != ins {
				t.Fatalf("round %d seq %d: back scan dup=%v ins=%v, forward scan dup=%v ins=%v", round, s, gotDup, gotIns, dup, ins)
			}
		}
		ga, gb := seqs(a.packetList), seqs(b)
		if len(ga) != len(gb) {
			t.Fatalf("round %d: list length %d vs %d", round, len(ga), len(gb))
		}
		for i := range ga {
			if ga[i] != gb[i] {
				t.Fatalf("round %d: lists differ at %d: %d vs %d", round, i, ga[i], gb[i])
			}
		}
	}
}
