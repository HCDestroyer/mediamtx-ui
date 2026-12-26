package live

import (
	"container/list"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/congestion"
	"github.com/datarhei/gosrt/packet"
)

// ReceiveConfig is the configuration for the liveRecv congestion control
type ReceiveConfig struct {
	InitialSequenceNumber circular.Number
	PeriodicACKInterval   uint64 // microseconds
	PeriodicNAKInterval   uint64 // microseconds
	ReorderMax            uint64 // microseconds, cap of the learned reorder tolerance (0 = do not learn)
	OnSendACK             func(seq circular.Number, light bool)
	OnSendNAK             func(list []circular.Number)
	OnDeliver             func(p packet.Packet)
}

// receiver implements the Receiver interface
type receiver struct {
	maxSeenSequenceNumber       circular.Number
	lastACKSequenceNumber       circular.Number
	lastDeliveredSequenceNumber circular.Number
	packetList                  *list.List
	// ackCursor is the last element of packetList that is already covered by lastACKSequenceNumber. ACK and NAK
	// scans resume after it instead of walking the whole list every 10 ms. Elements only leave the list from the
	// front, so a removed cursor means every element before it is gone too (nil = start from the front).
	ackCursor *list.Element
	scratch   []*list.Element
	lock      sync.RWMutex

	nPackets uint

	periodicACKInterval uint64 // config
	periodicNAKInterval uint64 // config

	lastPeriodicACK uint64
	lastPeriodicNAK uint64

	// Gap tracking, so reordering on the path does not turn into a NAK storm: a gap is reported only once it is
	// older than the reorder tolerance, and reported again only after a round trip (see periodicNAK).
	now        uint64          // clock of the last Tick, microseconds
	gaps       map[uint32]*gap // by first missing sequence number
	gapGen     uint32
	reorderTol uint64 // microseconds, learned from packets that arrive late without being retransmitted
	reorderMax uint64

	avgPayloadSize  float64 // bytes
	avgLinkCapacity float64 // packets per second

	probeTime    time.Time
	probeNextSeq circular.Number

	statistics congestion.ReceiveStats

	rate struct {
		last   uint64 // microseconds
		period uint64

		packets      uint64
		bytes        uint64
		bytesRetrans uint64

		packetsPerSecond float64
		bytesPerSecond   float64

		pktLossRate float64
	}

	sendACK func(seq circular.Number, light bool)
	sendNAK func(list []circular.Number)
	deliver func(p packet.Packet)
}

// NewReceiver takes a ReceiveConfig and returns a new Receiver
func NewReceiver(config ReceiveConfig) congestion.Receiver {
	r := &receiver{
		maxSeenSequenceNumber:       config.InitialSequenceNumber.Dec(),
		lastACKSequenceNumber:       config.InitialSequenceNumber.Dec(),
		lastDeliveredSequenceNumber: config.InitialSequenceNumber.Dec(),
		packetList:                  list.New(),

		periodicACKInterval: config.PeriodicACKInterval,
		periodicNAKInterval: config.PeriodicNAKInterval,

		gaps:       map[uint32]*gap{},
		reorderMax: config.ReorderMax,

		avgPayloadSize: 1456, //  5.1.2. SRT's Default LiveCC Algorithm

		sendACK: config.OnSendACK,
		sendNAK: config.OnSendNAK,
		deliver: config.OnDeliver,
	}

	if r.sendACK == nil {
		r.sendACK = func(seq circular.Number, light bool) {}
	}

	if r.sendNAK == nil {
		r.sendNAK = func(list []circular.Number) {}
	}

	if r.deliver == nil {
		r.deliver = func(p packet.Packet) {}
	}

	r.rate.last = 0
	r.rate.period = uint64(time.Second.Microseconds())

	return r
}

