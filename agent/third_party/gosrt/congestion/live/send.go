package live

import (
	"container/list"
	"sync"
	"time"

	"github.com/datarhei/gosrt/circular"
	"github.com/datarhei/gosrt/congestion"
	"github.com/datarhei/gosrt/packet"
)

// SendConfig is the configuration for the liveSend congestion control
type SendConfig struct {
	InitialSequenceNumber circular.Number
	DropThreshold         uint64
	MaxBW                 int64
	InputBW               int64
	MinInputBW            int64
	OverheadBW            int64
	OnDeliver             func(p packet.Packet)
}

// sender implements the Sender interface
type sender struct {
	scratch            []*list.Element // reused by Tick so it does not allocate every 10 ms
	nextSequenceNumber circular.Number
	dropThreshold      uint64

	packetList *list.List
	lossList   *list.List
	lock       sync.RWMutex

	avgPayloadSize float64 // bytes
	pktSndPeriod   float64 // microseconds
	maxBW          float64 // bytes/s
	inputBW        float64 // bytes/s
	overheadBW     float64 // percent

	statistics congestion.SendStats

	probeTime uint64

	now uint64 // clock of the last Tick, microseconds
	rtt uint64 // microseconds, 0 = unknown (no suppression)

	// Retransmissions may add at most overheadBW percent of the measured input rate (see NAK). The budget is in
	// bytes, refilled on every Tick and capped at retransBurst seconds' worth.
	retransBudget   float64
	retransBudgetAt uint64 // microseconds, 0 = never refilled
	wanted          map[uint32]struct{} // asked for again and still waiting for budget

	rate struct {
		period uint64 // microseconds
		last   uint64

		bytes        uint64
		bytesSent    uint64
		bytesRetrans uint64

		estimatedInputBW float64 // bytes/s
		estimatedSentBW  float64 // bytes/s

		pktLossRate float64
	}

	deliver func(p packet.Packet)
}

// NewSender takes a SendConfig and returns a new Sender
func NewSender(config SendConfig) congestion.Sender {
	s := &sender{
		nextSequenceNumber: config.InitialSequenceNumber,
		dropThreshold:      config.DropThreshold,
		packetList:         list.New(),
		lossList:           list.New(),

		avgPayloadSize: packet.MAX_PAYLOAD_SIZE, //  5.1.2. SRT's Default LiveCC Algorithm
		maxBW:          float64(config.MaxBW),
		inputBW:        float64(config.InputBW),
		overheadBW:     float64(config.OverheadBW),

		deliver: config.OnDeliver,
	}

	if s.deliver == nil {
		s.deliver = func(p packet.Packet) {}
	}

	s.maxBW = 128 * 1024 * 1024 // 1 Gbit/s
	s.pktSndPeriod = (s.avgPayloadSize + 16) * 1_000_000 / s.maxBW

	s.rate.period = uint64(time.Second.Microseconds())
	s.rate.last = 0

	return s
}

func (s *sender) Stats() congestion.SendStats {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.statistics.UsPktSndPeriod = s.pktSndPeriod
	s.statistics.BytePayload = uint64(s.avgPayloadSize)
	s.statistics.MsBuf = 0

	max := s.lossList.Back()
	min := s.lossList.Front()

	if max != nil && min != nil {
		s.statistics.MsBuf = (max.Value.(packet.Packet).Header().PktTsbpdTime - min.Value.(packet.Packet).Header().PktTsbpdTime) / 1_000
	}

	s.statistics.MbpsEstimatedInputBandwidth = s.rate.estimatedInputBW * 8 / 1024 / 1024
	s.statistics.MbpsEstimatedSentBandwidth = s.rate.estimatedSentBW * 8 / 1024 / 1024

	s.statistics.PktLossRate = s.rate.pktLossRate

	return s.statistics
}

func (s *sender) Flush() {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.packetList = s.packetList.Init()
	s.lossList = s.lossList.Init()
}

func (s *sender) Push(p packet.Packet) {
	s.lock.Lock()
	defer s.lock.Unlock()

	if p == nil {
		return
	}

	// Give to the packet a sequence number
	p.Header().PacketSequenceNumber = s.nextSequenceNumber
	p.Header().PacketPositionFlag = packet.SinglePacket
	p.Header().OrderFlag = false
	p.Header().MessageNumber = 1

	s.nextSequenceNumber = s.nextSequenceNumber.Inc()

	pktLen := p.Len()

	s.statistics.PktBuf++
	s.statistics.ByteBuf += pktLen

	// Input bandwidth calculation
	s.rate.bytes += pktLen

	p.Header().Timestamp = uint32(p.Header().PktTsbpdTime & uint64(packet.MAX_TIMESTAMP))

	// Every 16th and 17th packet should be sent at the same time in order
	// for the receiver to determine the link capacity. Not really well
	// documented in the specs.
	// PktTsbpdTime is used for the timing of sending the packets. Here we
	// can modify it because it has already been used to set the packet's
	// timestamp.
	probe := p.Header().PacketSequenceNumber.Val() & 0xF
	if probe == 0 {
		s.probeTime = p.Header().PktTsbpdTime
	} else if probe == 1 {
		p.Header().PktTsbpdTime = s.probeTime
	}

	s.packetList.PushBack(p)

	s.statistics.PktFlightSize = uint64(s.packetList.Len())
}

