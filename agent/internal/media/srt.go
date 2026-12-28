package media

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/datarhei/gosrt"
	"github.com/datarhei/gosrt/circular"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/bond"
	"nodo/agent/internal/ts"
)

// Native SRT (no FFmpeg): srt://host:port#mode=caller&latency=200&passphrase=...&streamid=...
//
// Options (after #; FFmpeg-style ?query options are read too, # wins):
//
//	mode        caller (connect to host:port) or listener (wait for peers). Default: listener when the host is
//	            empty, "@" or 0.0.0.0, caller otherwise.
//	latency     milliseconds the receiver waits for retransmissions (default 120; use ~4x the round-trip time)
//	oheadbw     how much what is sent again may add, in percent of the stream (default 25)
//	passphrase  10-79 characters; turns on AES encryption
//	pbkeylen    16, 24 or 32 (default 16)
//	streamid    sent by a caller; a listener input only accepts peers that present the same one
//	timeout     connection timeout in milliseconds (default 3000)
//	engine      ffmpeg keeps the old FFmpeg-based path for this address
const srtPayload = 7 * ts.PacketSize // 1316: what fits one SRT packet at the default MTU

type srtSettings struct {
	listen   bool
	host     string // address to listen on, or to call
	cfg      srt.Config
	streamID string
	pass     string
}

func parseSRT(a addr.Address) (srtSettings, error) {
	var s srtSettings
	body := a.Rest
	opts := map[string]string{}
	if b, q, ok := strings.Cut(body, "?"); ok {
		body = b
		vals, err := url.ParseQuery(q)
		if err != nil {
			return s, fmt.Errorf("invalid SRT options: %v", err)
		}
		for k := range vals {
			opts[k] = vals.Get(k)
		}
	}
	for k, v := range a.Options {
		opts[k] = v
	}
	body = strings.TrimPrefix(body, "@")
	host, port, err := net.SplitHostPort(body)
	if err != nil {
		return s, fmt.Errorf("SRT address must be host:port, got %q", a.Rest)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return s, fmt.Errorf("invalid SRT port %q", port)
	}
	s.host = net.JoinHostPort(host, port)
	switch opts["mode"] {
	case "", "auto":
		s.listen = host == "" || host == "0.0.0.0" || host == "::"
	case "listener":
		s.listen = true
	case "caller":
		s.listen = false
	default:
		return s, fmt.Errorf("mode must be caller or listener, got %q", opts["mode"])
	}
	num := func(key string, def, lo, hi int) (int, error) {
		v, ok := opts[key]
		if !ok || v == "" {
			return def, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%s must be a number between %d and %d", key, lo, hi)
		}
		return n, nil
	}
	latency, err := num("latency", 120, 20, 30000)
	if err != nil {
		return s, err
	}
	timeout, err := num("timeout", 3000, 500, 60000)
	if err != nil {
		return s, err
	}
	overhead, err := num("oheadbw", 25, 10, 100)
	if err != nil {
		return s, err
	}
	keylen, err := num("pbkeylen", 16, 16, 32)
	if err != nil {
		return s, err
	}
	if keylen != 16 && keylen != 24 && keylen != 32 {
		return s, fmt.Errorf("pbkeylen must be 16, 24 or 32")
	}
	s.pass = opts["passphrase"]
	if s.pass != "" && (len(s.pass) < 10 || len(s.pass) > 79) {
		return s, fmt.Errorf("the SRT passphrase must have 10 to 79 characters")
	}
	s.streamID = opts["streamid"]
	c := srt.DefaultConfig()
	c.Latency = time.Duration(latency) * time.Millisecond
	c.ConnectionTimeout = time.Duration(timeout) * time.Millisecond
	c.PayloadSize = srtPayload
	c.PBKeylen = keylen
	c.OverheadBW = int64(overhead)
	c.StreamId = s.streamID
	c.Passphrase = s.pass
	c.PeerIdleTimeout = 6 * time.Second // a dead peer is noticed in seconds, then the retry logic takes over
	c.ReceiverBufferSize = 16 << 20     // headroom for bursts at several hundred Mbit/s
	c.SendBufferSize = 16 << 20
	c.FC = 51200
	s.cfg = c
	return s, nil
}

