package softcam

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Server is one card server to connect to.
type Server struct {
	// ID is the stable identifier a service refers to; Name is only for display.
	ID       string
	Name     string
	Host     string
	Port     int
	User     string
	Password string
	// Key is the 14 byte DES key the server was configured with.
	Key [14]byte
}

// Card is what a server offers: one CAID and its provider ids.
type Card struct {
	CAID      uint16   `json:"caid"`
	Providers []uint32 `json:"providers,omitempty"`
}

// Request is one ECM to be answered with a control word.
type Request struct {
	SID     uint16
	CAID    uint16
	Prov    uint32
	Section []byte
}

// CW is the 16 bytes a server returns: the even then the odd control word.
type CW [16]byte

// Errors a request can end with.
var (
	ErrOffline   = errors.New("softcam: server not connected")
	ErrNoKey     = errors.New("softcam: the server has no key for this ECM")
	ErrTimeout   = errors.New("softcam: the server did not answer in time")
	ErrNoServers = errors.New("softcam: no server offers this CAID")
)

// Connection states.
const (
	StateConnecting = "connecting"
	StateOnline     = "online"
	StateOffline    = "offline"
	StateDenied     = "denied" // wrong user or password: not retried quickly
)

// Status is the public view of one server.
type Status struct {
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
	Cards    []Card `json:"cards,omitempty"`
	Requests uint64 `json:"requests"`
	Answers  uint64 `json:"answers"`
	NotFound uint64 `json:"notFound"`
	Timeouts uint64 `json:"timeouts"`
	LastMs   int    `json:"lastMs"`
	Since    int64  `json:"since,omitempty"` // unix seconds of the current state
}

const (
	dialTimeout   = 5 * time.Second
	loginTimeout  = 8 * time.Second
	keepaliveEach = 30 * time.Second
	maxTimeouts   = 3 // consecutive unanswered ECMs before the link is torn down
)

type pending struct {
	ch chan reply
}

type reply struct {
	cw  CW
	err error
}

// Client keeps one connection to a newcamd server, reconnecting by itself.
type Client struct {
	srv Server
	log *slog.Logger

	mu       sync.Mutex
	state    string
	errText  string
	since    time.Time
	cards    []Card
	sess     *session
	requests atomic.Uint64
	answers  atomic.Uint64
	notFound atomic.Uint64
	timeouts atomic.Uint64
	lastMs   atomic.Int64
}

// NewClient prepares a client; call Run to connect.
func NewClient(s Server, log *slog.Logger) *Client {
	if log == nil {
		log = slog.Default()
	}
	return &Client{srv: s, log: log, state: StateConnecting, since: time.Now()}
}

func (c *Client) addr() string { return net.JoinHostPort(c.srv.Host, strconv.Itoa(c.srv.Port)) }

func (c *Client) setState(state, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != state {
		c.since = time.Now()
	}
	c.state, c.errText = state, text
	if state != StateOnline {
		c.sess = nil
	}
}

// Status reports the connection and its counters.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Status{
		Name: c.srv.Name, Addr: c.addr(), State: c.state, Error: c.errText,
		Cards:    append([]Card(nil), c.cards...),
		Requests: c.requests.Load(), Answers: c.answers.Load(), NotFound: c.notFound.Load(), Timeouts: c.timeouts.Load(),
		LastMs: int(c.lastMs.Load()), Since: c.since.Unix(),
	}
}

// Supports tells whether the server's cards include the CAID (true while unknown, so the first ECM can still try).
func (c *Client) Supports(caid uint16) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cards) == 0 {
		return true
	}
	for _, card := range c.cards {
		if card.CAID == caid {
			return true
		}
	}
	return false
}

// Online reports whether requests can be sent now.
func (c *Client) Online() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state == StateOnline && c.sess != nil
}

// Run connects and reconnects until the context ends.
func (c *Client) Run(ctx context.Context) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		c.setState(StateConnecting, "")
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := backoff
		switch {
		case errors.Is(err, errDenied):
			c.setState(StateDenied, "usuario o contraseña rechazados")
			wait = 60 * time.Second
		default:
			c.setState(StateOffline, err.Error())
			if backoff < time.Minute {
				backoff *= 2
			}
		}
		c.log.Warn("softcam disconnected", "server", c.srv.Name, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

var errDenied = errors.New("softcam: login refused")

type session struct {
	conn net.Conn
	key  [16]byte

	wmu    sync.Mutex
	mu     sync.Mutex
	next   uint16
	wait   map[uint16]*pending
	closed bool
}

func (s *session) nextID() uint16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	if s.next == 0 {
		s.next = 1
	}
	return s.next
}

func (s *session) send(id uint16, sid, caid uint16, prov uint32, raw []byte) error {
	frame, err := seal(encode(id, sid, caid, prov, raw), s.key)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = s.conn.Write(frame)
	return err
}

