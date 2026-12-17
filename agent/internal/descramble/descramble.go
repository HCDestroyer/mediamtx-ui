// Package descramble removes the DVB-CSA scrambling of one program of a transport stream: it reads the CA
// descriptors of the PMT, sends every new ECM to a card server and uses the control words that come back.
package descramble

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"nodo/agent/internal/csa"
	"nodo/agent/internal/media"
	"nodo/agent/internal/softcam"
	"nodo/agent/internal/ts"
)

// Requester answers an ECM with control words. softcam.Holder and softcam.Pool satisfy it.
type Requester interface {
	Request(ctx context.Context, r softcam.Request) (softcam.CW, error)
	Supports(caid uint16) bool
}

// Stats counts what the descrambler did.
type Stats = media.DescrambleStats

// Factory makes the descramblers of the services that ask for one; it is the media.DescramblerFactory of the agent.
type Factory struct {
	Req Requester
}

// NewDescrambler descrambles program pnr with control words from Req. A service that picked a card server (cam) only
// asks that one, when Req can narrow its servers down.
func (f Factory) NewDescrambler(pnr uint16, cam string) media.Descrambler {
	req := f.Req
	if only, ok := req.(interface {
		Only(id string) softcam.Selection
	}); ok && cam != "" {
		req = only.Only(cam)
	}
	return New(pnr, req)
}

const ecmTimeout = 3500 * time.Millisecond

type ecmState struct {
	asm     ts.Assembler
	last    []byte
	busy    bool
	queued  []byte
	failing bool
}

// Descrambler follows the PAT and PMT of one program by itself and is fed every packet of its input.
type Descrambler struct {
	req     Requester
	program uint16

	pat     ts.Assembler
	pmtPID  uint16
	pmtAsm  ts.Assembler
	version int

	mu      sync.Mutex // guards ecm and the fields below, which the ECM goroutines also touch
	ecm     map[uint16]*ecmState
	caid    uint16
	prov    uint32
	service uint16

	even, odd            atomic.Pointer[csa.Key]
	bEven, bOdd          batch
	dropMask             []bool
	descrambled, dropped atomic.Uint64
	st                   Stats
	stMu                 sync.Mutex
	ctx                  context.Context
	cancel               context.CancelFunc
}

// New creates a descrambler for a program number (0 follows the first program of the PAT).
func New(program uint16, req Requester) *Descrambler {
	ctx, cancel := context.WithCancel(context.Background())
	return &Descrambler{req: req, program: program, version: -1, ecm: map[uint16]*ecmState{}, ctx: ctx, cancel: cancel}
}

// Close stops pending ECM requests.
func (d *Descrambler) Close() { d.cancel() }

// Stats returns a copy of the counters.
func (d *Descrambler) Stats() Stats {
	d.stMu.Lock()
	st := d.st
	d.stMu.Unlock()
	st.Descrambled, st.Dropped = d.descrambled.Load(), d.dropped.Load()
	return st
}

func (d *Descrambler) update(f func(*Stats)) {
	d.stMu.Lock()
	f(&d.st)
	d.stMu.Unlock()
}

// action says what to do with a packet once the control logic has looked at it.
type action int

const (
	keep    action = iota // forward as is
	drop                  // scrambled and no key yet
	decrypt               // scrambled with a key: decrypt the payload, then forward
)

// classify follows PSI and ECMs and decides what happens to the packet. For decrypt it also returns the key.
func (d *Descrambler) classify(p []byte) (action, *csa.Key) {
	pid := ts.PID(p)
	switch {
	case pid == ts.PIDPAT:
		d.onPAT(p)
		return keep, nil
	case d.pmtPID != 0 && pid == d.pmtPID:
		d.onPMT(p)
		return keep, nil
	}
	d.mu.Lock()
	st, isECM := d.ecm[pid]
	d.mu.Unlock()
	if isECM {
		d.onECM(pid, st, p)
		return keep, nil
	}
	sc := p[3] >> 6
	if sc < 2 {
		return keep, nil
	}
	key := d.even.Load()
	if sc == 3 {
		key = d.odd.Load()
	}
	if key == nil {
		d.dropped.Add(1)
		return drop, nil
	}
	return decrypt, key
}