// accept applies the access rules to an incoming request: encryption must match and, when the
// listener has a stream id, the peer must present it.
func (s srtSettings) accept(req srt.ConnRequest, needID bool, peers *peerSet) (srt.Conn, error) {
	if needID && s.streamID != "" && req.StreamId() != s.streamID {
		req.Reject(srt.REJ_PEER)
		peers.reject(req.RemoteAddr(), "streamid")
		return nil, fmt.Errorf("stream id mismatch from %s", req.RemoteAddr())
	}
	switch {
	case s.pass != "" && !req.IsEncrypted():
		req.Reject(srt.REJ_UNSECURE)
		peers.reject(req.RemoteAddr(), "unencrypted")
		return nil, fmt.Errorf("unencrypted peer %s refused", req.RemoteAddr())
	case s.pass == "" && req.IsEncrypted():
		req.Reject(srt.REJ_UNSECURE)
		peers.reject(req.RemoteAddr(), "no-passphrase")
		return nil, fmt.Errorf("encrypted peer %s refused: no passphrase configured", req.RemoteAddr())
	case s.pass != "":
		if err := req.SetPassphrase(s.pass); err != nil {
			req.Reject(srt.REJ_BADSECRET)
			peers.reject(req.RemoteAddr(), "bad-passphrase")
			return nil, fmt.Errorf("wrong passphrase from %s", req.RemoteAddr())
		}
	}
	return req.Accept()
}

// ---- input ----

type srtInput struct {
	s     srtSettings
	peers peerSet
}

func newSRTInput(a addr.Address) (Input, error) {
	s, err := parseSRT(a)
	if err != nil {
		return nil, err
	}
	return &srtInput{s: s}, nil
}

func (in *srtInput) Run(ctx context.Context, emit func([]byte)) error {
	if in.s.listen {
		return in.serve(ctx, emit, nil)
	}
	conn, err := srt.Dial("srt", in.s.host, in.s.cfg)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	return readSRT(ctx, conn, emit, &in.peers)
}

// serve waits for a sender. One sender at a time: a second one is refused until the first leaves.
// ready, when there is one, is told the address once it listens.
func (in *srtInput) serve(ctx context.Context, emit func([]byte), ready func(net.Addr) error) error {
	ln, err := srt.Listen("srt", in.s.host, in.s.cfg)
	if err != nil {
		return err
	}
	defer ln.Close()
	defer context.AfterFunc(ctx, ln.Close)()
	if ready != nil {
		if err := ready(ln.Addr()); err != nil {
			return err
		}
	}

	var busy atomic.Bool
	done := make(chan error, 1)
	for {
		req, err := ln.Accept2()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if busy.Load() {
			req.Reject(srt.REJ_RESOURCE)
			in.peers.reject(req.RemoteAddr(), "busy")
			continue
		}
		conn, err := in.s.accept(req, true, &in.peers)
		if err != nil {
			continue
		}
		busy.Store(true)
		go func() {
			err := readSRT(ctx, conn, emit, &in.peers)
			busy.Store(false)
			if err != nil {
				select {
				case done <- err:
				default:
				}
			}
		}()
		// Returning when the sender leaves hands control to the service's retry logic, which reports the
		// loss of the input; the listener is reopened right after.
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			return err
		}
	}
}

func readSRT(ctx context.Context, conn srt.Conn, emit func([]byte), peers *peerSet) error {
	peers.add(conn)
	defer peers.remove(conn)
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	var align Aligner
	var last circular.Number
	have, per := false, 7
	for {
		p, err := conn.ReadPacket()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("SRT: %w", err)
		}
		// Packets that never arrived in time are skipped by SRT without a word: their sequence numbers are missing
		// here. Filling the hole with as many null packets keeps the stream's size between its PCRs right, so a
		// modulator that restamps the clock from those bytes (and every program it multiplexes with this one) is
		// not thrown off.
		seq, data := p.Header().PacketSequenceNumber, p.Data()
		if have {
			if lost := lostPackets(last, seq, per); lost > 0 && align.Pending() == 0 {
				emitNulls(lost, emit)
				peers.filled.Add(uint64(lost))
			}
		}
		last, have = seq, true
		if n := len(data); n >= ts.PacketSize && n%ts.PacketSize == 0 {
			per = n / ts.PacketSize
		}
		align.Write(data, emit)
		p.Decommission()
	}
}

// maxFill bounds the null packets put in for one hole: a longer outage is a gap, not a hole to fill.
const maxFill = 7 * 64

// lostPackets is how many TS packets were lost between two SRT packets delivered one after the other (sequence
// numbers last and next), with per TS packets in each SRT packet.
func lostPackets(last, next circular.Number, per int) int {
	if !next.Gt(last) || per <= 0 {
		return 0
	}
	missing := next.Distance(last) - 1
	return int(min(missing, uint32(maxFill/per))) * per
}

