package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluenviron/gortmplib"
	"github.com/bluenviron/gortmplib/pkg/codecs"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	tscodecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"

	"nodo/agent/internal/addr"
)

// rtmp://:port/app/key: an RTMP publisher (a phone app, OBS) sends here, and only the one that knows the key. Several
// inputs may share a port, each with its key. With a host it is an address to read from, through FFmpeg.
func rtmpWaits(a addr.Address) bool {
	host, _, _ := strings.Cut(a.Rest, "/")
	h, _, err := net.SplitHostPort(host)
	return err == nil && (h == "" || h == "@" || h == "0.0.0.0" || a.Options["mode"] == "listener")
}

const (
	rtmpQuiet    = 10 * time.Second // without data the publisher has gone
	rtmpBegin    = 10 * time.Second // to say who it is
	rtmpMaxConns = 32               // of a port, those saying who they are included
)

type rtmpInput struct {
	at, path string
	peers    peerSet // only its refused attempts
	busy     atomic.Bool
	turn     chan *rtmpSession

	mu  sync.Mutex
	now *rtmpSession // the publisher
}

type rtmpSession struct {
	conn  net.Conn
	sc    *gortmplib.ServerConn
	since time.Time

	mu   sync.Mutex
	past [5]uint64 // bytes at each of the last seconds
	n    int
}

func newRTMPInput(a addr.Address) (Input, error) {
	at, path, _ := strings.Cut(a.Rest, "/")
	path = strings.Trim(path, "/")
	if app, key, ok := strings.Cut(path, "/"); !ok || app == "" || len(key) < 6 {
		return nil, fmt.Errorf("an RTMP input that waits needs an application and a key of 6 characters or more, as in rtmp://:1945/live/key")
	}
	return &rtmpInput{at: strings.TrimPrefix(at, "@"), path: path, turn: make(chan *rtmpSession)}, nil
}

// rtmpPort is a port and the inputs that wait behind it, each by its application and key.
type rtmpPort struct {
	ln    net.Listener
	in    map[string]*rtmpInput
	conns atomic.Int32
}

var rtmpPorts = struct {
	sync.Mutex
	m map[string]*rtmpPort
}{m: map[string]*rtmpPort{}}

func (in *rtmpInput) enter() error {
	rtmpPorts.Lock()
	defer rtmpPorts.Unlock()
	p := rtmpPorts.m[in.at]
	if p == nil {
		ln, err := net.Listen("tcp", in.at)
		if err != nil {
			return err
		}
		p = &rtmpPort{ln: ln, in: map[string]*rtmpInput{}}
		rtmpPorts.m[in.at] = p
		go p.run()
	}
	if p.in[in.path] != nil {
		return fmt.Errorf("another channel already receives with that RTMP key")
	}
	p.in[in.path] = in
	return nil
}

func (in *rtmpInput) leave() {
	rtmpPorts.Lock()
	defer rtmpPorts.Unlock()
	if p := rtmpPorts.m[in.at]; p != nil && p.in[in.path] == in {
		if delete(p.in, in.path); len(p.in) == 0 {
			p.ln.Close()
			delete(rtmpPorts.m, in.at)
		}
	}
}

func (p *rtmpPort) run() {
	for {
		c, err := p.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if p.conns.Load() >= rtmpMaxConns {
			c.Close()
			continue
		}
		p.conns.Add(1)
		go func() {
			defer p.conns.Add(-1)
			defer c.Close()
			p.greet(c)
		}()
	}
}

// greet hears what a publisher asks for and, when it knows a key, stays until its stream ends.
func (p *rtmpPort) greet(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(rtmpBegin))
	sc := &gortmplib.ServerConn{RW: c}
	if sc.Initialize() != nil || sc.AcceptConn() != nil {
		return
	}
	if !sc.Publish || sc.URL == nil {
		_ = sc.RejectAction()
		return
	}
	path := strings.Trim(sc.URL.Path, "/")
	rtmpPorts.Lock()
	in := p.in[path]
	var all []*rtmpInput
	for _, x := range p.in {
		all = append(all, x)
	}
	rtmpPorts.Unlock()
	if in == nil {
		for _, x := range all { // whose it was meant to be nobody knows
			x.peers.reject(c.RemoteAddr(), "streamid")
		}
		_ = sc.RejectAction()
		return
	}
	if !in.busy.CompareAndSwap(false, true) {
		in.peers.reject(c.RemoteAddr(), "busy")
		_ = sc.RejectAction()
		return
	}
	defer in.busy.Store(false)
	if sc.AcceptAction() != nil {
		return
	}
	done := make(chan struct{})
	s := &rtmpSession{conn: closeTells{c, sync.OnceFunc(func() { close(done) })}, sc: sc, since: time.Now()}
	select {
	case in.turn <- s:
		<-done
	case <-time.After(2 * time.Second): // the input is stopping
	}
}

type closeTells struct {
	net.Conn
	tell func()
}

func (c closeTells) Close() error {
	c.tell()
	return c.Conn.Close()
}

// Run waits for the publisher and gives its stream as MPEG-TS. It returns when the publisher leaves.
func (in *rtmpInput) Run(ctx context.Context, emit func([]byte)) error {
	if err := in.enter(); err != nil {
		return err
	}
	defer in.leave()
	var s *rtmpSession
	select {
	case <-ctx.Done():
		return nil
	case s = <-in.turn:
	}
	defer s.conn.Close()
	defer context.AfterFunc(ctx, func() { s.conn.Close() })()
	in.set(s)
	defer in.set(nil)
	err := s.read(ctx, emit)
	if ctx.Err() != nil {
		return nil
	}
	var gone net.Error
	if errors.As(err, &gone) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF // however it left, it left
	}
	return fmt.Errorf("RTMP: %w", err)
}

