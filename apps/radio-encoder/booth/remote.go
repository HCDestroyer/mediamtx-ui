package booth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The remote control: phones on the same network drive the booth of this computer. The booth serves its interface over
// TLS with a certificate of its own, which no authority signs: the phone learns which one it is when it pairs, and
// from then on takes no other. Pairing uses a code shown on the computer for a few minutes. Both sides prove they know
// it, over the certificate they see, so someone in the middle can neither read it nor take its place; then the phone
// gets a token of its own, which the computer can take back at any time.

const (
	remotePort  = 8097
	remotePorts = 10 // tried from remotePort on, the first time, when it is taken
	pairLife    = 5 * time.Minute
	pairFails   = 10
	pairLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no I, O, 0 or 1
	pairLength  = 12                                 // 60 bits
	maxPhones   = 20
	findAsk     = "nodo-cabina?" // what a phone broadcasts to find its booth when the address changed
)

// RemoteSettings is the remote control as it is kept. It belongs to this computer: copies leave it out.
type RemoteSettings struct {
	On     bool    `json:"on,omitempty"`
	Port   int     `json:"port,omitempty"`
	Cert   string  `json:"cert,omitempty"`
	Key    string  `json:"key,omitempty"`
	Phones []Phone `json:"phones,omitempty"`
}

// Phone is a paired phone.
type Phone struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Hash  string    `json:"hash"` // SHA-256 of its token
	Added time.Time `json:"added"`
}

// PhoneView is a phone as the page shows it.
type PhoneView struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Added time.Time  `json:"added"`
	Seen  *time.Time `json:"seen,omitempty"` // since the booth opened
}

// PairView is the open pairing.
type PairView struct {
	Code  string    `json:"code"`
	Link  string    `json:"link"` // what the QR carries
	Until time.Time `json:"until"`
}

// RemoteView is the remote control as the page shows it.
type RemoteView struct {
	Supported bool        `json:"supported"` // false in the cloud booth, which is on the network already
	On        bool        `json:"on"`
	Running   bool        `json:"running"`
	Error     string      `json:"error,omitempty"`
	Port      int         `json:"port"`
	Addresses []string    `json:"addresses"`
	Phones    []PhoneView `json:"phones"`
	Pair      *PairView   `json:"pair,omitempty"`
}

// ErrNoPairing answers a phone when the computer shows no code, or that one ran out.
var ErrNoPairing = errors.New("no pairing is open: ask for a code on the computer")

// ErrPairCode answers a wrong code.
var ErrPairCode = errors.New("wrong pairing code")

type pairing struct {
	code, nonce string
	until       time.Time
	fails       int
}

// remote is the running remote control.
type remote struct {
	ui fs.FS // nil: this booth has none

	mu     sync.Mutex
	srv    *http.Server
	tun    net.Listener // for phones that come through the tunnel, as long as there is one
	inbox  *inbox       // hands them to srv
	udp    net.PacketConn
	finger string // SHA-256 of the certificate, in hex
	err    string
	pair   *pairing
	seen   map[string]time.Time
}

// ServeRemote gives the booth a remote control, with this interface. Call it before Start.
func (b *Booth) ServeRemote(ui fs.FS) { b.rem.ui = ui }

func newRemoteCert() (cert, key string, err error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return "", "", err
	}
	tpl := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Nodo Radio Cabina"}, DNSNames: []string{"cabina.nodo.invalid"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().AddDate(20, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &k.PublicKey, k)
	if err != nil {
		return "", "", err
	}
	kder, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder})), nil
}

// startRemote opens the port when the settings say so. b.mu is held.
func (b *Booth) startRemote() {
	r := b.rem
	if r.ui == nil || b.set.Remote == nil || !b.set.Remote.On {
		return
	}
	err := b.openRemote()
	r.mu.Lock()
	r.err = ""
	if err != nil {
		r.err = err.Error()
	}
	r.mu.Unlock()
	b.remoteInTunnel()
}

func (b *Booth) openRemote() error {
	r, set := b.rem, b.set.Remote
	pair, err := tls.X509KeyPair([]byte(set.Cert), []byte(set.Key))
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(set.Port))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(pair.Certificate[0])
	srv := &http.Server{
		Handler: newRemoteServer(b, r.ui), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
		ErrorLog:  log.New(io.Discard, "", 0), // a phone that does not know the certificate yet hangs up
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.srv, r.finger = srv, hex.EncodeToString(sum[:])
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	if udp, err := net.ListenPacket("udp4", ":"+strconv.Itoa(set.Port)); err == nil { // without it, phones need the address
		r.udp = udp
		go answerPhones(udp, r.finger)
	}
	return nil
}