func (s *session) read() (message, error) {
	var head [2]byte
	if _, err := io.ReadFull(s.conn, head[:]); err != nil {
		return message{}, err
	}
	n := int(binary.BigEndian.Uint16(head[:]))
	if n > maxFrame || n < 16 {
		return message{}, errBadFrame
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(s.conn, buf); err != nil {
		return message{}, err
	}
	pt, err := open(buf, s.key)
	if err != nil {
		return message{}, err
	}
	return parse(pt)
}

// session runs one connection from dial to hang-up.
func (c *Client) session(ctx context.Context) error {
	d := net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", c.addr())
	if err != nil {
		return err
	}
	defer conn.Close()
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	_ = conn.SetDeadline(time.Now().Add(loginTimeout))

	// 1. The server speaks first: 14 random bytes.
	var seed [14]byte
	if _, err := io.ReadFull(conn, seed[:]); err != nil {
		return fmt.Errorf("the server did not send its key seed: %w", err)
	}
	s := &session{conn: conn, key: loginKey(seed[:], c.srv.Key[:]), wait: map[uint16]*pending{}}

	// 2. Login: user and the md5-crypt of the password, under the first key.
	hashed := md5Crypt(c.srv.Password, loginSalt)
	body := append(append([]byte(c.srv.User), 0), append([]byte(hashed), 0)...)
	if err := s.send(s.nextID(), clientID, 0, 0, command(cmdLogin, body)); err != nil {
		return err
	}
	m, err := s.read()
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	switch m.cmd {
	case cmdLoginAck:
	case cmdLoginNak:
		return errDenied
	default:
		return fmt.Errorf("login: unexpected answer %#x", m.cmd)
	}

	// 3. From here on the key also depends on the password hash.
	s.key = loginKey(c.srv.Key[:], []byte(hashed))
	if err := s.send(s.nextID(), 0, 0, 0, command(cmdCardReq, nil)); err != nil {
		return err
	}
	var cards []Card
	for {
		m, err = s.read()
		if err != nil {
			return fmt.Errorf("card data: %w", err)
		}
		if m.cmd == cmdCardData {
			break
		}
	}
	if card, ok := parseCard(m.data); ok {
		cards = append(cards, card)
	}
	_ = conn.SetDeadline(time.Time{})

	c.mu.Lock()
	c.cards, c.sess = cards, s
	c.mu.Unlock()
	c.setStateKeep(StateOnline)
	c.log.Info("softcam online", "server", c.srv.Name, "cards", len(cards))

	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(keepaliveEach)
		defer t.Stop()
		for {
			select {
			case <-ctx2.Done():
				_ = conn.Close()
				return
			case <-t.C:
				if s.send(s.nextID(), 0, 0, 0, command(cmdKeepalive, nil)) != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	var consecutive int
	for {
		m, err := s.read()
		if err != nil {
			s.fail(err)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		switch m.cmd {
		case 0x80, 0x81:
			s.deliver(m)
		case cmdAddCard:
			if card, ok := parseCard(m.data); ok {
				c.addCard(card)
			}
		}
		_ = consecutive
	}
}

func (c *Client) setStateKeep(state string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state, c.errText, c.since = state, "", time.Now()
}

func (c *Client) addCard(card Card) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, have := range c.cards {
		if have.CAID == card.CAID {
			return
		}
	}
	c.cards = append(c.cards, card)
}

// parseCard reads the data of a card message: user id, CAID, 8 reserved/serial bytes, then the providers.
func parseCard(d []byte) (Card, bool) {
	if len(d) < 12 {
		return Card{}, false
	}
	card := Card{CAID: uint16(d[1])<<8 | uint16(d[2])}
	n := int(d[11])
	for j := 0; j < n && 12+11*j+3 <= len(d); j++ {
		o := 12 + 11*j
		card.Providers = append(card.Providers, uint32(d[o])<<16|uint32(d[o+1])<<8|uint32(d[o+2]))
	}
	return card, true
}

func (s *session) deliver(m message) {
	s.mu.Lock()
	p := s.wait[m.id]
	delete(s.wait, m.id)
	s.mu.Unlock()
	if p == nil {
		return
	}
	if len(m.data) < 16 {
		p.ch <- reply{err: ErrNoKey}
		return
	}
	var cw CW
	copy(cw[:], m.data[:16])
	p.ch <- reply{cw: cw}
}

// fail wakes every waiting request: the link is gone.
func (s *session) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, p := range s.wait {
		p.ch <- reply{err: fmt.Errorf("%w: %v", ErrOffline, err)}
		delete(s.wait, id)
	}
}

// Request sends an ECM and waits for the control word.
func (c *Client) Request(ctx context.Context, r Request) (CW, error) {
	c.mu.Lock()
	s := c.sess
	online := c.state == StateOnline
	c.mu.Unlock()
	if s == nil || !online {
		return CW{}, ErrOffline
	}
	if len(r.Section) < 4 {
		return CW{}, errors.New("softcam: ECM too short")
	}
	id := s.nextID()
	p := &pending{ch: make(chan reply, 1)}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return CW{}, ErrOffline
	}
	s.wait[id] = p
	s.mu.Unlock()
	c.requests.Add(1)
	start := time.Now()
	if err := s.send(id, r.SID, r.CAID, r.Prov, r.Section); err != nil {
		return CW{}, fmt.Errorf("%w: %v", ErrOffline, err)
	}
	select {
	case rep := <-p.ch:
		switch {
		case rep.err == nil:
			c.answers.Add(1)
			c.lastMs.Store(time.Since(start).Milliseconds())
		case errors.Is(rep.err, ErrNoKey):
			c.notFound.Add(1)
		}
		return rep.cw, rep.err
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.wait, id)
		s.mu.Unlock()
		if c.timeouts.Add(1)%maxTimeouts == 0 && c.answers.Load() == 0 {
			_ = s.conn.Close() // never answered: probably a dead link, reconnect
		}
		return CW{}, ErrTimeout
	}
}
