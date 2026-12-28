package restream

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/media"
)

// SRT goes out by the agent itself: the FFmpeg of many systems (Ubuntu 20.04's, for one) comes without SRT, and here a
// connection that is lost is known in seconds. Only the odd ones, where the destination calls, are left to FFmpeg.

// ownSRT says whether the agent sends to the destination by itself.
func (d Destination) ownSRT() bool {
	u, err := url.Parse(d.URL)
	if err != nil || !strings.EqualFold(u.Scheme, "srt") || u.Hostname() == "" {
		return false
	}
	mode := u.Query().Get("mode")
	return mode == "" || mode == "caller"
}

// srtRepair is how much what is sent again may add to a stream, in percent. SRT's own 25 cannot make up for half a second
// without network before its delay runs out; twice that can, and a poor uplink still does not drown in repeats.
const srtRepair = 50

// srtAddress is the destination's address in the agent's words. What people paste may have the delays in microseconds,
// as OBS and FFmpeg write them: over the most the agent takes, that is what they are.
func (d Destination) srtAddress() (addr.Address, error) {
	u, err := url.Parse(d.URL)
	if err != nil {
		return addr.Address{}, err
	}
	a := addr.Address{Scheme: "srt", Rest: u.Host, Options: map[string]string{"mode": "caller", "oheadbw": strconv.Itoa(srtRepair)}}
	q := u.Query()
	for _, k := range []string{"passphrase", "pbkeylen", "streamid"} {
		if v := q.Get(k); v != "" {
			a.Options[k] = v
		}
	}
	latency := 1000
	for _, k := range []string{"latency", "rcvlatency", "peerlatency"} {
		n, err := strconv.Atoi(q.Get(k))
		if err != nil || n <= 0 {
			continue
		}
		if n > 30000 {
			n /= 1000
		}
		latency = min(max(n, 20), 30000)
		break
	}
	a.Options["latency"] = strconv.Itoa(latency)
	return a, nil
}

// sendSRT keeps one connection until it ends, and says why it did, as send does.
func (p *pusher) sendSRT(parent context.Context, d Destination) (code, detail string) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	p.mu.Lock()
	p.kick, p.meter = func() { cancel(nil) }, meter{}
	p.mu.Unlock()
	a, err := d.srtAddress()
	if err != nil {
		return codeUnreachable, err.Error()
	}
	out, err := media.NewOutput(a, media.Config{})
	if err != nil {
		return codeRejected, d.mask(err.Error())
	}
	sub := p.fan.subscribe(func() { cancel(fault{code: codeSlow}) })
	defer p.fan.leave(sub)

	in := make(chan []byte) // taken only once there is a connection
	fed := make(chan struct{})
	defer func() { cancel(nil); <-fed }() // nothing is counted once it is over
	go func() {
		defer close(fed)
		var align media.Aligner
		defer close(in)
		for {
			b, ok := sub.q.pop(ctx)
			if !ok {
				return
			}
			align.Write(b, func(b []byte) {
				select {
				case in <- append([]byte(nil), b...):
					p.went(len(b))
				case <-ctx.Done():
				}
			})
		}
	}()
	err = out.Run(ctx, in)
	p.mu.Lock()
	live := p.view.State == pushLive
	p.mu.Unlock()
	if why, ok := context.Cause(ctx).(fault); ok {
		return why.code, why.detail
	}
	if ctx.Err() != nil {
		return "", "" // on purpose
	}
	if err == nil {
		err = fmt.Errorf("the connection was closed")
	}
	text := d.mask(err.Error())
	return classify(text, live), lastLine(text)
}

// went counts what was sent; the first of it puts the destination on the air.
func (p *pusher) went(n int) {
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.view.State != pushLive {
		p.liveT = now
		p.view = PushView{State: pushLive, Since: &now}
	}
	p.total.Bytes += int64(n)
	p.meter.add(n, now)
}
