package restream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/media"
)

// What is wrong with a destination or a broadcast, for the panel to say in words.
const (
	codeRejected    = "rejected"    // the platform answered and did not take the video: usually the key
	codeUnreachable = "unreachable" // no answer from the server
	codeDNS         = "dns"         // the server's name does not exist
	codeDropped     = "dropped"     // it was going out and the connection was cut
	codeSlow        = "slow"        // the connection does not take the bitrate
	codeStalled     = "stalled"     // connected, but nothing goes through
	codeFFmpeg      = "ffmpeg"      // FFmpeg is missing or does not start
	codeSignal      = "signal"      // the channel brings nothing
	codeStopped     = "stopped"     // the channel is stopped, or does not exist
	codeNoVideo     = "novideo"     // the channel has no picture
	codeEncoder     = "encoder"     // the conversion failed
	codeAccount     = "account"     // the platform no longer accepts the connected account
	codeAPI         = "api"         // the platform refused to open the live video
	codeQuota       = "quota"       // the platform takes no more requests today
)

// States of a destination.
const (
	pushOff        = "off"
	pushBusy       = "busy"       // another broadcast is using it
	pushWaiting    = "waiting"    // nothing to send yet
	pushConnecting = "connecting" //
	pushLive       = "live"
	pushRetrying   = "retrying"
)

// PushView is how one destination is doing.
type PushView struct {
	State   string     `json:"state"`
	Since   *time.Time `json:"since,omitempty"` // on the air since
	Kbps    int        `json:"kbps,omitempty"`
	Bytes   int64      `json:"bytes,omitempty"`
	Retries int        `json:"retries,omitempty"`
	Error   string     `json:"error,omitempty"`
	Detail  string     `json:"detail,omitempty"`
	NextTry *time.Time `json:"nextTry,omitempty"`
}

// tally is what a destination did in a session, for the history.
type tally struct {
	Seconds int64  `json:"seconds"`
	Bytes   int64  `json:"bytes"`
	Retries int    `json:"retries"`
	Error   string `json:"error,omitempty"`
}

// pusher sends a broadcast to one destination, and connects again for as long as it takes.
type pusher struct {
	ffmpeg string
	dest   string // the destination's id
	fan    *fan
	hold   func() bool // takes the destination for itself; false while another broadcast has it
	free   func()
	// address says where to send to now: a platform that is connected gives a new address for each live video.
	address func(ctx context.Context) (Destination, error)
	// quality and made are what it was started for: another is needed when they change.
	quality Quality
	made    Destination

	cancel context.CancelFunc
	done   chan struct{}

	mu    sync.Mutex
	view  PushView
	meter meter
	total tally
	liveT time.Time
	kick  context.CancelFunc // ends the connection in progress
}

func newPusher(ffmpeg, dest string, f *fan, hold func() bool, free func()) *pusher {
	return &pusher{ffmpeg: ffmpeg, dest: dest, fan: f, hold: hold, free: free, done: make(chan struct{}), view: PushView{State: pushWaiting}}
}

func (p *pusher) start(ctx context.Context) {
	ctx, p.cancel = context.WithCancel(ctx)
	go func() {
		defer close(p.done)
		p.run(ctx)
	}()
}

// reconnect drops the connection to begin a new one: the video changed in a way the open one cannot follow.
func (p *pusher) reconnect() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.kick != nil {
		p.kick()
	}
}

func (p *pusher) snapshot(now time.Time) PushView {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.view
	v.Bytes, v.Retries = p.total.Bytes, p.total.Retries
	if v.State == pushLive {
		v.Kbps = p.meter.kbps(now)
	}
	return v
}

func (p *pusher) tally(now time.Time) tally {
	p.mu.Lock()
	defer p.mu.Unlock()
	t := p.total
	if !p.liveT.IsZero() {
		t.Seconds += int64(now.Sub(p.liveT).Seconds())
	}
	return t
}

func (p *pusher) set(state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.view.State, p.view.NextTry = state, nil
	if state != pushLive {
		p.view.Since = nil
	}
}

// offAir closes the count of a time on the air.
func (p *pusher) offAir() (lasted time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.liveT.IsZero() {
		lasted = time.Since(p.liveT)
		p.total.Seconds += int64(lasted.Seconds())
		p.liveT = time.Time{}
	}
	p.view.Since, p.kick = nil, nil
	return lasted
}

func (p *pusher) failed(code, detail string, next time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.view.State, p.view.Error, p.view.Detail, p.view.NextTry = pushRetrying, code, detail, &next
	p.total.Retries++
	p.total.Error = code
}

// waits between tries: a platform that just cut is given a moment, one that is down is not hammered.
var pushWaits = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second, time.Minute}

func (p *pusher) run(ctx context.Context) {
	for !p.hold() {
		p.set(pushBusy)
		if !sleep(ctx, time.Second) {
			return
		}
	}
	defer p.free()
	fails := 0
	for ctx.Err() == nil {
		// Nothing connects until there is something to send: platforms cut a connection that stays quiet.
		if time.Since(p.fan.lastAt()) > 3*time.Second {
			p.set(pushWaiting)
			if !sleep(ctx, 300*time.Millisecond) {
				return
			}
			continue
		}
		p.set(pushConnecting)
		var code, detail string
		if d, err := p.address(ctx); err != nil {
			f := fault{code: codeAPI, detail: err.Error()}
			errors.As(err, &f)
			code, detail = f.code, f.detail
		} else {
			code, detail = p.send(ctx, d)
		}
		lasted := p.offAir()
		if ctx.Err() != nil {
			return
		}
		if code == "" { // asked to connect again
			continue
		}
		if lasted > time.Minute {
			fails = 0
		}
		wait := pushWaits[min(fails, len(pushWaits)-1)]
		fails++
		p.failed(code, detail, time.Now().Add(wait))
		if !sleep(ctx, wait) {
			return
		}
	}
}

