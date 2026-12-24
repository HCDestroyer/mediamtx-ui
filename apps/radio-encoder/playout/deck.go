package playout

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	chunkFrames = 4096
	// stuckAfter is how many seconds a deck may keep the station waiting before the next track takes its place.
	stuckAfter = 5
)

// deck plays one track: its FFmpeg decodes ahead into a buffer, and the player takes frames from it as the clock
// asks. A deck that has not decoded enough yet gives silence instead of making the station wait.
type deck struct {
	t             Track
	savedItem               // what it is besides a file: a spot, an event's
	minute        string    // the minute of its event
	began         time.Time // when it gave its first sound
	off           bool      // nothing was on the air during some of it
	full          float64   // where it ends unless it is cut
	in, out, mix  float64   // seconds in the file
	gain          float32
	pos           float64 // seconds in the file of the next frame
	fadeAt, fadeN float64 // a fade to silence from fadeAt over fadeN seconds; fadeN 0 is none
	chunks        chan []float32
	pending       []float32
	eof           bool
	cancel        context.CancelFunc
	sounding      bool  // its turn came: it is mixed into the station
	given         int64 // frames it gave; its title goes out with the first ones
	announced     bool
	starved       int     // frames of silence since it last gave any
	heard         heardOf // what another station says of itself
	mu            sync.Mutex
	err           string // FFmpeg's last words, when it could not decode the file
}

// openDeck starts decoding a track from start seconds (its cue-in, or where it was left).
func openDeck(ctx context.Context, wg *sync.WaitGroup, ffmpeg string, t Track, start float64) *deck {
	in, out, mix := t.points()
	if start < in || start >= out { // out: its marks changed since it was left there
		start = in
	}
	d := &deck{t: t, in: in, out: out, full: out, mix: mix, pos: start, gain: float32(math.Pow(10, t.gainDB()/20)),
		chunks: make(chan []float32, 64)}
	ctx, d.cancel = context.WithCancel(ctx)
	wg.Add(1)
	go func() {
		defer wg.Done()
		d.decode(ctx, ffmpeg, start)
	}()
	return d
}

func (d *deck) decode(ctx context.Context, ffmpeg string, start float64) {
	defer close(d.chunks)
	cmd := exec.CommandContext(ctx, ffmpeg, decodeArgs(d.t.Path, start)...)
	var relay *relayReader
	if d.t.Path == TimePath {
		cmd = timeCommand(ctx, ffmpeg, d.t.voice)
	} else if address, _, ok := relayURL(d.t.Path); ok {
		if own, _ := relayTrack(d.t.Path); own.Title != d.t.Title {
			d.heard.tellStation(d.t.Title)
			d.heard.named = true
		}
		relay = &relayReader{ctx: ctx, address: address, heard: &d.heard}
		cmd = relayCommand(ctx, ffmpeg, relay)
	}
	hideWindow(cmd)
	var stderr lastLine
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		d.setErr(err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		d.setErr(err.Error())
		return
	}
	defer func() {
		err := cmd.Wait()
		if ctx.Err() == nil && relay != nil && relay.err != nil {
			d.setErr(relay.err.Error())
		} else if ctx.Err() == nil && err != nil {
			d.setErr(stderr.String())
		}
	}()
	var r io.Reader = bufio.NewReaderSize(out, 64<<10)
	if d.t.Path == TimePath {
		r = sayReader(r, d.t.say)
		defer d.cancel() // before the wait: the rest of the voice's file is not needed
	}
	buf := make([]byte, chunkFrames*Channels*4)
	for {
		n, err := io.ReadFull(r, buf)
		n -= n % (4 * Channels)
		if n > 0 {
			c := make([]float32, n/4)
			for i := range c {
				c[i] = clean(math.Float32frombits(binary.LittleEndian.Uint32(buf[4*i:])))
			}
			select {
			case d.chunks <- c:
				d.heard.decoded.Add(int64(n / (4 * Channels)))
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// take adds up to frames frames of the deck into dst (interleaved, mixed in), with its gain and fade, and says
// how many it had ready.
func (d *deck) take(dst []float32, frames int) int {
	got := 0
	for got < frames && !d.eof {
		if len(d.pending) == 0 {
			select {
			case c, ok := <-d.chunks:
				if !ok {
					d.eof = true
					return got
				}
				d.pending, d.starved = c, 0
			default:
				if d.starved += frames - got; d.starved > stuckAfter*Rate {
					d.setErr("the file stopped answering")
					d.eof = true
				}
				return got // not decoded yet: silence for now
			}
		}
		n := min(frames-got, len(d.pending)/Channels)
		for i := range n {
			if d.pos >= d.out {
				d.eof = true
				return got
			}
			g := d.gain
			if d.fadeN > 0 && d.pos > d.fadeAt {
				g *= float32(math.Max(0, 1-(d.pos-d.fadeAt)/d.fadeN))
			}
			for c := range Channels {
				dst[(got+i)*Channels+c] += d.pending[i*Channels+c] * g
			}
			d.pos += 1.0 / Rate
		}
		d.pending = d.pending[n*Channels:]
		got += n
	}
	d.given += int64(got)
	return got
}

func (d *deck) setErr(s string) {
	d.mu.Lock()
	d.err = s
	d.mu.Unlock()
}

func (d *deck) error() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}

// lastLine keeps the last line a program wrote.
type lastLine struct {
	mu   sync.Mutex
	line string
}

func (l *lastLine) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			l.line = s
		}
	}
	return len(b), nil
}

func (l *lastLine) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}

// fadeOut fades the deck to silence over secs from where it is, and ends it there.
func (d *deck) fadeOut(secs float64) {
	secs = math.Max(secs, 0.05)
	d.fadeAt, d.fadeN = d.pos, secs
	if end := d.pos + secs; end < d.out {
		d.out = end
	}
}

// done says the deck has nothing more to give.
func (d *deck) done() bool { return d.eof || d.pos >= d.out }

func (d *deck) close() { d.cancel() }
