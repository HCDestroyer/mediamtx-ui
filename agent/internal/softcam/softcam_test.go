package softcam

import (
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// fakeServer speaks the server side of newcamd closely enough to exercise the client end to end.
type fakeServer struct {
	ln       net.Listener
	key      [14]byte
	user     string
	password string
	cw       CW
	asked    atomic.Int64
}

func newFake(t *testing.T) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{ln: ln, user: "u", password: "p"}
	for i := range f.key {
		f.key[i] = byte(i*7 + 3)
	}
	for i := range f.cw {
		f.cw[i] = byte(0xa0 + i)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeServer) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeServer) readMsg(c net.Conn, key [16]byte) (message, error) {
	s := &session{conn: c, key: key}
	return s.read()
}

func (f *fakeServer) serve(c net.Conn) {
	defer c.Close()
	var seed [14]byte
	_, _ = rand.Read(seed[:])
	if _, err := c.Write(seed[:]); err != nil {
		return
	}
	s := &session{conn: c, key: loginKey(seed[:], f.key[:])}
	m, err := s.read()
	if err != nil || m.cmd != cmdLogin {
		return
	}
	// data: user\0 hash\0
	var user, hash string
	for i, b := range m.data {
		if b == 0 {
			user = string(m.data[:i])
			rest := m.data[i+1:]
			for j, bb := range rest {
				if bb == 0 {
					hash = string(rest[:j])
					break
				}
			}
			break
		}
	}
	if user != f.user || hash != md5Crypt(f.password, loginSalt) {
		_ = s.send(m.id, 0, 0, 0, command(cmdLoginNak, nil))
		return
	}
	_ = s.send(m.id, 0, 0, 0, command(cmdLoginAck, nil))
	s.key = loginKey(f.key[:], []byte(hash))
	for {
		m, err := s.read()
		if err != nil {
			return
		}
		switch m.cmd {
		case cmdCardReq:
			card := make([]byte, 12+11)
			card[0] = 1
			card[1], card[2] = 0x06, 0x04 // CAID 0604
			card[11] = 1
			card[12], card[13], card[14] = 0, 0, 0x2b
			_ = s.send(m.id, 0, 0, 0, command(cmdCardData, card))
		case cmdKeepalive:
			_ = s.send(m.id, 0, 0, 0, command(cmdKeepalive, nil))
		case 0x80, 0x81:
			f.asked.Add(1)
			raw := append([]byte{m.cmd, 0, 0}, f.cw[:]...)
			_ = s.send(m.id, 0, 0, 0, raw)
		}
	}
}

func startClient(t *testing.T, f *fakeServer, password string) *Client {
	t.Helper()
	c := NewClient(Server{Name: "t", Host: "127.0.0.1", Port: f.port(), User: "u", Password: password, Key: f.key}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.Run(ctx)
	return c
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func ecm() Request {
	sec := make([]byte, 40)
	sec[0] = 0x80
	_, _ = rand.Read(sec[3:])
	return Request{SID: 0x1234, CAID: 0x0604, Prov: 0x2b, Section: sec}
}

func TestClientLogsInAndGetsAControlWord(t *testing.T) {
	f := newFake(t)
	c := startClient(t, f, "p")
	waitFor(t, "online", c.Online)
	st := c.Status()
	if len(st.Cards) != 1 || st.Cards[0].CAID != 0x0604 || len(st.Cards[0].Providers) != 1 || st.Cards[0].Providers[0] != 0x2b {
		t.Fatalf("cards = %+v", st.Cards)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cw, err := c.Request(ctx, ecm())
	if err != nil || cw != f.cw {
		t.Fatalf("cw = %x, err = %v", cw, err)
	}
	if c.Supports(0x0500) {
		t.Fatal("must not claim a CAID the server does not offer")
	}
}

func TestClientIsDeniedWithAWrongPassword(t *testing.T) {
	f := newFake(t)
	c := startClient(t, f, "wrong")
	waitFor(t, "denied", func() bool { return c.Status().State == StateDenied })
	if c.Online() {
		t.Fatal("must not be online")
	}
}

func TestPoolSharesIdenticalRequestsAndCaches(t *testing.T) {
	f := newFake(t)
	p := NewPool([]Server{{Name: "t", Host: "127.0.0.1", Port: f.port(), User: "u", Password: "p", Key: f.key}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(p.Close)
	waitFor(t, "online", p.Online)
	r := ecm()
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cw, err := p.Request(ctx, r)
		cancel()
		if err != nil || cw != f.cw {
			t.Fatalf("round %d: %x %v", i, cw, err)
		}
	}
	if n := f.asked.Load(); n != 1 {
		t.Fatalf("the server was asked %d times for one ECM", n)
	}
}

func TestSealOpenRoundTripAndTamper(t *testing.T) {
	key := loginKey([]byte("0123456789abcd"), []byte("mix"))
	accepted := 0
	for n := 0; n < 40; n++ {
		pt := make([]byte, headerLen+3+n)
		_, _ = rand.Read(pt)
		frame, err := seal(pt, key)
		if err != nil {
			t.Fatal(err)
		}
		got, err := open(frame[2:], key)
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if string(got[:len(pt)]) != string(pt) {
			t.Fatalf("n=%d: plaintext differs", n)
		}
		frame[5] ^= 1
		if _, err := open(frame[2:], key); err == nil {
			accepted++
		}
	}
	// The checksum is one byte, so a damaged frame slips through about once in 256 times: allow a stray one.
	if accepted > 2 {
		t.Fatalf("%d of 40 damaged frames were accepted", accepted)
	}
	_ = strconv.Itoa
}

func TestOnlyAsksTheChosenServer(t *testing.T) {
	a, b := newFake(t), newFake(t)
	a.cw[0], b.cw[0] = 0x11, 0x22
	srv := func(id string, f *fakeServer) Server {
		return Server{ID: id, Name: id, Host: "127.0.0.1", Port: f.port(), User: "u", Password: "p", Key: f.key}
	}
	var h Holder
	h.Set(NewPool([]Server{srv("one", a), srv("two", b)}, slog.New(slog.NewTextHandler(io.Discard, nil))))
	waitFor(t, "online", h.Online)
	waitFor(t, "both cards", func() bool { return h.Only("one").Supports(0x0604) && h.Only("two").Supports(0x0604) })
	ask := func(r Requester) CW {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cw, err := r.Request(ctx, ecm())
		if err != nil {
			t.Fatal(err)
		}
		return cw
	}
	if got := ask(h.Only("two")); got[0] != 0x22 {
		t.Fatalf("server two answered %x", got)
	}
	if got := ask(h.Only("one")); got[0] != 0x11 {
		t.Fatalf("server one answered %x (the cache must not mix servers)", got)
	}
	if got := ask(&h); got[0] != 0x11 {
		t.Fatalf("no choice should use the first server, got %x", got)
	}
	if h.Only("missing").Supports(0x0604) {
		t.Fatal("an unknown server supports nothing")
	}
}

type Requester interface {
	Request(ctx context.Context, r Request) (CW, error)
}