func (r *receiver) Stats() congestion.ReceiveStats {
	r.lock.Lock()
	defer r.lock.Unlock()

	r.statistics.BytePayload = uint64(r.avgPayloadSize)
	r.statistics.MbpsEstimatedRecvBandwidth = r.rate.bytesPerSecond * 8 / 1024 / 1024
	r.statistics.MbpsEstimatedLinkCapacity = r.avgLinkCapacity * packet.MAX_PAYLOAD_SIZE * 8 / 1024 / 1024
	r.statistics.PktLossRate = r.rate.pktLossRate

	return r.statistics
}

func (r *receiver) PacketRate() (pps, bps, capacity float64) {
	r.lock.Lock()
	defer r.lock.Unlock()

	pps = r.rate.packetsPerSecond
	bps = r.rate.bytesPerSecond
	capacity = r.avgLinkCapacity

	return
}

func (r *receiver) Flush() {
	r.lock.Lock()
	defer r.lock.Unlock()

	r.packetList = r.packetList.Init()
	r.ackCursor = nil
	clear(r.gaps)
}

// gap is a run of missing sequence numbers [start, end] and its NAK history.
type gap struct {
	end     circular.Number
	first   uint64 // when it was first seen
	lastNAK uint64
	naked   bool
	gen     uint32
}

// fillGap updates the gap holding seq, which just arrived late. A packet that was never retransmitted arrived
// late because the path reordered it: how long its gap waited is the reorder delay to tolerate from now on.
func (r *receiver) fillGap(seq circular.Number, reordered bool) {
	for k, g := range r.gaps {
		start := circular.New(k, packet.MAX_SEQUENCENUMBER)
		if seq.Lt(start) || seq.Gt(g.end) {
			continue
		}

		if reordered {
			// The clock moves in Tick steps, so a short reorder measures 0: tolerate at least one step.
			d := r.now - g.first
			if tol := min(max(d+d/4, r.periodicACKInterval), r.reorderMax); tol > r.reorderTol {
				r.reorderTol = tol
			}
		}

		delete(r.gaps, k)
		if seq.Gt(start) {
			left := *g
			left.end = seq.Dec()
			r.gaps[k] = &left
		}
		if seq.Lt(g.end) {
			r.gaps[seq.Inc().Val()] = g
		}
		return
	}
}