func (s *sender) Tick(now uint64) {
	// Deliver packets whose PktTsbpdTime is ripe
	s.lock.Lock()
	s.now = now
	removeList := s.scratch[:0]
	for e := s.packetList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)
		if p.Header().PktTsbpdTime <= now {
			s.statistics.Pkt++
			s.statistics.PktUnique++

			pktLen := p.Len()

			s.statistics.Byte += pktLen
			s.statistics.ByteUnique += pktLen

			s.statistics.UsSndDuration += uint64(s.pktSndPeriod)

			//  5.1.2. SRT's Default LiveCC Algorithm
			s.avgPayloadSize = 0.875*s.avgPayloadSize + 0.125*float64(pktLen)

			s.rate.bytesSent += pktLen

			s.deliver(p)
			removeList = append(removeList, e)
		} else {
			break
		}
	}

	for _, e := range removeList {
		s.lossList.PushBack(e.Value)
		s.packetList.Remove(e)
	}
	clear(removeList)
	s.scratch = removeList[:0]
	s.lock.Unlock()

	s.lock.Lock()
	removeList = s.scratch[:0]
	for e := s.lossList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		if p.Header().PktTsbpdTime+s.dropThreshold > now {
			break // the list is in sending order: nothing behind this one is old enough either
		}
		if p.Header().PktTsbpdTime+s.dropThreshold <= now {
			// Dropped packet because too old
			s.statistics.PktDrop++
			s.statistics.PktLoss++
			s.statistics.ByteDrop += p.Len()
			s.statistics.ByteLoss += p.Len()

			removeList = append(removeList, e)
		}
	}

	// These packets are not needed anymore (too late)
	for _, e := range removeList {
		p := e.Value.(packet.Packet)

		s.statistics.PktBuf--
		s.statistics.ByteBuf -= p.Len()

		s.lossList.Remove(e)
		delete(s.wanted, p.Header().PacketSequenceNumber.Val())

		// This packet has been ACK'd and we don't need it anymore
		p.Decommission()
	}
	clear(removeList)
	s.scratch = removeList[:0]
	s.lock.Unlock()

	s.lock.Lock()
	tdiff := now - s.rate.last

	if tdiff > s.rate.period {
		s.rate.estimatedInputBW = float64(s.rate.bytes) / (float64(tdiff) / 1000 / 1000)
		s.rate.estimatedSentBW = float64(s.rate.bytesSent) / (float64(tdiff) / 1000 / 1000)
		if s.rate.bytesSent != 0 {
			s.rate.pktLossRate = float64(s.rate.bytesRetrans) / float64(s.rate.bytesSent) * 100
		} else {
			s.rate.pktLossRate = 0
		}

		s.rate.bytes = 0
		s.rate.bytesSent = 0
		s.rate.bytesRetrans = 0

		s.rate.last = now
	}
	s.refillRetrans(now)
	s.resendWanted(now)
	s.lock.Unlock()
}

// retransBurst is how many seconds of the retransmission rate the budget can hold: with the default 25 % overhead,
// a quarter of a second of input can be resent at once, so a short outage is still repaired right away.
const retransBurst = 1.0

// retransRate is how many bytes per second retransmissions may add, 0 when there is no limit: the overhead is not
// set (upstream behavior, used by tests) or the input rate is not measured yet (first second).
func (s *sender) retransRate() float64 {
	if s.overheadBW <= 0 || s.rate.estimatedInputBW <= 0 {
		return 0
	}
	return s.rate.estimatedInputBW * s.overheadBW / 100
}

func (s *sender) refillRetrans(now uint64) {
	if rate := s.retransRate(); rate > 0 && s.retransBudgetAt != 0 && now > s.retransBudgetAt {
		s.retransBudget = min(s.retransBudget+rate*float64(now-s.retransBudgetAt)/1_000_000, rate*retransBurst)
	}
	s.retransBudgetAt = now
}

