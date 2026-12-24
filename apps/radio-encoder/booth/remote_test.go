package booth

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"nodo/radioenc/capture"
	"nodo/radioenc/engine"
)

// phone is a client that, as the app, notes the certificate it sees.
type phoneClient struct {
	*http.Client
	base, finger string
}

func newPhone(port int) *phoneClient {
	p := &phoneClient{base: "https://127.0.0.1:" + strconv.Itoa(port)}
	jar, _ := cookiejar.New(nil)
	p.Client = &http.Client{Jar: jar, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, VerifyConnection: func(c tls.ConnectionState) error {
		sum := sha256.Sum256(c.PeerCertificates[0].Raw)
		p.finger = hex.EncodeToString(sum[:])
		return nil
	}}}}
	return p
}

// pair does what the app does. finger is the certificate it believes to see.
func (p *phoneClient) pair(t *testing.T, code, name, finger string) (int, string) {
	t.Helper()
	nonce := randomHex(16)
	status, body := do(t, p.Client, "POST", p.base+"/api/pair/hello", `{"nonce":"`+nonce+`"}`)
	if status != 200 {
		return status, body
	}
	var hello struct{ Nonce, Proof string }
	_ = json.Unmarshal([]byte(body), &hello)
	if finger == "" {
		finger = p.finger
	}
	if hello.Proof != pairProof(code, "booth", finger, nonce, hello.Nonce) {
		return 0, "not the booth"
	}
	return do(t, p.Client, "POST", p.base+"/api/pair", `{"nonce":"`+nonce+`","proof":"`+pairProof(code, "phone", finger, nonce, hello.Nonce)+`","name":"`+name+`"}`)
}

func (p *phoneClient) sign(token string) {
	u, _ := url.Parse(p.base)
	p.Jar.SetCookies(u, []*http.Cookie{{Name: cookieName, Value: token, Path: "/", Secure: true}})
}

func remoteBooth(t *testing.T) (*Booth, RemoteView) {
	b, _ := newBooth(t)
	b.ServeRemote(ui)
	if err := b.SetRemote(true); err != nil {
		t.Fatal(err)
	}
	v := b.Remote()
	if !v.Running || v.Error != "" {
		t.Fatalf("not running: %+v", v)
	}
	return b, v
}

func code(b *Booth) string { return strings.ReplaceAll(b.Remote().Pair.Code, "-", "") }