func (r *receiver) Push(pkt packet.Packet) {
	r.lock.Lock()
	defer r.lock.Unlock()

	if pkt == nil {
		return
	}

	// This is not really well (not at all) described in the specs. See core.cpp and window.h
	// and search for PUMASK_SEQNO_PROBE (0xF). Every 16th and 17th packet are
	// sent in pairs. This is used as a probe for the theoretical capacity of the link.
	if !pkt.Header().RetransmittedPacketFlag {
		probe := pkt.Header().PacketSequenceNumber.Val() & 0xF
		if probe == 0 {
			r.probeTime = time.Now()
			r.probeNextSeq = pkt.Header().PacketSequenceNumber.Inc()
		} else if probe == 1 && pkt.Header().PacketSequenceNumber.Equals(r.probeNextSeq) && !r.probeTime.IsZero() && pkt.Len() != 0 {
			// The time between packets scaled to a fully loaded packet
			diff := float64(time.Since(r.probeTime).Microseconds()) * (packet.MAX_PAYLOAD_SIZE / float64(pkt.Len()))
			if diff != 0 {
				// Here we're doing an average of the measurements.
				r.avgLinkCapacity = 0.875*r.avgLinkCapacity + 0.125*1_000_000/diff
			}
		} else {
			r.probeTime = time.Time{}
		}
	} else {
		r.probeTime = time.Time{}
	}

	r.nPackets++

	pktLen := pkt.Len()

	r.rate.packets++
	r.rate.bytes += pktLen

	r.statistics.Pkt++
	r.statistics.Byte += pktLen

	//pkt.PktTsbpdTime = pkt.Timestamp + r.delay
	if pkt.Header().RetransmittedPacketFlag {
		r.statistics.PktRetrans++
		r.statistics.ByteRetrans += pktLen

		r.rate.bytesRetrans += pktLen
	}

	//  5.1.2. SRT's Default LiveCC Algorithm
	r.avgPayloadSize = 0.875*r.avgPayloadSize + 0.125*float64(pktLen)

	// A packet below what was already delivered or acknowledged is a copy (the original arrived) or comes after
	// its hole was given up on (counted once, as a drop, in periodicACK). Either way it is no new loss: upstream
	// counted it as a drop, so a path that reorders showed "dropped" packets for every needless retransmission.
	if pkt.Header().PacketSequenceNumber.Lte(r.lastDeliveredSequenceNumber) {
		// Too old, because up until r.lastDeliveredSequenceNumber, we already delivered
		r.statistics.PktBelated++
		r.statistics.ByteBelated += pktLen

		r.statistics.PktDuplicate++

		return
	}

	if pkt.Header().PacketSequenceNumber.Lt(r.lastACKSequenceNumber) {
		// Already acknowledged, ignoring
		r.statistics.PktDuplicate++

		return
	}

	if pkt.Header().PacketSequenceNumber.Equals(r.maxSeenSequenceNumber.Inc()) {
		// In order, the packet we expected
		r.maxSeenSequenceNumber = pkt.Header().PacketSequenceNumber
	} else if pkt.Header().PacketSequenceNumber.Lte(r.maxSeenSequenceNumber) {
		// Out of order, is it a missing piece? put it in the correct position. The gap a retransmission fills is
		// almost always near the newest end of the list (about one round trip behind), so the search starts at the
		// back instead of walking the whole latency window from the front.
		r.insertLate(pkt, pktLen)

		return
	} else {
		// Too far ahead, there are some missing sequence numbers. On a path that does not reorder, report them
		// at once. Once the path has shown reordering (reorderTol > 0), most of these arrive a moment later, so
		// the report is left to periodicNAK, which waits out the tolerance.
		start, end := r.maxSeenSequenceNumber.Inc(), pkt.Header().PacketSequenceNumber.Dec()
		g := &gap{end: end, first: r.now}
		if r.reorderTol == 0 {
			g.naked, g.lastNAK = true, r.now
			r.sendNAK([]circular.Number{start, end})
		}
		if r.gaps == nil {
			r.gaps = map[uint32]*gap{}
		}
		r.gaps[start.Val()] = g

		len := uint64(end.Distance(start)) + 1 // upstream counted this packet too, which did come
		r.statistics.PktLoss += len
		r.statistics.ByteLoss += len * uint64(r.avgPayloadSize)

		r.maxSeenSequenceNumber = pkt.Header().PacketSequenceNumber
	}

	r.statistics.PktBuf++
	r.statistics.PktUnique++

	r.statistics.ByteBuf += pktLen
	r.statistics.ByteUnique += pktLen

	r.packetList.PushBack(pkt)
}

// insertLate puts a packet that arrived after a higher sequence number into its place in the list. Same result as
// scanning from the front for the first greater element: a duplicate is dropped, and nothing is inserted when no
// element is greater (cannot happen while the list holds everything above the last delivered packet).
func (r *receiver) insertLate(pkt packet.Packet, pktLen uint64) {
	seq := pkt.Header().PacketSequenceNumber
	e := r.packetList.Back()
	for e != nil && e.Value.(packet.Packet).Header().PacketSequenceNumber.Gt(seq) {
		e = e.Prev()
	}

	var next *list.Element
	if e == nil {
		next = r.packetList.Front()
	} else {
		if e.Value.(packet.Packet).Header().PacketSequenceNumber == seq {
			// Already received (has been sent more than once), ignoring
			r.statistics.PktDuplicate++
			return
		}
		next = e.Next()
	}
	if next == nil {
		return
	}

	// Late arrival, this fills a gap
	r.fillGap(seq, !pkt.Header().RetransmittedPacketFlag)
	if !pkt.Header().RetransmittedPacketFlag && r.statistics.PktLoss > 0 {
		// It was late, not lost: over several links almost every packet is late, and all of them showed as lost.
		r.statistics.PktLoss--
		r.statistics.ByteLoss -= min(r.statistics.ByteLoss, uint64(r.avgPayloadSize))
	}

	r.statistics.PktBuf++
	r.statistics.PktUnique++

	r.statistics.ByteBuf += pktLen
	r.statistics.ByteUnique += pktLen

	r.packetList.InsertBefore(pkt, next)
}