// answerPhones tells a phone that asks the whole network which booth is here: the start of its certificate's print,
// which only the phones that paired with it know.
func answerPhones(c net.PacketConn, finger string) {
	buf := make([]byte, 64)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond) // Windows reports here that an answer did not arrive
			continue
		}
		if string(buf[:n]) == findAsk {
			_, _ = c.WriteTo([]byte("nodo-cabina "+finger[:16]), from)
		}
	}
}

// stop closes the port and what goes through it.
func (r *remote) stop() {
	r.mu.Lock()
	srv, udp := r.srv, r.udp
	r.srv, r.inbox, r.udp, r.pair, r.err = nil, nil, nil, nil, "" // srv closes its inbox
	r.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	if udp != nil {
		_ = udp.Close()
	}
}

// SetRemote turns the remote control on or off.
func (b *Booth) SetRemote(on bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.rem.ui == nil {
		return errors.New("this booth has no remote control")
	}
	n := RemoteSettings{}
	if b.set.Remote != nil {
		n = *b.set.Remote
	}
	n.On = on
	if on && n.Cert == "" {
		var err error
		if n.Cert, n.Key, err = newRemoteCert(); err != nil {
			return err
		}
	}
	if on && n.Port == 0 {
		n.Port = freePort()
	}
	s := b.set
	s.Remote = &n
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	b.rem.stop()
	b.startRemote()
	return nil
}

func freePort() int {
	for p := remotePort; p < remotePort+remotePorts; p++ {
		if ln, err := net.Listen("tcp", ":"+strconv.Itoa(p)); err == nil {
			_ = ln.Close()
			return p
		}
	}
	return remotePort
}

// Remote is the remote control as the page shows it.
func (b *Booth) Remote() RemoteView {
	b.mu.Lock()
	set := RemoteSettings{Port: remotePort}
	if b.set.Remote != nil {
		set = *b.set.Remote
	}
	b.mu.Unlock()
	r := b.rem
	r.mu.Lock()
	defer r.mu.Unlock()
	v := RemoteView{Supported: r.ui != nil, On: set.On, Running: r.srv != nil, Error: r.err, Port: set.Port, Addresses: []string{}, Phones: []PhoneView{}}
	for _, p := range set.Phones {
		pv := PhoneView{ID: p.ID, Name: p.Name, Added: p.Added}
		if t, ok := r.seen[p.ID]; ok {
			pv.Seen = &t
		}
		v.Phones = append(v.Phones, pv)
	}
	if v.Running {
		v.Addresses = localAddresses()
		if p := r.pair; p != nil && time.Now().Before(p.until) {
			v.Pair = &PairView{Code: p.code[:4] + "-" + p.code[4:8] + "-" + p.code[8:], Until: p.until, Link: pairLink(p.code, set.Port, v.Addresses)}
		}
	}
	return v
}

// pairLink is what the QR carries; a phone with the app opens it straight from its camera.
func pairLink(code string, port int, addrs []string) string {
	q := url.Values{"v": {"1"}, "c": {code}, "p": {strconv.Itoa(port)}, "a": {strings.Join(addrs, ",")}}
	if name, err := os.Hostname(); err == nil {
		q.Set("n", name)
	}
	return "nodocabina://vincular?" + q.Encode()
}

// localAddresses are this computer's IPv4 addresses on its networks, the one it reaches the others with first.
func localAddresses() []string {
	main := ""
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil { // sends nothing: it only asks for the route
		main = c.LocalAddr().(*net.UDPAddr).IP.String()
		_ = c.Close()
	}
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			if s := n.IP.String(); s == main {
				out = append([]string{s}, out...)
			} else {
				out = append(out, s)
			}
		}
	}
	return out
}

// OpenPairing shows a new code, for a few minutes and one phone.
func (b *Booth) OpenPairing() error {
	raw := make([]byte, pairLength)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	for i := range raw {
		raw[i] = pairLetters[int(raw[i])%len(pairLetters)] // 32 letters: even
	}
	r := b.rem
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.srv == nil {
		return errors.New("the remote control is off")
	}
	r.pair = &pairing{code: string(raw), nonce: randomHex(16), until: time.Now().Add(pairLife)}
	return nil
}

// ClosePairing takes the code back.
func (b *Booth) ClosePairing() {
	b.rem.mu.Lock()
	defer b.rem.mu.Unlock()
	b.rem.pair = nil
}

// pairProof is what each side shows the other: it knows the code, and sees this certificate.
func pairProof(code, side, finger, phoneNonce, boothNonce string) string {
	m := hmac.New(sha256.New, []byte(code))
	fmt.Fprintf(m, "%s\n%s\n%s\n%s", side, finger, phoneNonce, boothNonce)
	return hex.EncodeToString(m.Sum(nil))
}

// openPair is the pairing a phone may use now. r.mu is held.
func (r *remote) openPair() (*pairing, error) {
	if r.pair == nil || !time.Now().Before(r.pair.until) {
		r.pair = nil
		return nil, ErrNoPairing
	}
	return r.pair, nil
}