// sleep waits; false when the context ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// How long a connection may go without sending before it is started again.
const (
	pushStall = 20 * time.Second
	pushFirst = 40 * time.Second
)

// send keeps one connection until it ends, and says why it did. An empty code is one ended on purpose.
func (p *pusher) send(parent context.Context, d Destination) (code, detail string) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	p.mu.Lock()
	p.kick, p.meter = cancel, meter{}
	p.mu.Unlock()

	cmd := exec.Command(p.ffmpeg, pushArgs(d)...)
	stderr := &tail{max: 8 << 10}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return codeFFmpeg, err.Error()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return codeFFmpeg, err.Error()
	}
	if err := cmd.Start(); err != nil {
		return codeFFmpeg, err.Error()
	}
	why := "" // why it is being ended from here
	var whyMu sync.Mutex
	end := func(reason string) {
		whyMu.Lock()
		if why == "" {
			why = reason
		}
		whyMu.Unlock()
		cancel()
	}
	sub := p.fan.subscribe(func() { end(codeSlow) })
	defer p.fan.leave(sub)

	moved := make(chan struct{}, 1) // the video goes on
	var readers sync.WaitGroup
	readers.Go(func() { p.progress(stdout, moved) })
	go func() { // what is sent; it ends when the program does, because the pipe closes
		for {
			b, ok := sub.q.pop(ctx)
			if !ok {
				break
			}
			if _, err := stdin.Write(b); err != nil {
				return
			}
		}
		_ = stdin.Close() // FFmpeg says goodbye to the platform
	}()
	exited := make(chan struct{})
	go func() {
		readers.Wait()
		_ = cmd.Wait()
		close(exited)
	}()

	began, last, wasLive, alone := time.Now(), time.Now(), false, false
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for running := true; running; {
		select {
		case <-exited:
			running, alone = false, true
		case <-moved:
			last, wasLive = time.Now(), true
		case <-tick.C:
			quiet := time.Since(p.fan.lastAt()) > 5*time.Second // nothing to send: not the destination's fault
			switch {
			case quiet:
				last = time.Now()
			case wasLive && time.Since(last) > pushStall:
				end(codeStalled)
			case !wasLive && time.Since(began) > pushFirst && time.Since(last) > pushStall:
				end(codeUnreachable)
			}
		case <-ctx.Done():
			// Time to close the connection properly; one that is stuck is cut.
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
				_ = cmd.Process.Kill()
				<-exited
			}
			running = false
		}
	}
	whyMu.Lock()
	defer whyMu.Unlock()
	if why != "" || !alone {
		return why, "" // ended from here: a fault that was seen, or on purpose
	}
	text := d.mask(stderr.String())
	return classify(text, wasLive), lastLine(text)
}

// progress reads what FFmpeg says of its work: how much went out.
func (p *pusher) progress(r io.Reader, moved chan<- struct{}) {
	var size, seen int64
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		k, v, _ := strings.Cut(strings.TrimSpace(lines.Text()), "=")
		switch k {
		case "total_size":
			size, _ = strconv.ParseInt(v, 10, 64)
		case "progress":
			if size <= seen {
				continue
			}
			now := time.Now()
			p.mu.Lock()
			if p.view.State != pushLive {
				p.liveT = now
				p.view = PushView{State: pushLive, Since: &now}
			}
			p.total.Bytes += size - seen
			p.meter.add(int(size-seen), now)
			p.mu.Unlock()
			seen = size
			select {
			case moved <- struct{}{}:
			default:
			}
		}
	}
	_, _ = io.Copy(io.Discard, r)
}

var (
	dnsRe     = regexp.MustCompile(`(?i)failed to resolve|name or service not known|temporary failure in name|no such host|name does not resolve`)
	networkRe = regexp.MustCompile(`(?i)connection refused|timed out|no route to host|network is unreachable|connection setup failure|connection to .* failed`)
	refusedRe = regexp.MustCompile(`(?i)server error|publish\.|badname|unauthorized|forbidden|authentication|access denied|operation not permitted|rejected|invalid stream`)
	cutRe     = regexp.MustCompile(`(?i)broken pipe|connection reset|end of file|input/output error|error writing|connection was broken|session has been closed`)
)

// classify tells what ended a connection from FFmpeg's words. Platforms do not say "wrong key": they close the
// connection as soon as they read it.
func classify(text string, wasLive bool) string {
	switch {
	case dnsRe.MatchString(text):
		return codeDNS
	case refusedRe.MatchString(text):
		return codeRejected
	case wasLive:
		return codeDropped
	case networkRe.MatchString(text):
		return codeUnreachable
	case cutRe.MatchString(text):
		return codeRejected
	}
	return codeUnreachable
}

// lastLine is the last thing FFmpeg said, without the part of it that said it.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	s := strings.TrimSpace(lines[len(lines)-1])
	for strings.HasPrefix(s, "[") {
		i := strings.Index(s, "] ")
		if i < 0 {
			break
		}
		s = s[i+2:]
	}
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}

// mask takes the destination's secrets out of a text.
func (d Destination) mask(s string) string {
	s = strings.ReplaceAll(s, d.address(), d.publicURL())
	// A key may carry its options after a question mark, and FFmpeg shows only the first part of it.
	key := strings.Trim(d.Key, "/")
	short, _, _ := strings.Cut(key, "?")
	for _, k := range []string{key, short} {
		if k != "" {
			s = strings.ReplaceAll(s, k, hidden)
		}
	}
	return media.Redact(s)
}