var nullChunk = func() []byte {
	b := make([]byte, 0, maxFill*ts.PacketSize)
	for range maxFill {
		b = append(b, ts.NullPacket()...)
	}
	return b
}()

// emitNulls sends n null packets.
func emitNulls(n int, emit func([]byte)) {
	emit(nullChunk[:min(n, maxFill)*ts.PacketSize])
}

// ---- output ----

type srtOutput struct {
	s     srtSettings
	peers peerSet
	// delay > 0 smooths the stream before it reaches SRT (see pump); 0 sends batches as they arrive.
	delay time.Duration
}

func newSRTOutput(a addr.Address) (Output, error) {
	s, err := parseSRT(a)
	if err != nil {
		return nil, err
	}
	var delay time.Duration
	if _, off := a.Options["no_sync"]; !off {
		ms, err := a.Int("delay", 400)
		if err != nil {
			return nil, err
		}
		if ms < 50 || ms > 5000 {
			return nil, fmt.Errorf("delay must be 50-5000 ms")
		}
		delay = time.Duration(ms) * time.Millisecond
	}
	return &srtOutput{s: s, delay: delay}, nil
}

// pump hands every batch of in to sink until in closes, ctx ends or sink fails. With delay > 0 the stream is put on
// its own clock first: a bursty source (an HLS download, a TCP relay) would otherwise leave as bursts at line rate,
// which a receiver with a small socket buffer drops. It runs in the caller's goroutine and sink is called
// synchronously, so the batch it gets is only valid during the call.
func pump(ctx context.Context, in <-chan []byte, delay time.Duration, sink func([]byte) error) error {
	if delay <= 0 {
		for {
			select {
			case <-ctx.Done():
				return nil
			case batch, ok := <-in:
				if !ok {
					return nil
				}
				if err := sink(batch); err != nil {
					return err
				}
			}
		}
	}
	pz := newPacer(delay)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	var due []byte
	lastSent := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case batch, ok := <-in:
			if !ok {
				return nil
			}
			pz.push(batch, time.Now())
		case now := <-tick.C:
			due = pz.pop(due, now)
			if n := len(due) / srtPayload * srtPayload; n > 0 {
				if err := sink(due[:n]); err != nil {
					return err
				}
				due = append(due[:0], due[n:]...)
				lastSent = now
			}
			if len(due) > 0 && now.Sub(lastSent) > 10*time.Millisecond { // a partial packet does not wait long
				if err := sink(due); err != nil {
					return err
				}
				due, lastSent = due[:0], now
			}
		}
	}
}

