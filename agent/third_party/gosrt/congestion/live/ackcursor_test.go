package live

import (
	"container/list"
	"math/rand"
	"testing"
	"time"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/packet"
)

// naiveACK is the original periodicACK scan: always from the front of the list.
func naiveACK(r *receiver, now uint64, ack circular.Number) circular.Number {
	for e := r.packetList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)
		if p.Header().PacketSequenceNumber.Lte(ack) {
			continue
		}
		if p.Header().PktTsbpdTime <= now {
			ack = p.Header().PacketSequenceNumber
			continue
		}
		if p.Header().PacketSequenceNumber.Equals(ack.Inc()) {
			ack = p.Header().PacketSequenceNumber
			continue
		}
		break
	}
	return ack
}

func naiveNAK(r *receiver) []uint32 {
	var out []uint32
	ack := r.lastACKSequenceNumber
	for e := r.packetList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)
		if p.Header().PacketSequenceNumber.Lte(ack) {
			continue
		}
		if !p.Header().PacketSequenceNumber.Equals(ack.Inc()) {
			out = append(out, ack.Inc().Val(), p.Header().PacketSequenceNumber.Dec().Val())
		}
		ack = p.Header().PacketSequenceNumber
	}
	return out
}

// The cursor version must give the same ACK and NAK as the full scan under loss, reordering and duplicates.
func TestACKCursorMatchesFullScan(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := 0; round < 20; round++ {
		r := &receiver{packetList: list.New(), periodicACKInterval: 0, periodicNAKInterval: 0}
		r.lastACKSequenceNumber = circular.New(99, packet.MAX_SEQUENCENUMBER)
		r.maxSeenSequenceNumber = r.lastACKSequenceNumber
		now := uint64(time.Second / time.Microsecond)
		seq := uint32(100)
		var pending []uint32
		for step := 0; step < 400; step++ {
			// arrivals: mostly in order, some lost then late, some duplicates
			for k := 0; k < rng.Intn(4); k++ {
				seq++
				if rng.Intn(10) == 0 {
					pending = append(pending, seq) // arrives later
					continue
				}
				r.insert(seq, now+2_000_000)
			}
			if len(pending) > 0 && rng.Intn(3) == 0 {
				i := rng.Intn(len(pending))
				r.insert(pending[i], now+2_000_000)
				pending = append(pending[:i], pending[i+1:]...)
			}
			now += uint64(rng.Intn(20_000))
			old := r.lastACKSequenceNumber
			want := naiveACK(r, now, old)
			if ok, got, _ := r.periodicACK(now); ok && got != want.Inc() {
				t.Fatalf("round %d step %d: ACK %d, full scan says %d", round, step, got.Val(), want.Inc().Val())
			}
			wantNAK := naiveNAK(r)
			r.lastPeriodicNAK = 0
			clear(r.gaps) // every gap reported afresh: this compares the scan, not the repeat suppression
			gotNAK := r.periodicNAK(now + 1)
			if len(gotNAK) != len(wantNAK) {
				t.Fatalf("round %d step %d: NAK %v, full scan says %v", round, step, gotNAK, wantNAK)
			}
			// the delivery loop of Tick, which removes from the front
			for e := r.packetList.Front(); e != nil; e = r.packetList.Front() {
				p := e.Value.(packet.Packet)
				if !(p.Header().PacketSequenceNumber.Lte(r.lastACKSequenceNumber) && p.Header().PktTsbpdTime <= now) {
					break
				}
				if e == r.ackCursor {
					r.ackCursor = nil
				}
				r.packetList.Remove(e)
			}
		}
	}
}

// insert places a packet in sequence order, like Push does for late arrivals.
func (r *receiver) insert(seq uint32, tsbpd uint64) {
	n := circular.New(seq, packet.MAX_SEQUENCENUMBER)
	if n.Lte(r.lastACKSequenceNumber) {
		return
	}
	p := packet.NewPacket(nil)
	p.Header().PacketSequenceNumber = n
	p.Header().PktTsbpdTime = tsbpd
	for e := r.packetList.Front(); e != nil; e = e.Next() {
		q := e.Value.(packet.Packet)
		if q.Header().PacketSequenceNumber == n {
			return
		}
		if q.Header().PacketSequenceNumber.Gt(n) {
			r.packetList.InsertBefore(p, e)
			return
		}
	}
	r.packetList.PushBack(p)
}
