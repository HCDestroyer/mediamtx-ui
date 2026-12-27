package media

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nodo/agent/internal/addr"
	"nodo/agent/internal/ts"
)

// ---- http ----

type httpInput struct{ url string }

func newHTTPInput(a addr.Address) (Input, error) { return &httpInput{url: a.WithoutOptions()}, nil }

func (in *httpInput) Run(ctx context.Context, emit func([]byte)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "nodo-agent")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("%s: %w", Redact(in.url), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", Redact(in.url), resp.Status)
	}
	var align Aligner
	buf := make([]byte, 64*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			align.Write(buf[:n], emit)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("%s: %w", Redact(in.url), err)
		}
	}
}

// ---- file ----

type fileInput struct {
	path string
	kbps int
}

func newFileInput(a addr.Address) (Input, error) {
	kbps, err := a.Int("rate", 4000)
	if err != nil {
		return nil, err
	}
	if kbps < 100 {
		return nil, fmt.Errorf("rate must be at least 100 kbps")
	}
	return &fileInput{path: strings.TrimPrefix(a.Rest, "/"), kbps: kbps}, nil
}

// loopCounters numbers the packets of a file on from one turn to the next: the jump of its counters is of the loop, not
// a loss, and it must not be counted as one.
type loopCounters struct {
	last  map[uint16]byte // counter of the last packet sent, by PID
	shift map[uint16]byte // what this turn adds, by PID
}

func (c *loopCounters) restart() { c.shift = map[uint16]byte{} }

func (c *loopCounters) number(chunk []byte) {
	for off := 0; off+ts.PacketSize <= len(chunk); off += ts.PacketSize {
		p := chunk[off : off+ts.PacketSize]
		pid := uint16(p[1]&0x1F)<<8 | uint16(p[2])
		if p[0] != ts.SyncByte || pid == 0x1FFF {
			continue
		}
		shift, known := c.shift[pid]
		if !known {
			if last, played := c.last[pid]; played {
				shift = last + p[3]>>4&1 - p[3]&0x0F // a packet without payload repeats the counter
			}
			c.shift[pid] = shift
		}
		cc := (p[3] + shift) & 0x0F
		p[3] = p[3]&0xF0 | cc
		c.last[pid] = cc
	}
}

// Run plays the file in a loop at a constant rate: a stand-in for a live source. It is read as it plays, so its length
// does not matter.
func (in *fileInput) Run(ctx context.Context, emit func([]byte)) error {
	path := in.path
	if !strings.HasPrefix(path, "/") && filepath.VolumeName(path) == "" {
		path = "/" + path // file:///abs/path keeps its leading slash
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() < ts.PacketSize*3 {
		return fmt.Errorf("%s is too short to be a transport stream", path)
	}
	const batch = 7 * ts.PacketSize
	interval := time.Duration(float64(batch*8) / float64(in.kbps*1000) * float64(time.Second))
	next := time.Now()
	var align Aligner
	counters := loopCounters{last: map[uint16]byte{}, shift: map[uint16]byte{}}
	send := func(chunk []byte) {
		counters.number(chunk)
		emit(chunk)
	}
	r := bufio.NewReaderSize(f, 200*batch)
	buf := make([]byte, batch)
	for round := 0; ; { // what is left of a batch at the end of the file goes out before starting again
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			round += n
			align.Write(buf[:n], send)
			next = next.Add(interval * time.Duration(n) / batch)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Until(next)):
			}
		}
		switch {
		case err == nil:
		case !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF):
			return fmt.Errorf("%s: %w", path, err)
		case round == 0:
			return fmt.Errorf("%s has nothing left to play", path) // it was emptied while it played
		default:
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			r.Reset(f)
			// The last packets, too few for the aligner to be sure of them, go before the new turn; a cut one is dropped.
			if rest := align.buf[:len(align.buf)/ts.PacketSize*ts.PacketSize]; len(rest) > 0 && rest[0] == ts.SyncByte {
				send(rest)
			}
			align = Aligner{}
			round = 0
			counters.restart()
		}
	}
}

// fileOutput appends the stream to a file; it exists for diagnostics and tests.
type fileOutput struct{ path string }

func newFileOutput(a addr.Address) (Output, error) {
	p := a.Rest
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return &fileOutput{path: p}, nil
}

func (o *fileOutput) Run(ctx context.Context, in <-chan []byte) error {
	f, err := os.OpenFile(o.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		select {
		case <-ctx.Done():
			return nil
		case batch, ok := <-in:
			if !ok {
				return nil
			}
			if _, err := f.Write(batch); err != nil {
				return err
			}
		}
	}
}