// pacedBatches is pump with delay on a goroutine of its own, its output on a channel (tests).
func pacedBatches(ctx context.Context, in <-chan []byte, delay time.Duration) <-chan []byte {
	out := make(chan []byte, 64)
	go func() {
		defer close(out)
		_ = pump(ctx, in, delay, func(b []byte) error {
			select {
			case out <- append([]byte(nil), b...):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	return out
}

// Run sends the stream. The pacing, the fan-out to the receivers and the hand-off to SRT all run in this one
// goroutine (srt.Conn.Write only queues the packets in the connection's send buffer).
func (o *srtOutput) Run(ctx context.Context, in <-chan []byte) error {
	if o.s.listen {
		return o.serve(ctx, in)
	}
	conn, err := srt.Dial("srt", o.s.host, o.s.cfg)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	o.peers.add(conn)
	defer o.peers.remove(conn)
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	err = pump(ctx, in, o.delay, func(b []byte) error { return writeSRT(conn, b) })
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("SRT: %w", err)
	}
	return nil
}

func writeSRT(conn srt.Conn, batch []byte) error {
	for len(batch) > 0 {
		n := min(len(batch), srtPayload)
		if _, err := conn.Write(batch[:n]); err != nil {
			return err
		}
		batch = batch[n:]
	}
	return nil
}

// serve lets any number of receivers connect and sends each its own copy. Each batch is written to every receiver
// right here: srt.Conn.Write only hands the packets to that connection's send buffer (it never waits for the
// network), so a receiver that cannot keep up loses packets in its own buffer instead of slowing the others down.
// Before, every receiver had a queue and a goroutine, one more wake-up per batch and receiver.
func (o *srtOutput) serve(ctx context.Context, in <-chan []byte) error {
	ln, err := srt.Listen("srt", o.s.host, o.s.cfg)
	if err != nil {
		return err
	}
	defer ln.Close()
	defer context.AfterFunc(ctx, ln.Close)()

	var (
		mu    sync.Mutex
		peers = map[srt.Conn]struct{}{}
	)
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			conn, err := o.s.accept(req, true, &o.peers)
			if err != nil {
				continue
			}
			o.peers.add(conn)
			mu.Lock()
			if ctx.Err() != nil {
				mu.Unlock()
				o.peers.remove(conn)
				conn.Close()
				return
			}
			peers[conn] = struct{}{}
			mu.Unlock()
		}
	}()
	drop := func(conn srt.Conn) { // with mu held
		delete(peers, conn)
		o.peers.remove(conn)
		conn.Close()
	}
	defer func() {
		mu.Lock()
		for conn := range peers {
			drop(conn)
		}
		mu.Unlock()
	}()

	return pump(ctx, in, o.delay, func(batch []byte) error {
		mu.Lock()
		for conn := range peers {
			if err := writeSRT(conn, batch); err != nil {
				drop(conn) // closed by the receiver, or broken
			}
		}
		mu.Unlock()
		return nil
	})
}

// ---- link statistics ----

// LinkStats is the health of a network link (today: SRT), summed over its connected peers.
type LinkStats struct {
	Peers      int     `json:"peers"`
	RTTMs      float64 `json:"rttMs"`
	Mbps       float64 `json:"mbps"`
	CapacityMb float64 `json:"capacityMbps,omitempty"`
	// Lost, Retransmitted and Dropped are totals since the connection began. LossPct is the share of resent
	// packets over the last 60 seconds (the total only in the connection's first second): a total kept a link
	// flagged long after a bad spell, one hour of storm left a connection at 61 % while it was losing nothing.
	// Dropped counts only packets that never arrived in time; copies of packets that did arrive do not count.
	Lost          uint64 `json:"lost"`
	Retransmitted uint64 `json:"retransmitted"`
	Dropped       uint64 `json:"dropped"`
	// Filled is how many null packets took the place of dropped packets, so the stream keeps its timing.
	Filled  uint64  `json:"filled,omitempty"`
	LossPct float64 `json:"lossPct"`
	// Win10 and Win60 are the health over the last 10 and 60 seconds (sampled once a second); unlike the
	// totals above they show what the link does now. LatencyMs is the lowest negotiated delivery delay.
	Win10     *Window `json:"win10,omitempty"`
	Win60     *Window `json:"win60,omitempty"`
	LatencyMs uint64  `json:"latencyMs,omitempty"`
	// Findings is the diagnosis of every peer, one entry per code (the worst severity wins).
	Findings []Finding `json:"findings,omitempty"`
	// Conns lists each live connection (remote address, age, rate, loss). The SRT streamid is never included.
	Conns []PeerInfo `json:"conns,omitempty"`
	// Rejected lists recent refused connection attempts (address without port, reason, count).
	Rejected []Rejection `json:"rejected,omitempty"`
}

// Rejection summarizes the refused attempts of one address for one reason.
type Rejection struct {
	Host   string `json:"host"`
	Reason string `json:"reason"` // streamid, unencrypted, no-passphrase, bad-passphrase or busy
	Count  uint64 `json:"count"`
	Last   int64  `json:"last"` // unix seconds
}

const (
	maxRejections = 32
	rejectionTTL  = time.Hour
)

// PeerInfo describes one live SRT connection.
type PeerInfo struct {
	Remote  string  `json:"remote"`
	Since   int64   `json:"since"` // unix seconds
	Mbps    float64 `json:"mbps"`
	RTTMs   float64 `json:"rttMs"`
	LossPct float64 `json:"lossPct"` // last 60 seconds, like LinkStats.LossPct

	// Recent view of this peer (see srtstats.go). LatencyMs is the negotiated delivery delay, BufferMs the
	// span of data waiting in the buffer and Flight the packets sent and not yet acknowledged.
	Win10        *Window     `json:"win10,omitempty"`
	Win60        *Window     `json:"win60,omitempty"`
	LatencyMs    uint64      `json:"latencyMs,omitempty"`
	BufferMs     uint64      `json:"bufferMs,omitempty"`
	Flight       uint64      `json:"flight,omitempty"`
	CapacityMbps float64     `json:"capacityMbps,omitempty"`
	RTTJitterMs  float64     `json:"rttJitterMs,omitempty"`
	History      []HistPoint `json:"history,omitempty"` // 5-second buckets, oldest first, at most 60
	Findings     []Finding   `json:"findings,omitempty"`
	// Links are the network links a bonded stream comes in by, the busiest first.
	Links []bond.Link `json:"links,omitempty"`
}

// LinkReporter is implemented by inputs and outputs that can describe their link.
type LinkReporter interface {
	LinkStats() *LinkStats
}