// scanStart is where the next ACK/NAK scan begins: right after the last element already covered by an ACK.
func (r *receiver) scanStart() *list.Element {
	if r.ackCursor != nil {
		return r.ackCursor.Next()
	}
	return r.packetList.Front()
}

func (r *receiver) periodicACK(now uint64) (ok bool, sequenceNumber circular.Number, lite bool) {
	r.lock.Lock()
	defer r.lock.Unlock()

	r.now = now

	// 4.8.1. Packet Acknowledgement (ACKs, ACKACKs)
	if now-r.lastPeriodicACK < r.periodicACKInterval {
		if r.nPackets >= 64 {
			lite = true // Send light ACK
		} else {
			return
		}
	}

	minPktTsbpdTime, maxPktTsbpdTime := uint64(0), uint64(0)
	ackSequenceNumber := r.lastACKSequenceNumber

	e := r.packetList.Front()
	if e != nil {
		p := e.Value.(packet.Packet)

		minPktTsbpdTime = p.Header().PktTsbpdTime
		maxPktTsbpdTime = p.Header().PktTsbpdTime
	}

	// Find the sequence number up until we have all in a row.
	// Where the first gap is (or at the end of the list) is where we can ACK to.

	for e := r.scanStart(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		// Skip packets that we already ACK'd.
		if p.Header().PacketSequenceNumber.Lte(ackSequenceNumber) {
			continue
		}

		// If there are packets that should have been delivered by now, move forward. Moving past a hole gives up
		// on the packets missing in it: this is the only place a packet is lost for good.
		if p.Header().PktTsbpdTime <= now {
			if missing := p.Header().PacketSequenceNumber.Distance(ackSequenceNumber); missing > 1 {
				r.statistics.PktDrop += uint64(missing - 1)
				r.statistics.ByteDrop += uint64(missing-1) * uint64(r.avgPayloadSize)
			}
			ackSequenceNumber = p.Header().PacketSequenceNumber
			r.ackCursor = e
			continue
		}

		// Check if the packet is the next in the row.
		if p.Header().PacketSequenceNumber.Equals(ackSequenceNumber.Inc()) {
			ackSequenceNumber = p.Header().PacketSequenceNumber
			maxPktTsbpdTime = p.Header().PktTsbpdTime
			r.ackCursor = e
			continue
		}

		break
	}

	ok = true
	sequenceNumber = ackSequenceNumber.Inc()

	// Keep track of the last ACK's sequence number. With this we can faster ignore
	// packets that come in late that have a lower sequence number.
	r.lastACKSequenceNumber = ackSequenceNumber

	r.lastPeriodicACK = now
	r.nPackets = 0

	r.statistics.MsBuf = (maxPktTsbpdTime - minPktTsbpdTime) / 1_000

	return
}