// Process handles one packet in place. It returns false when the packet must not be forwarded (scrambled and no key
// yet, or an ECM the stream does not need downstream).
func (d *Descrambler) Process(p []byte) bool {
	act, key := d.classify(p)
	switch act {
	case drop:
		return false
	case decrypt:
		if off := ts.PayloadOffset(p); off > 0 {
			key.Decrypt(p[off:])
		}
		p[3] &= 0x3f
		d.descrambled.Add(1)
	}
	return true
}

// batch collects payloads that share one key, to be decrypted together by the bitsliced cipher.
type batch struct {
	key *csa.Key
	pkt [][]byte
}

func (d *Descrambler) flushBatch(b *batch) {
	if len(b.pkt) > 0 {
		b.key.DecryptBatch(b.pkt)
		b.pkt = b.pkt[:0]
	}
}

// ProcessChunk handles a whole run of packets in place and returns the packets to forward, compacted at the start
// of data. Scrambled packets with a full 184-byte payload are decrypted 64 at a time, which is several times
// faster than one by one.
func (d *Descrambler) ProcessChunk(data []byte) []byte {
	n := len(data) / ts.PacketSize
	if n == 0 {
		return data[:0]
	}
	if cap(d.dropMask) < n {
		d.dropMask = make([]bool, n)
	}
	mask := d.dropMask[:n]
	dropped := false
	for i := 0; i < n; i++ {
		p := data[i*ts.PacketSize : (i+1)*ts.PacketSize]
		act, key := d.classify(p)
		mask[i] = act == drop
		if act == drop {
			dropped = true
			continue
		}
		if act != decrypt {
			continue
		}
		d.descrambled.Add(1)
		off := ts.PayloadOffset(p)
		isOdd := p[3]>>6 == 3
		p[3] &= 0x3f
		switch {
		case off < 0 || off >= ts.PacketSize:
		case ts.PacketSize-off == csa.BatchPayload:
			b := &d.bEven
			if isOdd {
				b = &d.bOdd
			}
			if b.key != key {
				d.flushBatch(b)
				b.key = key
			}
			b.pkt = append(b.pkt, p[off:])
			if len(b.pkt) == csa.BatchSize {
				d.flushBatch(b)
			}
		default:
			key.Decrypt(p[off:])
		}
	}
	d.flushBatch(&d.bEven)
	d.flushBatch(&d.bOdd)
	if !dropped {
		return data[:n*ts.PacketSize]
	}
	w := 0
	for i := 0; i < n; i++ {
		if mask[i] {
			continue
		}
		if w != i {
			copy(data[w*ts.PacketSize:], data[i*ts.PacketSize:(i+1)*ts.PacketSize])
		}
		w++
	}
	return data[:w*ts.PacketSize]
}

func (d *Descrambler) onPAT(p []byte) {
	for _, sec := range d.pat.Push(p) {
		pat, err := ts.ParsePAT(sec)
		if err != nil {
			continue
		}
		program := d.program
		if program == 0 {
			for n := range pat.Programs {
				if program == 0 || n < program {
					program = n
				}
			}
		}
		if pid, ok := pat.Programs[program]; ok && pid != d.pmtPID {
			d.pmtPID, d.service, d.version = pid, program, -1
			d.pmtAsm = ts.Assembler{}
		}
	}
}

func (d *Descrambler) onPMT(p []byte) {
	for _, sec := range d.pmtAsm.Push(p) {
		pmt, err := ts.ParsePMT(sec)
		if err != nil || pmt.Program != d.service || int(pmt.Version) == d.version {
			continue
		}
		d.version = int(pmt.Version)
		d.choose(pmt)
	}
}

