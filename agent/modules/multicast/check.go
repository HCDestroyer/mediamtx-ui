package multicast

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sort"
	"strings"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
	"nodo/agent/internal/ts"
)

// The network check (plan §5) answers "does multicast get from here to there?" before any channel is involved: one
// node sends a test group, and another one (or the same one, on another interface) listens to a group and reports
// what arrives, from whom, at what rate and with how many losses. The test stream is a tiny service with a
// sequence number in every packet, so losses are counted exactly and not guessed from continuity counters.

const (
	testServiceID = 9990
	testPMTPID    = 0x1000
	testDataPID   = 0x1FF0
	testName      = "Nodo - prueba de red"

	defaultTestKbps = 2000
	maxTestKbps     = 50000
	defaultTestMin  = 10
	maxTestMin      = 60

	defaultListen = 5 * time.Second
	maxListen     = 30 * time.Second
	maxListeners  = 4
)

var testMagic = []byte("NODOPRUEBA")

// TestRequest starts the test group.
type TestRequest struct {
	// Group is ip:port; empty takes the last address of the plan's range on the plan's port.
	Group   string `json:"group,omitempty"`
	Kbps    int    `json:"kbps,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
}

// TestStatus is the test group being sent, if any.
type TestStatus struct {
	Active  bool   `json:"active"`
	Group   string `json:"group,omitempty"`
	URL     string `json:"url,omitempty"`
	Kbps    int    `json:"kbps,omitempty"`
	Until   int64  `json:"until,omitempty"`
	Packets uint64 `json:"packets,omitempty"`
	Error   string `json:"error,omitempty"`
	// Suggested is the group a test would use when none is given.
	Suggested string `json:"suggested,omitempty"`
}

type testSender struct {
	cancel context.CancelFunc
	status TestStatus
}

// CheckRequest listens to a group for a few seconds.
type CheckRequest struct {
	Group     string `json:"group"`
	Interface string `json:"interface,omitempty"`
	Seconds   int    `json:"seconds,omitempty"`
}

// CheckResult is what arrived.
type CheckResult struct {
	Group     string  `json:"group"`
	Interface string  `json:"interface,omitempty"`
	Seconds   float64 `json:"seconds"`
	// FirstMs is how long the first datagram took after joining; -1 when nothing arrived.
	FirstMs   int      `json:"firstMs"`
	Datagrams uint64   `json:"datagrams"`
	Packets   uint64   `json:"packets"`
	Kbps      int      `json:"kbps"`
	CCErrors  uint64   `json:"ccErrors"`
	RTP       bool     `json:"rtp"`
	Sources   []string `json:"sources"`
	// Service, Provider and LCN are what the stream says about itself (SDT and NIT), when it does.
	Service  string   `json:"service,omitempty"`
	Provider string   `json:"provider,omitempty"`
	LCN      int      `json:"lcn,omitempty"`
	Streams  []string `json:"streams,omitempty"`
	// Test is set when the group is a Nodo test group: exact counts from its sequence numbers.
	Test *TestCount `json:"test,omitempty"`
}

// TestCount counts the packets of a test group.
type TestCount struct {
	Received uint64  `json:"received"`
	Lost     uint64  `json:"lost"`
	LossPct  float64 `json:"lossPct"`
	// DelayMs is the median time from the sender's clock to here (meaningful when both clocks are in sync, NTP).
	DelayMs int `json:"delayMs"`
}

// suggestedTestGroup is the last usable address of the range on the plan's port.
func (p Plan) suggestedTestGroup() string {
	prefix, err := netip.ParsePrefix(p.Range)
	if err != nil {
		return ""
	}
	b := prefix.Masked().Addr().As4()
	n := binary.BigEndian.Uint32(b[:]) | (1<<(32-prefix.Bits()) - 1)
	if n&0xFF == 0xFF {
		n--
	}
	binary.BigEndian.PutUint32(b[:], n)
	return netip.AddrPortFrom(netip.AddrFrom4(b), uint16(p.Port)).String()
}

func parseGroup(s string) (netip.AddrPort, error) {
	ap, err := netip.ParseAddrPort(strings.TrimSpace(s))
	if err != nil || !ap.Addr().Is4() || !ap.Addr().IsMulticast() || reservedLocal.Contains(ap.Addr()) || ap.Port() == 0 {
		return netip.AddrPort{}, fmt.Errorf("%w: %q is not a multicast group ip:port", ErrInvalid, s)
	}
	return ap, nil
}

func (m *Module) testStatus() TestStatus {
	m.mu.Lock()
	suggested := m.plan.suggestedTestGroup()
	m.mu.Unlock()
	m.testMu.Lock()
	defer m.testMu.Unlock()
	if m.test == nil {
		return TestStatus{Suggested: suggested}
	}
	st := m.test.status
	st.Suggested = suggested
	return st
}

// startTest sends the test group until the time is up or stopTest.
func (m *Module) startTest(req TestRequest) (TestStatus, error) {
	if req.Kbps == 0 {
		req.Kbps = defaultTestKbps
	}
	if req.Minutes == 0 {
		req.Minutes = defaultTestMin
	}
	if req.Kbps < 100 || req.Kbps > maxTestKbps || req.Minutes < 1 || req.Minutes > maxTestMin {
		return TestStatus{}, fmt.Errorf("%w: the rate is 100-%d kbit/s and the time 1-%d minutes", ErrInvalid, maxTestKbps, maxTestMin)
	}
	m.mu.Lock()
	plan := m.plan
	if req.Group == "" {
		req.Group = plan.suggestedTestGroup()
	}
	ap, err := parseGroup(req.Group)
	if err == nil {
		k := key(ap.Addr().String(), int(ap.Port()))
		for id, a := range plan.Channels {
			if key(a.IP, a.Port) == k {
				err = fmt.Errorf("%w: %s is the group of %s", ErrTaken, k, id)
			}
		}
		if m.streams != nil {
			for _, svc := range m.used()[k] {
				err = fmt.Errorf("%w: %s already sends to %s", ErrTaken, svc, k)
			}
		}
	}
	m.mu.Unlock()
	if err != nil {
		return TestStatus{}, err
	}
	url := plan.outputURL(Assignment{IP: ap.Addr().String(), Port: int(ap.Port())}) + "&pace=0"
	a, err := addr.Parse(url)
	if err != nil {
		return TestStatus{}, err
	}
	var cfg media.Config
	if m.media != nil {
		cfg = *m.media
	}
	out, err := media.NewOutput(a, cfg)
	if err != nil {
		return TestStatus{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	m.stopTest()
	ctx, cancel := context.WithTimeout(m.ctx, time.Duration(req.Minutes)*time.Minute)
	s := &testSender{cancel: cancel, status: TestStatus{Active: true, Group: ap.String(), URL: url, Kbps: req.Kbps, Until: time.Now().Add(time.Duration(req.Minutes) * time.Minute).Unix()}}
	m.testMu.Lock()
	m.test = s
	m.testMu.Unlock()
	m.log.Info("sending the test group", "group", ap.String(), "kbps", req.Kbps, "minutes", req.Minutes)
	ch := make(chan []byte, 64)
	go func() {
		err := out.Run(ctx, ch)
		m.testMu.Lock()
		if err != nil && ctx.Err() == nil {
			s.status.Error = err.Error()
		}
		m.testMu.Unlock()
		cancel()
	}()
	go m.generate(ctx, s, req.Kbps, ch)
	return m.testStatus(), nil
}

func (m *Module) stopTest() {
	m.testMu.Lock()
	s := m.test
	if s != nil {
		s.status.Active = false
	}
	m.testMu.Unlock()
	if s != nil {
		s.cancel()
	}
}

// generate writes the test stream at the given rate: PSI every 100 ms, SDT every second, the rest numbered data.
func (m *Module) generate(ctx context.Context, s *testSender, kbps int, ch chan<- []byte) {
	defer func() {
		m.testMu.Lock()
		s.status.Active = false
		m.testMu.Unlock()
		m.log.Info("test group stopped", "group", s.status.Group)
	}()
	var patCC, pmtCC, sdtCC, dataCC byte
	pat := ts.BuildPAT(1, 0, testServiceID, testPMTPID)
	pmt := ts.BuildPMT(ts.PMT{Program: testServiceID, PCRPID: 0x1FFF, Streams: []ts.ESInfo{{StreamType: 0x06, PID: testDataPID}}})
	host, _ := os.Hostname()
	sdt := ts.BuildSDT(1, 1, testServiceID, host, testName)
	perSecond := float64(kbps) * 1000 / (8 * ts.PacketSize)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	var seq uint64
	var owed float64
	var last time.Time
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			var batch []byte
			if n%10 == 0 {
				for _, p := range ts.SectionPackets(ts.PIDPAT, pat, &patCC) {
					batch = append(batch, p...)
				}
				for _, p := range ts.SectionPackets(testPMTPID, pmt, &pmtCC) {
					batch = append(batch, p...)
				}
			}
			if n%100 == 0 {
				for _, p := range ts.SectionPackets(ts.PIDSDT, sdt, &sdtCC) {
					batch = append(batch, p...)
				}
			}
			n++
			if !last.IsZero() {
				owed += perSecond * now.Sub(last).Seconds()
			}
			last = now
			for ; owed >= 1; owed-- {
				batch = append(batch, testPacket(seq, now, &dataCC)...)
				seq++
			}
			select {
			case ch <- batch:
				m.testMu.Lock()
				s.status.Packets = seq
				m.testMu.Unlock()
			case <-ctx.Done():
				return
			}
		}
	}
}

func testPacket(seq uint64, now time.Time, cc *byte) []byte {
	p := make([]byte, ts.PacketSize)
	p[0], p[1], p[2], p[3] = ts.SyncByte, byte(testDataPID>>8), byte(testDataPID&0xFF), 0x10|*cc&0x0F
	*cc = (*cc + 1) & 0x0F
	i := 4 + copy(p[4:], testMagic)
	binary.BigEndian.PutUint64(p[i:], seq)
	binary.BigEndian.PutUint64(p[i+8:], uint64(now.UnixNano()))
	for j := i + 16; j < len(p); j++ {
		p[j] = 0xFF
	}
	return p
}

// check listens to a group and reports what arrived.
func (m *Module) check(ctx context.Context, req CheckRequest) (CheckResult, error) {
	ap, err := parseGroup(req.Group)
	if err != nil {
		return CheckResult{}, err
	}
	wait := defaultListen
	if req.Seconds != 0 {
		wait = time.Duration(req.Seconds) * time.Second
	}
	if wait < time.Second || wait > maxListen {
		return CheckResult{}, fmt.Errorf("%w: listen 1-%d seconds", ErrInvalid, int(maxListen.Seconds()))
	}
	iface := strings.TrimSpace(req.Interface)
	if iface == "" {
		m.mu.Lock()
		iface = m.plan.Interface
		m.mu.Unlock()
	}
	select {
	case m.listeners <- struct{}{}:
		defer func() { <-m.listeners }()
	default:
		return CheckResult{}, fmt.Errorf("%w: %d checks are already running", ErrTaken, maxListeners)
	}
	conn, err := media.ListenUDP(addr.UDP{Interface: iface, IP: net.IP(ap.Addr().AsSlice()), Port: int(ap.Port())})
	if err != nil {
		return CheckResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	go func() { <-ctx.Done(); conn.Close() }()
	return listen(ctx, conn, ap.String(), iface), nil
}

// datagramReader is the part of a UDP socket listen reads; tests feed it directly.
type datagramReader interface {
	ReadFromUDP(b []byte) (int, *net.UDPAddr, error)
}

func listen(ctx context.Context, conn datagramReader, group, iface string) CheckResult {
	res := CheckResult{Group: group, Interface: iface, FirstMs: -1, Sources: []string{}}
	start := time.Now()
	sources := map[string]bool{}
	an := ts.NewAnalyzer(0)
	var align media.Aligner
	var sdtAsm, nitAsm ts.Assembler
	var bytesIn uint64
	var count TestCount
	var lastSeq uint64
	var seen bool
	var delays []time.Duration
	buf := make([]byte, 65536)
	onPacket := func(p []byte) {
		res.Packets++
		an.Feed(p)
		switch ts.PID(p) {
		case ts.PIDSDT:
			for _, sec := range sdtAsm.Push(p) {
				if name, provider, ok := sdtService(sec); ok {
					res.Service, res.Provider = name, provider
				}
			}
		case ts.PIDNIT:
			for _, sec := range nitAsm.Push(p) {
				if lcn := nitLCN(sec); lcn > 0 {
					res.LCN = lcn
				}
			}
		case testDataPID:
			body := p[4:]
			if !bytes.HasPrefix(body, testMagic) {
				return
			}
			seq := binary.BigEndian.Uint64(body[len(testMagic):])
			sent := int64(binary.BigEndian.Uint64(body[len(testMagic)+8:]))
			count.Received++
			if seen && seq > lastSeq+1 {
				count.Lost += seq - lastSeq - 1
			}
			if !seen || seq > lastSeq {
				lastSeq, seen = seq, true
			}
			if count.Received%64 == 1 {
				delays = append(delays, time.Since(time.Unix(0, sent)))
			}
		}
	}
	onChunk := func(c []byte) {
		for ; len(c) >= ts.PacketSize; c = c[ts.PacketSize:] {
			if c[0] == ts.SyncByte {
				onPacket(c[:ts.PacketSize])
			}
		}
	}
	for ctx.Err() == nil {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		if res.FirstMs < 0 {
			res.FirstMs = int(time.Since(start).Milliseconds())
		}
		res.Datagrams++
		bytesIn += uint64(n)
		if from != nil && len(sources) < 16 {
			sources[from.IP.String()] = true
		}
		payload := buf[:n]
		if n > 0 && payload[0] != ts.SyncByte {
			if rtp := media.RTPPayload(payload); rtp != nil {
				payload, res.RTP = rtp, true
			}
		}
		// A datagram of whole packets (the usual 7) is read as it is; anything else goes through the aligner.
		if len(payload)%ts.PacketSize == 0 && len(payload) > 0 && payload[0] == ts.SyncByte {
			onChunk(payload)
		} else {
			align.Write(payload, onChunk)
		}
	}
	elapsed := time.Since(start)
	res.Seconds = float64(elapsed.Milliseconds()) / 1000
	if elapsed > 0 {
		res.Kbps = int(float64(bytesIn) * 8 / elapsed.Seconds() / 1000)
	}
	res.CCErrors = an.Stats.CCErrors
	for s := range sources {
		res.Sources = append(res.Sources, s)
	}
	sort.Strings(res.Sources)
	if prog := an.Current(); prog != nil {
		for _, s := range prog.Streams {
			d := string(s.Kind)
			if s.Codec != "" && s.Codec != d {
				d += " " + s.Codec
			}
			if s.Lang != "" {
				d += " (" + s.Lang + ")"
			}
			res.Streams = append(res.Streams, d)
		}
	}
	if count.Received > 0 {
		total := count.Received + count.Lost
		count.LossPct = float64(int(float64(count.Lost)/float64(total)*10000)) / 100
		if len(delays) > 0 {
			sort.Slice(delays, func(i, j int) bool { return delays[i] < delays[j] })
			count.DelayMs = int(delays[len(delays)/2].Milliseconds())
		}
		res.Test = &count
	}
	return res
}

// sdtService reads the first service's name and provider from an SDT section.
func sdtService(sec []byte) (name, provider string, ok bool) {
	if len(sec) < 15 || sec[0] != 0x42 {
		return "", "", false
	}
	end := len(sec) - 4
	for i := 11; i+5 <= end; {
		dlen := int(sec[i+3]&0x0F)<<8 | int(sec[i+4])
		d := sec[i+5:]
		if dlen > len(d) || i+5+dlen > end {
			return "", "", false
		}
		d = d[:dlen]
		for len(d) >= 2 {
			tag, l := d[0], int(d[1])
			if 2+l > len(d) {
				break
			}
			body := d[2 : 2+l]
			if tag == 0x48 && len(body) >= 2 {
				pl := int(body[1])
				if 2+pl < len(body) {
					provider = string(body[2 : 2+pl])
					nl := int(body[2+pl])
					if 3+pl+nl <= len(body) {
						return string(body[3+pl : 3+pl+nl]), provider, true
					}
				}
			}
			d = d[2+l:]
		}
		i += 5 + dlen
	}
	return "", "", false
}

// nitLCN reads the first logical channel number (descriptor 0x83) of a NIT section.
func nitLCN(sec []byte) int {
	if len(sec) < 16 || sec[0] != 0x40 {
		return 0
	}
	end := len(sec) - 4
	i := 10 + (int(sec[8]&0x0F)<<8 | int(sec[9]))
	if i+2 > end {
		return 0
	}
	i += 2
	for i+6 <= end {
		tlen := int(sec[i+4]&0x0F)<<8 | int(sec[i+5])
		d := sec[i+6:]
		if tlen > len(d) {
			return 0
		}
		d = d[:tlen]
		for len(d) >= 2 {
			tag, l := d[0], int(d[1])
			if 2+l > len(d) {
				break
			}
			if tag == 0x83 && l >= 4 {
				return int(d[4]&0x03)<<8 | int(d[5])
			}
			d = d[2+l:]
		}
		i += 6 + tlen
	}
	return 0
}