// pairHello gives the booth's half to a phone that starts pairing.
func (r *remote) pairHello(phoneNonce string) (nonce, proof string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, err := r.openPair()
	if err != nil {
		return "", "", err
	}
	return p.nonce, pairProof(p.code, "booth", r.finger, phoneNonce, p.nonce), nil
}

// pairPhone checks the phone's half and gives it its token. The code is spent.
func (b *Booth) pairPhone(phoneNonce, proof, name string) (token string, err error) {
	r := b.rem
	r.mu.Lock()
	p, err := r.openPair()
	if err == nil && !hmac.Equal([]byte(pairProof(p.code, "phone", r.finger, phoneNonce, p.nonce)), []byte(proof)) {
		if p.fails++; p.fails >= pairFails {
			r.pair = nil
		}
		err = ErrPairCode
	}
	if err == nil {
		r.pair = nil
	}
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	token = randomHex(32)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set.Remote == nil {
		return "", ErrNoPairing
	}
	n := *b.set.Remote
	if len(n.Phones) >= maxPhones {
		return "", errors.New("too many phones: remove one first")
	}
	n.Phones = append(slices.Clone(n.Phones), Phone{ID: randomHex(6), Name: phoneName(name), Hash: tokenHash(token), Added: time.Now()})
	s := b.set
	s.Remote = &n
	if err := b.save(s); err != nil {
		return "", err
	}
	b.set = s
	return token, nil
}

func tokenHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func phoneName(s string) string {
	s = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return -1
		}
		return c
	}, s))
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	if s == "" {
		s = "Celular"
	}
	return s
}

// RemovePhone takes a phone's way in back.
func (b *Booth) RemovePhone(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set.Remote == nil {
		return nil
	}
	n := *b.set.Remote
	n.Phones = slices.DeleteFunc(slices.Clone(n.Phones), func(p Phone) bool { return p.ID == id })
	s := b.set
	s.Remote = &n
	if err := b.save(s); err != nil {
		return err
	}
	b.set = s
	b.voice.endOf(id)
	return nil
}

// phoneOf is the phone whose token came with a request; nil when it has none.
func (b *Booth) phoneOf(token string) *Phone {
	if token == "" {
		return nil
	}
	h := tokenHash(token)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.set.Remote == nil {
		return nil
	}
	for _, p := range b.set.Remote.Phones {
		if hmac.Equal([]byte(p.Hash), []byte(h)) {
			b.rem.mu.Lock()
			if now := time.Now(); now.Sub(b.rem.seen[p.ID]) > time.Second {
				b.rem.seen[p.ID] = now
			}
			b.rem.mu.Unlock()
			return &p
		}
	}
	return nil
}

type phoneKey struct{}

// phoneIn is the phone a request came from, put there by the remote server.
func phoneIn(ctx context.Context) *Phone {
	p, _ := ctx.Value(phoneKey{}).(*Phone)
	return p
}

// remoteAPI answers the computer's side of the remote control; false for any other path.
func (s *Server) remoteAPI(w http.ResponseWriter, r *http.Request) bool {
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/remote":
	case "PUT /api/remote":
		var v struct{ On bool }
		if !readJSON(w, r, &v) {
			return true
		}
		err = s.b.SetRemote(v.On)
	case "POST /api/remote/pair":
		err = s.b.OpenPairing()
	case "DELETE /api/remote/pair":
		s.b.ClosePairing()
	case "DELETE /api/remote/phones":
		var v struct{ ID string }
		if !readJSON(w, r, &v) {
			return true
		}
		err = s.b.RemovePhone(v.ID)
	default:
		return false
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return true
	}
	writeJSON(w, s.b.Remote())
	return true
}

// pairAPI answers a phone that pairs, before it has a token; false for any other path.
func (s *Server) pairAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || (r.URL.Path != "/api/pair" && r.URL.Path != "/api/pair/hello") {
		return false
	}
	var v struct{ Nonce, Proof, Name string }
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&v) != nil || len(v.Nonce) < 32 || len(v.Nonce) > 128 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return true
	}
	fail := func(err error) {
		code := http.StatusForbidden
		if !errors.Is(err, ErrNoPairing) && !errors.Is(err, ErrPairCode) {
			code = http.StatusInternalServerError
		}
		http.Error(w, err.Error(), code)
	}
	host, _ := os.Hostname()
	if r.URL.Path == "/api/pair/hello" {
		nonce, proof, err := s.b.rem.pairHello(v.Nonce)
		if err != nil {
			fail(err)
			return true
		}
		writeJSON(w, map[string]string{"nonce": nonce, "proof": proof})
		return true
	}
	token, err := s.b.pairPhone(v.Nonce, v.Proof, v.Name)
	if err != nil {
		fail(err)
		return true
	}
	writeJSON(w, map[string]string{"token": token, "name": host})
	return true
}