func TestPairAPhone(t *testing.T) {
	b, v := remoteBooth(t)
	if err := b.Apply(Settings{Config: engine.Config{Input: "tone", Outputs: []engine.Output{
		{ID: "a", URL: "icecast://source:secreta1@10.0.0.1:8000/live", Codec: "mp3", Kbps: 128},
		{ID: "b", URL: "srt://10.0.0.1:8890?streamid=live:secreta2", Codec: "aac", Kbps: 128}}}}); err != nil {
		t.Fatal(err)
	}
	p := newPhone(v.Port)
	if status, _ := p.pair(t, "ABCDEFGHJKLM", "x", ""); status != 403 {
		t.Fatalf("no pairing open: %d", status)
	}
	if err := b.OpenPairing(); err != nil {
		t.Fatal(err)
	}
	if status, body := p.pair(t, "ABCDEFGHJKLM", "x", ""); status != 0 {
		t.Fatalf("a wrong code should not recognize the booth: %d %s", status, body)
	}
	// Someone in the middle shows another certificate: the proofs do not match.
	if status, _ := p.pair(t, code(b), "x", strings.Repeat("ab", 32)); status != 0 {
		t.Fatalf("another certificate: %d", status)
	}
	if status, _ := do(t, p.Client, "GET", p.base+"/api/state", ""); status != 401 {
		t.Fatalf("state before pairing: %d", status)
	}
	used := code(b)
	status, body := p.pair(t, used, "Celular de Ana", "")
	if status != 200 {
		t.Fatalf("pair: %d %s", status, body)
	}
	var got struct{ Token string }
	_ = json.Unmarshal([]byte(body), &got)
	if status, _ := newPhone(v.Port).pair(t, used, "y", ""); status != 403 {
		t.Fatalf("the code works twice: %d", status)
	}
	p.sign(got.Token)
	if status, body := do(t, p.Client, "GET", p.base+"/api/state", ""); status != 200 {
		t.Fatalf("state: %d %s", status, body)
	}
	if status, body := do(t, p.Client, "GET", p.base+"/api/settings", ""); status != 200 || strings.Contains(body, "secreta") || strings.Contains(body, "PRIVATE") {
		t.Fatalf("settings for a phone: %d %s", status, body)
	}
	for _, route := range []string{"PUT /api/settings", "GET /api/backup", "POST /api/backup", "GET /api/remote", "POST /api/remote/pair", "POST /api/tunnel", "GET /api/tunnel",
		"PUT /api/library", "PUT /api/window", "POST /api/update", "POST /api/probe", "POST /api/password"} {
		m, path, _ := strings.Cut(route, " ")
		if status, _ := do(t, p.Client, m, p.base+path, `{}`); status != 403 {
			t.Errorf("%s from a phone: %d", route, status)
		}
	}
	if status, _ := do(t, p.Client, "POST", p.base+"/api/onair", `{"on":true}`); status != 200 || !b.OnAir() {
		t.Fatalf("on the air: %d", status)
	}
	if status, _ := do(t, p.Client, "POST", p.base+"/api/onair", `{"on":false}`, "Origin", "https://tv.example"); status != 403 {
		t.Fatalf("another page's request: %d", status)
	}
	phones := b.Remote().Phones
	if len(phones) != 1 || phones[0].Name != "Celular de Ana" || phones[0].Seen == nil {
		t.Fatalf("phones: %+v", phones)
	}
	if raw, _ := json.Marshal(b.Settings()); strings.Contains(string(raw), got.Token) {
		t.Fatal("the token is kept as it is")
	}
	c, err := b.Backup()
	if err != nil || c.Settings.Remote != nil {
		t.Fatalf("the copy carries the remote control: %v", err)
	}
	if err := b.RemovePhone(phones[0].ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := do(t, p.Client, "GET", p.base+"/api/state", ""); status != 401 {
		t.Fatalf("a removed phone: %d", status)
	}
}

func TestPairingClosesAfterWrongCodes(t *testing.T) {
	b, v := remoteBooth(t)
	if err := b.OpenPairing(); err != nil {
		t.Fatal(err)
	}
	p := newPhone(v.Port)
	body := `{"nonce":"` + randomHex(16) + `","proof":"00","name":"x"}`
	for range pairFails {
		if status, _ := do(t, p.Client, "POST", p.base+"/api/pair", body); status != 403 {
			t.Fatalf("wrong proof: %d", status)
		}
	}
	if b.Remote().Pair != nil {
		t.Fatal("the pairing is still open")
	}
}

func TestRemoteOffAndOnKeepsThePhones(t *testing.T) {
	b, v := remoteBooth(t)
	_ = b.OpenPairing()
	p := newPhone(v.Port)
	_, body := p.pair(t, code(b), "Celular", "")
	var got struct{ Token string }
	_ = json.Unmarshal([]byte(body), &got)
	p.sign(got.Token)
	finger := p.finger
	if err := b.SetRemote(false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(p.base + "/api/state"); err == nil {
		t.Fatal("it still answers")
	}
	if err := b.SetRemote(true); err != nil {
		t.Fatal(err)
	}
	if status, _ := do(t, p.Client, "GET", p.base+"/api/state", ""); status != 200 || p.finger != finger {
		t.Fatalf("after turning it on again: %d", status)
	}
	// A phone that lost its booth asks the network.
	c, err := net.Dial("udp4", "127.0.0.1:"+strconv.Itoa(v.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte(findAsk))
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 100)
	n, err := c.Read(buf)
	if err != nil || string(buf[:n]) != "nodo-cabina "+finger[:16] {
		t.Fatalf("answer: %q %v", buf[:n], err)
	}
}

func pcm(n int, v int16) []byte {
	b := make([]byte, 2*n)
	for i := range n {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return b
}

func TestVoiceGoesOverTheMusic(t *testing.T) {
	v := newVoice(nil)
	f := capture.Format{Rate: 44100, Channels: 2}
	block := func() []float32 { return bytesOf(0.5, 441*2) }
	b := block()
	if v.idle() != true {
		t.Fatal("busy with nobody")
	}
	s, err := v.begin("a", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.begin("b", "Beto"); err == nil {
		t.Fatal("two phones")
	}
	// The music goes down; the voice waits for its cushion.
	_ = v.give(s, pcm(voiceCushion/2, 8192))
	v.mix(b, f)
	if b[len(b)-1] >= 0.5 || b[len(b)-1] < 0.4 {
		t.Fatalf("the music goes down little by little: %v", b[len(b)-1])
	}
	for range 60 {
		b = block()
		v.mix(b, f)
	}
	if d := b[0] - 0.5*voiceDuck; d > 1e-4 || d < -1e-4 {
		t.Fatalf("under the voice: %v", b[0])
	}
	_ = v.give(s, pcm(voiceCushion, 8192))
	b = block()
	v.mix(b, f)
	if d := b[len(b)-1] - (0.5*voiceDuck + 0.25); d > 1e-3 || d < -1e-3 {
		t.Fatalf("with the voice: %v", b[len(b)-1])
	}
	// Everything given comes out, at the rate of the input, and the voice stops when the network brings no more.
	blocks := 1
	for v.ready && blocks < 200 {
		b = block()
		v.mix(b, f)
		blocks++
	}
	if blocks < 28 || blocks > 32 { // 1.5 cushions of 200 ms, in blocks of 10 ms
		t.Fatalf("the voice lasted %d blocks", blocks)
	}
	v.end(s)
	if err := v.give(s, pcm(10, 1)); err != ErrVoiceOver {
		t.Fatalf("after the end: %v", err)
	}
	for range 100 {
		b = block()
		v.mix(b, f)
	}
	if !v.idle() || b[0] != 0.5 {
		t.Fatalf("the music comes back: %v", b[0])
	}
}

func bytesOf(v float32, n int) []float32 {
	b := make([]float32, n)
	for i := range b {
		b[i] = v
	}
	return b
}

func TestVoiceOfALostPhoneEnds(t *testing.T) {
	v := newVoice(nil)
	_, _ = v.begin("a", "Ana")
	v.heard = time.Now().Add(-voiceQuiet - time.Second)
	if v.on() {
		t.Fatal("still on")
	}
	if _, err := v.begin("b", "Beto"); err != nil {
		t.Fatal(err)
	}
	v.endOf("b")
	if v.on() {
		t.Fatal("a removed phone still speaks")
	}
}

func TestSpeakFromAPhone(t *testing.T) {
	b, v := remoteBooth(t)
	_ = b.OpenPairing()
	p := newPhone(v.Port)
	_, body := p.pair(t, code(b), "Celular de Ana", "")
	var got struct{ Token, Session string }
	_ = json.Unmarshal([]byte(body), &got)
	p.sign(got.Token)
	status, body := do(t, p.Client, "POST", p.base+"/api/talk", `{}`)
	if status != 200 {
		t.Fatalf("talk: %d %s", status, body)
	}
	_ = json.Unmarshal([]byte(body), &got)
	send := func(session string) int {
		req, _ := http.NewRequest("POST", p.base+"/api/talk/audio", bytes.NewReader(pcm(4800, 16384)))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Talk", session)
		res, err := p.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if s := send("other"); s != 410 {
		t.Fatalf("another session: %d", s)
	}
	if s := send(got.Session); s != 204 {
		t.Fatalf("audio: %d", s)
	}
	if st := b.State().Voice; !st.On || st.Who != "Celular de Ana" {
		t.Fatalf("voice: %+v", st)
	}
	if _, body := do(t, p.Client, "GET", p.base+"/api/talk", ""); !strings.Contains(body, `"mine":true`) || !strings.Contains(body, `"peak":-6`) {
		t.Fatalf("voice: %s", body)
	}
	if status, _ := do(t, p.Client, "DELETE", p.base+"/api/talk", `{"session":"`+got.Session+`"}`); status != 200 || b.voice.on() {
		t.Fatalf("end: %d", status)
	}
}

// The same values are in CoreTest.kt of apps/radio-android: the two sides must agree.
func TestPairProof(t *testing.T) {
	if got := pairProof("ABCDEFGH2345", "phone", strings.Repeat("ab", 32), strings.Repeat("11", 16), strings.Repeat("22", 16)); got != "2ca8252980ba7d19b3ce677aab15bf100d7829c86e6b221f83a968d7bd333736" {
		t.Fatal(got)
	}
}