func (s *sender) ACK(sequenceNumber circular.Number) {
	s.lock.Lock()
	defer s.lock.Unlock()

	removeList := make([]*list.Element, 0, s.lossList.Len())
	for e := s.lossList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)
		if p.Header().PacketSequenceNumber.Lt(sequenceNumber) {
			// Remove packet from buffer because it has been successfully transmitted
			removeList = append(removeList, e)
		} else {
			break
		}
	}

	// These packets are not needed anymore (ACK'd)
	for _, e := range removeList {
		p := e.Value.(packet.Packet)

		s.statistics.PktBuf--
		s.statistics.ByteBuf -= p.Len()

		s.lossList.Remove(e)
		delete(s.wanted, p.Header().PacketSequenceNumber.Val())

		// This packet has been ACK'd and we don't need it anymore
		p.Decommission()
	}

	s.pktSndPeriod = (s.avgPayloadSize + 16) * 1000000 / s.maxBW
}

func (s *sender) NAK(sequenceNumbers []circular.Number) {
	if len(sequenceNumbers) == 0 {
		return
	}

	s.lock.Lock()
	defer s.lock.Unlock()

	// Reordering on the path makes the receiver report the same packet several times before the first
	// retransmission can arrive. Answering every report multiplies the traffic (seen at 3-4x on a reordering
	// tunnel), so a packet is retransmitted at most once per RTT.
	now := s.now
	if now == 0 {
		now = 1 // RetransmitTime 0 means "never"
	}

	// Live mode has no congestion control, so upstream answered every NAK at any rate. When the bottleneck is
	// the path itself (a full queue in a tunnel, a CPU-bound encryption worker) retransmissions add to the load
	// that causes the loss, more gets lost and more is asked for again: a production headend sent 980 Mbit/s,
	// two thirds of it retransmissions, for 330 Mbit/s of channels. Like libsrt's LiveCC (SRTO_OHEADBW), the
	// retransmissions are held to overheadBW percent of the input rate; what does not fit waits in
	// wanted and leaves as the budget refills. The oldest goes first: it is the first whose time runs out.
	for e := s.lossList.Front(); e != nil; e = e.Next() {
		p := e.Value.(packet.Packet)

		for i := 0; i < len(sequenceNumbers); i += 2 {
			if p.Header().PacketSequenceNumber.Gte(sequenceNumbers[i]) && p.Header().PacketSequenceNumber.Lte(sequenceNumbers[i+1]) {
				if last := p.Header().RetransmitTime; last != 0 && s.rtt != 0 && now-last < s.rtt {
					s.statistics.PktRetransSuppressed++
					break
				}
				s.resend(p, now)
				break
			}
		}
	}
}

// resend sends a packet again, or leaves it waiting when the budget does not reach.
func (s *sender) resend(p packet.Packet, now uint64) {
	seq := p.Header().PacketSequenceNumber.Val()
	if s.retransRate() > 0 {
		if s.retransBudget < float64(p.Len()) {
			s.statistics.PktRetransCapped++
			if s.wanted == nil {
				s.wanted = map[uint32]struct{}{}
			}
			s.wanted[seq] = struct{}{}
			return
		}
		s.retransBudget -= float64(p.Len())
	}
	delete(s.wanted, seq)
	p.Header().RetransmitTime = now

	s.statistics.PktRetrans++
	s.statistics.Pkt++
	s.statistics.PktLoss++

	s.statistics.ByteRetrans += p.Len()
	s.statistics.Byte += p.Len()
	s.statistics.ByteLoss += p.Len()

	//  5.1.2. SRT's Default LiveCC Algorithm
	s.avgPayloadSize = 0.875*s.avgPayloadSize + 0.125*float64(p.Len())

	s.rate.bytesSent += p.Len()
	s.rate.bytesRetrans += p.Len()

	p.Header().RetransmittedPacketFlag = true
	s.deliver(p)
}

// resendWanted sends again what the budget did not reach for, without waiting to be asked once more: on a path with
// jitter the next report may take longer than what is left of the delay.
func (s *sender) resendWanted(now uint64) {
	for e := s.lossList.Front(); e != nil && len(s.wanted) > 0; e = e.Next() {
		p := e.Value.(packet.Packet)
		if _, ok := s.wanted[p.Header().PacketSequenceNumber.Val()]; !ok {
			continue
		}
		if s.retransRate() > 0 && s.retransBudget < float64(p.Len()) {
			return
		}
		s.resend(p, max(now, 1))
	}
}

func (s *sender) SetRTT(rtt uint64) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.rtt = rtt
}

func (s *sender) SetDropThreshold(threshold uint64) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.dropThreshold = threshold
}