func (in *rtmpInput) set(s *rtmpSession) {
	in.mu.Lock()
	in.now = s
	in.mu.Unlock()
}

func (s *rtmpSession) read(ctx context.Context, emit func([]byte)) error {
	r := &gortmplib.Reader{Conn: s.sc}
	if err := r.Initialize(); err != nil {
		return err
	}
	var out bytes.Buffer
	w := &mpegts.Writer{W: &out}
	video, sound := false, false
	for _, t := range r.Tracks() {
		if !carried(t.Codec) || t.Codec.IsVideo() && video || !t.Codec.IsVideo() && sound {
			continue // one picture and one sound: what a channel is made of
		}
		video, sound = video || t.Codec.IsVideo(), sound || !t.Codec.IsVideo()
		w.Tracks = append(w.Tracks, rtmpTrack(r, t, w))
	}
	if len(w.Tracks) == 0 {
		return fmt.Errorf("it brings nothing that a channel can carry (H.264 or H.265, and AAC or MP3)")
	}
	if err := w.Initialize(); err != nil {
		return err
	}
	go s.count(ctx)
	for {
		_ = s.conn.SetDeadline(time.Now().Add(rtmpQuiet))
		if err := r.Read(); err != nil {
			return err
		}
		if out.Len() > 0 {
			emit(bytes.Clone(out.Bytes()))
			out.Reset()
		}
	}
}

func carried(c codecs.Codec) bool {
	switch c.(type) {
	case *codecs.H264, *codecs.H265, *codecs.MPEG4Audio, *codecs.MPEG1Audio, *codecs.AC3:
		return true
	}
	return false
}

// rtmpStart puts the times above zero: the clock of the stream (PCR) goes ahead of its pictures.
const rtmpStart = time.Second

func ticks(d time.Duration) int64 { return int64((d + rtmpStart) * 9 / 100000) } // 90 kHz

// rtmpTrack passes a track on to w. The write errors cannot happen: w writes to memory.
func rtmpTrack(r *gortmplib.Reader, t *gortmplib.Track, w *mpegts.Writer) *mpegts.Track {
	out := &mpegts.Track{}
	switch c := t.Codec.(type) {
	case *codecs.H264:
		out.Codec = &tscodecs.H264{}
		r.OnDataH264(t, func(pts, dts time.Duration, au [][]byte) {
			// RTMP gives the parameters of the picture once, at the start; here every key frame carries them.
			if h264.IsRandomAccess(au) && !slices.ContainsFunc(au, func(n []byte) bool { return len(n) > 0 && n[0]&0x1F == byte(h264.NALUTypeSPS) }) {
				au = append([][]byte{c.SPS, c.PPS}, au...)
			}
			if len(au) > 0 {
				_ = w.WriteH264(out, ticks(pts), ticks(dts), au)
			}
		})
	case *codecs.H265:
		out.Codec = &tscodecs.H265{}
		r.OnDataH265(t, func(pts, dts time.Duration, au [][]byte) {
			if h265.IsRandomAccess(au) && !slices.ContainsFunc(au, func(n []byte) bool { return len(n) > 0 && n[0]>>1&0x3F == byte(h265.NALUType_SPS_NUT) }) {
				au = append([][]byte{c.VPS, c.SPS, c.PPS}, au...)
			}
			if len(au) > 0 {
				_ = w.WriteH265(out, ticks(pts), ticks(dts), au)
			}
		})
	case *codecs.MPEG4Audio:
		out.Codec = &tscodecs.MPEG4Audio{Config: *c.Config}
		r.OnDataMPEG4Audio(t, func(pts time.Duration, au []byte) { _ = w.WriteMPEG4Audio(out, ticks(pts), [][]byte{au}) })
	case *codecs.MPEG1Audio:
		out.Codec = &tscodecs.MPEG1Audio{}
		r.OnDataMPEG1Audio(t, func(pts time.Duration, frame []byte) { _ = w.WriteMPEG1Audio(out, ticks(pts), [][]byte{frame}) })
	case *codecs.AC3:
		out.Codec = &tscodecs.AC3{SampleRate: c.SampleRate, ChannelCount: c.ChannelCount}
		r.OnDataAC3(t, func(pts time.Duration, frame []byte) { _ = w.WriteAC32(out, ticks(pts), [][]byte{frame}) })
	}
	return out
}

// count keeps the bytes of the last seconds until the publisher leaves.
func (s *rtmpSession) count(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for ctx.Err() == nil {
		<-t.C
		s.mu.Lock()
		s.past[s.n%len(s.past)] = s.sc.BytesReceived()
		s.n++
		s.mu.Unlock()
		if s.conn.SetWriteDeadline(time.Now().Add(rtmpQuiet)) != nil {
			return
		}
	}
}

func (s *rtmpSession) mbps() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n < 2 { // it has just come
		return float64(s.sc.BytesReceived()) * 8 / 1e6 / max(1, time.Since(s.since).Seconds())
	}
	old, span := 0, s.n-1
	if s.n >= len(s.past) {
		old, span = s.n%len(s.past), len(s.past)-1
	}
	return float64(s.past[(s.n-1)%len(s.past)]-s.past[old]) * 8 / 1e6 / float64(span)
}

// LinkStats tells who publishes and who was refused.
func (in *rtmpInput) LinkStats() *LinkStats {
	st := in.peers.stats(false)
	in.mu.Lock()
	s := in.now
	in.mu.Unlock()
	if s == nil {
		return st
	}
	if st == nil {
		st = &LinkStats{}
	}
	m := s.mbps()
	st.Peers, st.Mbps = 1, m
	st.Conns = []PeerInfo{{Remote: s.conn.RemoteAddr().String(), Since: s.since.Unix(), Mbps: m}}
	return st
}