// choose picks the ECM stream to follow: program level descriptors first, then the first elementary stream with one.
func (d *Descrambler) choose(pmt *ts.PMT) {
	var found []CA
	found = append(found, ParseCA(pmt.ProgramInfo)...)
	for _, es := range pmt.Streams {
		found = append(found, ParseCA(es.Descriptors)...)
	}
	d.update(func(s *Stats) { s.Scrambled = len(found) > 0 })
	var pick *CA
	for i := range found {
		if d.req != nil && d.req.Supports(found[i].CAID) {
			pick = &found[i]
			break
		}
	}
	if pick == nil && len(found) > 0 {
		pick = &found[0]
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ecm = map[uint16]*ecmState{}
	if pick == nil {
		d.caid = 0
		d.update(func(s *Stats) { s.CAID = 0 })
		return
	}
	d.caid, d.prov = pick.CAID, pick.Provider
	d.ecm[pick.PID] = &ecmState{}
	d.update(func(s *Stats) { s.CAID = pick.CAID })
}

func (d *Descrambler) onECM(pid uint16, st *ecmState, p []byte) {
	for _, sec := range st.asm.Push(p) {
		if len(sec) < 8 || (sec[0] != 0x80 && sec[0] != 0x81) {
			continue
		}
		d.mu.Lock()
		if string(sec) == string(st.last) {
			d.mu.Unlock()
			continue
		}
		st.last = append(st.last[:0], sec...)
		if st.busy {
			st.queued = append([]byte(nil), sec...)
			d.mu.Unlock()
			continue
		}
		st.busy = true
		caid, prov, sid := d.caid, d.prov, d.service
		d.mu.Unlock()
		go d.ask(st, softcam.Request{SID: sid, CAID: caid, Prov: ProviderFor(caid, prov, sec), Section: append([]byte(nil), sec...)})
	}
}

func (d *Descrambler) ask(st *ecmState, r softcam.Request) {
	for {
		d.update(func(s *Stats) { s.ECMs++ })
		ctx, cancel := context.WithTimeout(d.ctx, ecmTimeout)
		cw, err := d.req.Request(ctx, r)
		cancel()
		if err != nil {
			d.update(func(s *Stats) { s.ECMFailed++; s.LastError = err.Error() })
		} else {
			d.apply(r.Section[0], cw)
		}
		d.mu.Lock()
		if d.ctx.Err() != nil || st.queued == nil {
			st.busy = false
			d.mu.Unlock()
			return
		}
		r.Section, st.queued = st.queued, nil
		d.mu.Unlock()
	}
}

// apply installs the control words of an answer. An even ECM (0x80) carries the even word, an odd one the odd word; the
// other half is used too when it looks like a valid control word (the four checksum bytes add up).
func (d *Descrambler) apply(table byte, cw softcam.CW) {
	var even, odd [8]byte
	copy(even[:], cw[:8])
	copy(odd[:], cw[8:])
	setEven, setOdd := table == 0x80, table == 0x81
	if validCW(even) && !isZero(even) {
		setEven = setEven || table == 0x81
	}
	if validCW(odd) && !isZero(odd) {
		setOdd = setOdd || table == 0x80
	}
	if setEven && !isZero(even) {
		d.even.Store(csa.NewKey(even))
	}
	if setOdd && !isZero(odd) {
		d.odd.Store(csa.NewKey(odd))
	}
	d.update(func(s *Stats) { s.LastKeyAt = time.Now(); s.LastError = "" })
}

func isZero(cw [8]byte) bool {
	for _, b := range cw {
		if b != 0 {
			return false
		}
	}
	return true
}

// validCW checks the checksum bytes of a control word (bytes 3 and 7 are sums of the three before them).
func validCW(cw [8]byte) bool {
	return cw[3] == cw[0]+cw[1]+cw[2] && cw[7] == cw[4]+cw[5]+cw[6]
}
