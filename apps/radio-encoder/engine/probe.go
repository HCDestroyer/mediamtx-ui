package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Probe steps, in order.
const (
	StepDNS      = "dns"      // the server's name
	StepConnect  = "connect"  // TCP, TLS or the SRT handshake
	StepPassword = "password" // the station takes the password
	StepSpeed    = "speed"    // how fast the booth can send there
)

// ProbeStep is one step of a probe.
type ProbeStep struct {
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"` // the server cannot answer it (not Nodo Radio)
	Ms      int64  `json:"ms"`
	Error   string `json:"error,omitempty"`
}

// ProbeResult is what a probe found.
type ProbeResult struct {
	Output string      `json:"output"`
	Steps  []ProbeStep `json:"steps"`
	RTTms  float64     `json:"rttMs"`            // round trip to the server
	UpKbps int         `json:"upKbps,omitempty"` // what the server got per second in the speed test
	Need   int         `json:"needKbps"`         // what this output sends
}

// Probe tests an output's way to its server without going on the air: the name, the connection, the password and,
// when speed > 0, the upload for that long. Nodo Radio answers the password and the speed test (POST /nodo/check
// and SRT "check:"); another server only the first two.
func Probe(ctx context.Context, o Output, speed time.Duration) ProbeResult {
	res := ProbeResult{Output: o.ID, Need: o.Kbps}
	t, err := parseTarget(o.URL)
	add := func(id string, began time.Time, err error) bool {
		s := ProbeStep{ID: id, OK: err == nil, Ms: time.Since(began).Milliseconds()}
		if errors.Is(err, errSkipped) {
			s.OK, s.Skipped = false, true
		} else if err != nil {
			s.Error = err.Error()
		}
		res.Steps = append(res.Steps, s)
		return err == nil
	}
	if err != nil {
		add(StepDNS, time.Now(), err)
		return res
	}
	host, _, _ := net.SplitHostPort(t.host)
	began := time.Now()
	if net.ParseIP(host) == nil {
		ctx, cancel := context.WithTimeout(ctx, dialTimeout)
		_, err = net.DefaultResolver.LookupHost(ctx, host)
		cancel()
	}
	if !add(StepDNS, began, err) {
		return res
	}
	if t.kind == "srt" {
		probeSRT(ctx, t, speed, &res, add)
	} else {
		probeIcecast(ctx, t, speed, &res, add)
	}
	return res
}

var errSkipped = errors.New("this server does not answer it")

// probeMax is the most a speed test sends: under what Nodo Radio reads of one (64 MiB), so on a fast link the test
// ends by itself instead of the server closing on it.
const probeMax = 48 << 20

func probeIcecast(ctx context.Context, t target, speed time.Duration, res *ProbeResult, add func(string, time.Time, error) bool) {
	began := time.Now()
	c, err := dial(ctx, t)
	if !add(StepConnect, began, err) {
		return
	}
	res.RTTms = float64(time.Since(began).Microseconds()) / 1000
	if t.tls {
		res.RTTms /= 2 // TCP and TLS: two round trips
	}
	c.Close()
	began = time.Now()
	_, err = postCheck(ctx, t, nil)
	if !add(StepPassword, began, err) || speed <= 0 {
		return
	}
	began = time.Now()
	pr, pw := io.Pipe()
	go func() {
		junk := make([]byte, 32<<10)
		end := time.Now().Add(speed)
		for sent := 0; sent < probeMax && time.Now().Before(end) && ctx.Err() == nil; sent += len(junk) {
			if _, err := pw.Write(junk); err != nil {
				return
			}
		}
		pw.Close()
	}()
	a, err := postCheck(ctx, t, pr)
	pr.Close()
	if err == nil && a.Millis > 0 {
		res.UpKbps = int(a.Bytes * 8 / a.Millis)
	}
	add(StepSpeed, began, err)
}

type checkAnswer struct {
	Bytes  int64 `json:"bytes"`
	Millis int64 `json:"ms"`
}

// postCheck asks Nodo Radio's /nodo/check, with a body for the speed test.
func postCheck(ctx context.Context, t target, body io.Reader) (checkAnswer, error) {
	scheme := "http"
	if t.tls {
		scheme = "https"
	}
	u := scheme + "://" + t.host + "/nodo/check?mount=" + url.QueryEscape(strings.TrimPrefix(t.mount, "/"))
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return checkAnswer{}, err
	}
	req.SetBasicAuth(t.user, t.password)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return checkAnswer{}, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusOK:
		var a checkAnswer
		err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&a)
		return a, err
	case res.StatusCode == http.StatusUnauthorized:
		return checkAnswer{}, errRefused{"the server refused the password"}
	case res.StatusCode == http.StatusTooManyRequests:
		return checkAnswer{}, errRefused{"too many wrong passwords: the server waits a minute"}
	case res.StatusCode == http.StatusNotFound && res.Header.Get("Server") == "Nodo Radio":
		return checkAnswer{}, errRefused{"the server has no such station"}
	default:
		return checkAnswer{}, errSkipped
	}
}

func probeSRT(ctx context.Context, t target, speed time.Duration, res *ProbeResult, add func(string, time.Time, error) bool) {
	ct := t
	ct.streamID = "check:" + strings.TrimPrefix(t.streamID, "publish:")
	began := time.Now()
	l, err := dialSRT(ct)
	var refused errRefused
	if errors.As(err, &refused) {
		add(StepConnect, began, nil)
		add(StepPassword, began, err)
		return
	}
	if !add(StepConnect, began, err) {
		return
	}
	c := l.(*srtLink).c
	defer c.Close()
	res.RTTms = float64(time.Since(began).Microseconds()) / 2000 // the handshake takes two round trips
	add(StepPassword, began, nil)
	if speed <= 0 {
		return
	}
	began = time.Now()
	type mark struct {
		n  int64
		at time.Time
	}
	marks := make(chan mark, 256)
	go func() {
		defer close(marks)
		r := bufio.NewReader(c)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if n, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64); err == nil {
				marks <- mark{n, time.Now()}
			}
		}
	}()
	junk := make([]byte, 7*tsPacket)
	end := time.Now().Add(speed)
	var werr error
	for sent := 0; sent < probeMax && time.Now().Before(end) && ctx.Err() == nil; sent += len(junk) {
		if _, werr = c.Write(junk); werr != nil {
			break
		}
	}
	var first, last mark
	wait := time.After(time.Second) // the server's last counts
collect:
	for {
		select {
		case m, ok := <-marks:
			if !ok {
				break collect
			}
			if first.at.IsZero() && m.n > 0 {
				first = m
			}
			if m.n > last.n {
				last = m
			}
		case <-wait:
			break collect
		}
	}
	// SRT's own round trip is not used here: it starts at 100 ms, settles slowly, and under a test at full speed
	// it measures the queue. The handshake's is the link's.
	// From the first count that had something to the last: or, with one count only (all of it came within one
	// tick), from when the booth began to send.
	from := first
	if last.n == first.n {
		from = mark{0, began}
	}
	if d := last.at.Sub(from.at).Milliseconds(); d > 0 && last.n > from.n {
		res.UpKbps = int((last.n - from.n) * 8 / d)
		werr = nil // the server counted it: a connection it ended at its limit is no failure
	} else if werr == nil {
		werr = errors.New("the server got nothing of the test")
	}
	if werr != nil {
		werr = fmt.Errorf("the speed test failed: %w", werr)
	}
	add(StepSpeed, began, werr)
}