func (r *receiver) periodicNAK(now uint64) []circular.Number {
	r.lock.Lock()
	defer r.lock.Unlock()

	if now-r.lastPeriodicNAK < r.periodicNAKInterval {
		return nil
	}

	list := []circular.Number{}

	// The NAK interval is (RTT+4*RTTVar)/2, so twice it is how long a retransmission may take to arrive.
	repeat := 2 * r.periodicNAKInterval
	if r.reorderTol -= r.reorderTol / 128; r.reorderTol < 1_000 {
		r.reorderTol = 0 // the path stopped reordering: back to immediate NAKs
	}
	r.gapGen++
	if r.gaps == nil {
		r.gaps = map[uint32]*gap{}
	}

	// Send a periodic NAK

	ackSequenceNumber := r.lastACKSequenceNumber

	// Send a NAK for all gaps.
	// Not all gaps might get announced because the size of the NAK packet is limited.
	for e := r.scanStart(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		// Skip packets that we already ACK'd.
		if p.Header().PacketSequenceNumber.Lte(ackSequenceNumber) {
			continue
		}

		// If this packet is not in sequence, we stop here and report that gap.
		if !p.Header().PacketSequenceNumber.Equals(ackSequenceNumber.Inc()) {
			start, end := ackSequenceNumber.Inc(), p.Header().PacketSequenceNumber.Dec()

			g := r.gaps[start.Val()]
			if g == nil {
				g = &gap{first: now}
				r.gaps[start.Val()] = g
			}
			g.end = end
			g.gen = r.gapGen

			if now-g.first >= r.reorderTol && (!g.naked || now-g.lastNAK >= repeat) {
				g.naked = true
				g.lastNAK = now

				list = append(list, start, end)
			}
		}

		ackSequenceNumber = p.Header().PacketSequenceNumber
	}

	r.lastPeriodicNAK = now

	for k, g := range r.gaps {
		if g.gen != r.gapGen {
			delete(r.gaps, k) // filled, or already acknowledged past
		}
	}

	return list
}

func (r *receiver) Tick(now uint64) {
	if ok, sequenceNumber, lite := r.periodicACK(now); ok {
		r.sendACK(sequenceNumber, lite)
	}

	if list := r.periodicNAK(now); len(list) != 0 {
		r.sendNAK(list)
	}

	// Deliver packets whose PktTsbpdTime is ripe
	r.lock.Lock()
	removeList := r.scratch[:0]
	for e := r.packetList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		if p.Header().PacketSequenceNumber.Lte(r.lastACKSequenceNumber) && p.Header().PktTsbpdTime <= now {
			r.statistics.PktBuf--
			r.statistics.ByteBuf -= p.Len()

			r.lastDeliveredSequenceNumber = p.Header().PacketSequenceNumber

			r.deliver(p)
			removeList = append(removeList, e)
		} else {
			break
		}
	}

	for _, e := range removeList {
		if e == r.ackCursor {
			r.ackCursor = nil
		}
		r.packetList.Remove(e)
	}
	clear(removeList)
	r.scratch = removeList[:0]
	r.lock.Unlock()

	r.lock.Lock()
	tdiff := now - r.rate.last // microseconds

	if tdiff > r.rate.period {
		r.rate.packetsPerSecond = float64(r.rate.packets) / (float64(tdiff) / 1000 / 1000)
		r.rate.bytesPerSecond = float64(r.rate.bytes) / (float64(tdiff) / 1000 / 1000)
		if r.rate.bytes != 0 {
			r.rate.pktLossRate = float64(r.rate.bytesRetrans) / float64(r.rate.bytes) * 100
		} else {
			r.rate.bytes = 0
		}

		r.rate.packets = 0
		r.rate.bytes = 0
		r.rate.bytesRetrans = 0

		r.rate.last = now
	}
	r.lock.Unlock()
}

func (r *receiver) SetNAKInterval(nakInterval uint64) {
	r.lock.Lock()
	defer r.lock.Unlock()

	r.periodicNAKInterval = nakInterval
}

func (r *receiver) String(t uint64) string {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("maxSeen=%d lastACK=%d lastDelivered=%d\n", r.maxSeenSequenceNumber.Val(), r.lastACKSequenceNumber.Val(), r.lastDeliveredSequenceNumber.Val()))

	r.lock.RLock()
	for e := r.packetList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		b.WriteString(fmt.Sprintf("   %d @ %d (in %d)\n", p.Header().PacketSequenceNumber.Val(), p.Header().PktTsbpdTime, int64(p.Header().PktTsbpdTime)-int64(t)))
	}
	r.lock.RUnlock()

	return b.String()
}
