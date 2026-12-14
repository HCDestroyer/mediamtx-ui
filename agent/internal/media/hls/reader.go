package hls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"nodo/agent/internal/ts"
)

// Options configure a reader.
type Options struct {
	URL       string
	UserAgent string
	Header    http.Header // Referer, Cookie and the address's own headers, already validated
	// PickVariant chooses a rendition of a master playlist and returns its absolute URL. An unsupported error (a
	// rendition with separate audio) makes the caller fall back to FFmpeg.
	PickVariant func(text string, base *url.URL) (string, error)
	// Event receives notable events for the history (skipped segments, restarts of the playlist). Optional; it is
	// called at most once every eventEvery for the same kind, and its text never holds a URL.
	Event func(msg string)
}

// Stats describe the reader for the status page.
type Stats struct {
	MediaSequence   int64   `json:"mediaSequence"`
	TargetDuration  float64 `json:"targetDuration"`
	Segments        uint64  `json:"segments"`
	Skipped         uint64  `json:"skipped"`
	Retries         uint64  `json:"retries"`
	Discontinuities uint64  `json:"discontinuities"` // segments sent after a jump (skip, restart, origin mark)
	Reloads         uint64  `json:"reloads"`
	LastStatus      int     `json:"lastStatus,omitempty"`
	// LagSegments counts the segments of the playlist that are newer than the one being sent.
	LagSegments int `json:"lagSegments"`
	// Clock repairs (see pcrFix): discontinuity marks of the origin removed because the clock went on, PCRs a little
	// behind the previous one taken out, and PCRs added where the origin left them too far apart.
	StrayDiscontinuities uint64 `json:"strayDiscontinuities,omitempty"`
	PCRsDropped          uint64 `json:"pcrsDropped,omitempty"`
	PCRsAdded            uint64 `json:"pcrsAdded,omitempty"`
}

// tuning holds the reader's constants; tests shorten them.
type tuning struct {
	edgeSegments int           // start this many segments before the live end...
	edgeMin      time.Duration // ...and at least this far back
	minReload    time.Duration
	maxReload    time.Duration
	stallMin     time.Duration
	retryDelays  []time.Duration
	maxSegBytes  int64
	playlistTO   time.Duration
	maxSkipRun   int // segments skipped in a row before the reader gives up and reconnects
	eventEvery   time.Duration
}

var defaultTuning = tuning{
	edgeSegments: 3,
	edgeMin:      9 * time.Second,
	minReload:    500 * time.Millisecond,
	maxReload:    6 * time.Second,
	stallMin:     15 * time.Second,
	retryDelays:  []time.Duration{500 * time.Millisecond, time.Second},
	maxSegBytes:  32 << 20,
	playlistTO:   8 * time.Second,
	maxSkipRun:   5,
	eventEvery:   30 * time.Second,
}

// chunkSize is how much is sent at once while pacing a segment (the agent's usual batch).
const chunkSize = 64 * packetSize

// Reader reads one live HLS playlist. One Run at a time; a Reader can be run again after Run returns.
type Reader struct {
	o Options
	t tuning
	f *fetcher

	mediaURL string // the media playlist; equal to o.URL unless that is a master
	isMaster bool
	etag     string
	lastMo   string
	clock    time.Time // when the next segment is due, for pacing

	// Pacing by the stream's clock: pcrWall is when the PCR lastPCR (of pcrPID) was due.
	pcrPID  int
	havePCR bool
	lastPCR uint64
	pcrWall time.Time

	mu         sync.Mutex
	st         Stats
	lastEvents map[string]time.Time
}

// New builds a reader.
func New(o Options) *Reader {
	return &Reader{o: o, t: defaultTuning, lastEvents: map[string]time.Time{}}
}

// Stats returns a copy of the reader's counters.
func (r *Reader) Stats() Stats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

func (r *Reader) update(fn func(*Stats)) {
	r.mu.Lock()
	fn(&r.st)
	r.mu.Unlock()
}

func (r *Reader) event(kind, msg string) {
	if r.o.Event == nil {
		return
	}
	r.mu.Lock()
	last, seen := r.lastEvents[kind]
	ok := !seen || time.Since(last) >= r.t.eventEvery
	if ok {
		r.lastEvents[kind] = time.Now()
	}
	r.mu.Unlock()
	if ok {
		r.o.Event(msg)
	}
}

// piece is a downloaded segment on its way to the output.
type piece struct {
	data []byte
	dur  time.Duration
	disc bool
}

// Run reads until ctx ends (nil) or the playlist fails (an *Error). Segments are sent at the pace of their
// durations, in chunks that are whole packets.
func (r *Reader) Run(ctx context.Context, emit func([]byte)) error {
	r.f = newFetcher(r.o.UserAgent, r.o.Header)
	defer r.f.close()
	r.etag, r.lastMo, r.clock = "", "", time.Time{}
	r.pcrPID, r.havePCR = -1, false
	inner, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan *piece) // unbuffered: one segment in flight to the output, one downloaded and waiting
	var perr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(ch)
		defer func() {
			if p := recover(); p != nil {
				perr = Unsupported(fmt.Sprintf("internal error in the native reader (%v), read through FFmpeg", p))
			}
		}()
		perr = r.produce(inner, ch)
	}()
	for p := range ch {
		if !r.pace(inner, p, emit) {
			break
		}
	}
	cancel()
	<-done
	if ctx.Err() != nil {
		return nil
	}
	return perr
}

// pace sends a segment on the stream's own clock: each chunk leaves when its first PCR is due, continuing from the
// previous segment, so a variable-bitrate stream comes out at its real pace and not evenly spread over the bytes
// (which put the clock hundreds of milliseconds off at every segment's first, large picture). A segment without
// PCR is spread evenly over its duration. If the output is more than two segments late (a slow download), the
// clock jumps to now instead of sending a burst to catch up.
func (r *Reader) pace(ctx context.Context, p *piece, emit func([]byte)) bool {
	now := time.Now()
	if r.clock.IsZero() || now.Sub(r.clock) > 2*p.dur+time.Second {
		r.clock = now
		r.havePCR = false
	}
	if p.disc {
		r.havePCR = false
	}
	byClock := r.findPCR(p.data)
	n := (len(p.data) + chunkSize - 1) / chunkSize
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	last := r.clock // when the previous chunk was due
	for i := 0; i < n; i++ {
		chunk := p.data[i*chunkSize : min((i+1)*chunkSize, len(p.data))]
		due := r.clock.Add(p.dur * time.Duration(i) / time.Duration(n))
		if byClock {
			due = last
			if pcr, ok := r.chunkPCR(chunk); ok {
				d := ts.PCRStep(r.lastPCR, pcr)
				switch {
				case !r.havePCR || d < 0 || d > 1:
					r.pcrWall = last // the first PCR, or a jump of the clock: go on from here
				default:
					r.pcrWall = r.pcrWall.Add(time.Duration(d * float64(time.Second)))
				}
				r.havePCR, r.lastPCR = true, pcr
				if r.pcrWall.After(last) {
					due = r.pcrWall
				}
			}
		}
		if d := time.Until(due); d > time.Millisecond {
			if timer == nil {
				timer = time.NewTimer(d)
			} else {
				timer.Reset(d)
			}
			select {
			case <-ctx.Done():
				return false
			case <-timer.C:
			}
		} else if ctx.Err() != nil {
			return false
		}
		emit(chunk)
		last = due
	}
	if byClock {
		r.clock = last
	} else {
		r.clock = r.clock.Add(p.dur)
	}
	return true
}

// findPCR reports whether the segment carries the stream's clock, picking its PID the first time.
func (r *Reader) findPCR(b []byte) bool {
	for off := 0; off+packetSize <= len(b); off += packetSize {
		pk := b[off : off+packetSize]
		if r.pcrPID >= 0 && int(ts.PID(pk)) != r.pcrPID {
			continue
		}
		if _, ok := ts.PCR(pk); ok {
			r.pcrPID = int(ts.PID(pk))
			return true
		}
	}
	return false
}

// chunkPCR returns the first PCR of the clock's PID in a chunk.
func (r *Reader) chunkPCR(b []byte) (uint64, bool) {
	for off := 0; off+packetSize <= len(b); off += packetSize {
		pk := b[off : off+packetSize]
		if int(ts.PID(pk)) == r.pcrPID {
			if pcr, ok := ts.PCR(pk); ok {
				return pcr, true
			}
		}
	}
	return 0, false
}

// produce follows the playlist and sends segments in order on out.
func (r *Reader) produce(ctx context.Context, out chan<- *piece) error {
	pl, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	seqNext := pl.MediaSequence
	if !pl.Ended {
		seqNext = r.edge(pl)
	}
	lastSeen, lastAdvance := pl.Last(), time.Now()
	interval := r.baseReload(pl)
	disc := false
	skipRun := 0
	var skipKind Kind
	authRetried := false
	cont := newContinuity()
	fix := newPCRFix()
	for {
		restarted := false
		for _, s := range pl.Segments {
			if s.Seq < seqNext {
				continue
			}
			r.update(func(st *Stats) { st.LagSegments = int(pl.Last() - s.Seq) })
			data, kind, err := r.segment(ctx, s)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				if kind == KindAuth && r.isMaster && !authRetried {
					// The token may have expired: a fresh master usually carries a new one.
					authRetried = true
					npl, err := r.resolve(ctx)
					if err != nil {
						return err
					}
					seqNext, disc = r.rejoin(pl, npl, seqNext, disc)
					lastSeen, lastAdvance, pl = npl.Last(), time.Now(), npl
					restarted = true
					break
				}
				if kind == KindAuth {
					return err
				}
				// Skip it and go on; too many in a row means the source is gone.
				skipRun++
				skipKind = kind
				seqNext, disc = s.Seq+1, true
				r.update(func(st *Stats) { st.Skipped++ })
				r.event("skip", "HLS: skipped a segment ("+string(kind)+")")
				if skipRun >= r.t.maxSkipRun {
					return newErr(skipKind, "%d segments in a row could not be read (%s)", skipRun, skipKind)
				}
				continue
			}
			skipRun, authRetried = 0, false
			held, data := fix.apply(data, disc || s.Discontinuity)
			if len(held) > 0 {
				// The end of the previous segment, before the jump: on its own, so the counters follow it.
				cont.apply(held, false)
				cont.apply(data, true)
				data = append(held, data...)
			} else {
				cont.apply(data, disc || s.Discontinuity)
			}
			select {
			case out <- &piece{data: data, dur: segDur(s, pl), disc: disc || s.Discontinuity}:
			case <-ctx.Done():
				return nil
			}
			jumped := disc || s.Discontinuity
			disc = false
			seqNext = s.Seq + 1
			r.update(func(st *Stats) {
				st.Segments++
				st.MediaSequence = s.Seq
				st.StrayDiscontinuities, st.PCRsDropped, st.PCRsAdded = fix.Stray, fix.Dropped, fix.Added
				if jumped {
					st.Discontinuities++
				}
			})
		}
		if restarted {
			continue
		}
		if pl.Ended {
			if held, _ := fix.apply(nil, true); len(held) > 0 {
				cont.apply(held, false)
				select {
				case out <- &piece{data: held, dur: 0}:
				case <-ctx.Done():
					return nil
				}
			}
			return newErr(KindEnded, "the playlist has ended")
		}
		if !sleep(ctx, interval) {
			return nil
		}
		{
			npl, err := r.reload(ctx)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				if KindOf(err) == KindAuth && r.isMaster && !authRetried {
					authRetried = true
					if npl, err = r.resolve(ctx); err != nil {
						return err
					}
					seqNext, disc = r.rejoin(pl, npl, seqNext, disc)
					lastSeen, lastAdvance, pl = npl.Last(), time.Now(), npl
					continue
				}
				return err
			}
			if npl == nil || len(npl.Segments) == 0 || npl.Last() == lastSeen {
				// Nothing new: wait a little longer each time, and give up if it never moves.
				if limit := max(3*durOf(pl.TargetDuration), r.t.stallMin); time.Since(lastAdvance) > limit {
					return newErr(KindStalled, "the playlist has not advanced for %d s", int(limit.Seconds()))
				}
				interval = min(interval*3/2, max(durOf(pl.TargetDuration), r.t.minReload))
				continue
			}
			seqNext, disc = r.rejoin(pl, npl, seqNext, disc)
			lastSeen, lastAdvance, pl = npl.Last(), time.Now(), npl
			interval = r.baseReload(pl)
		}
	}
}

// rejoin decides where to go on in a new copy of the playlist: where we were when it still holds that segment (a
// refreshed token changes nothing else), its start when the window moved past us, or its live end when the
// provider restarted the playlist.
func (r *Reader) rejoin(old, npl *Playlist, seqNext int64, disc bool) (int64, bool) {
	switch {
	case npl.DiscSequence < old.DiscSequence || seqNext > npl.Last()+1:
		r.event("restart", "HLS: the playlist restarted; continuing from its live end")
		return r.edge(npl), true
	case npl.MediaSequence > seqNext:
		skipped := npl.MediaSequence - seqNext
		r.update(func(st *Stats) { st.Skipped += uint64(skipped) })
		r.event("gap", fmt.Sprintf("HLS: fell behind the playlist, %d segments skipped", skipped))
		return npl.MediaSequence, true
	}
	return seqNext, disc
}

// edge is the sequence number to start a live playlist at: a few segments (and seconds) before its end, so a
// slow download does not starve the output.
func (r *Reader) edge(pl *Playlist) int64 {
	if len(pl.Segments) == 0 {
		return pl.MediaSequence
	}
	i := len(pl.Segments) - 1
	var sum time.Duration
	for n := 1; i > 0; n++ {
		sum += segDur(pl.Segments[i], pl)
		if n >= r.t.edgeSegments && sum >= r.t.edgeMin {
			break
		}
		i--
	}
	return pl.Segments[i].Seq
}

func (r *Reader) baseReload(pl *Playlist) time.Duration {
	return min(max(durOf(pl.TargetDuration)/2, r.t.minReload), r.t.maxReload)
}

func segDur(s Segment, pl *Playlist) time.Duration {
	if s.Duration > 0 {
		return durOf(s.Duration)
	}
	return durOf(pl.TargetDuration)
}

func durOf(sec float64) time.Duration { return time.Duration(sec * float64(time.Second)) }

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// resolve reads the address: a master playlist is resolved to one rendition, and the media playlist is returned.
func (r *Reader) resolve(ctx context.Context) (*Playlist, error) {
	r.etag, r.lastMo = "", ""
	resp, err := r.playlist(ctx, r.o.URL, false)
	if err != nil {
		return nil, err
	}
	text := string(resp.body)
	r.mediaURL, r.isMaster = r.o.URL, false
	if IsMaster(text) {
		if r.o.PickVariant == nil {
			return nil, newErr(KindBadPlaylist, "master playlist without a way to choose a rendition")
		}
		uri, err := r.o.PickVariant(text, resp.final)
		if err != nil {
			return nil, err
		}
		r.mediaURL, r.isMaster = uri, true
		if resp, err = r.playlist(ctx, uri, false); err != nil {
			return nil, err
		}
		text = string(resp.body)
	}
	r.etag, r.lastMo = resp.etag, resp.lastMo
	pl, err := ParseMedia(text, resp.final)
	if err != nil {
		return nil, err
	}
	r.update(func(st *Stats) { st.TargetDuration = pl.TargetDuration; st.Reloads++ })
	return pl, nil
}

// reload reads the media playlist again; nil, nil when it did not change (304).
func (r *Reader) reload(ctx context.Context) (*Playlist, error) {
	resp, err := r.playlist(ctx, r.mediaURL, true)
	if err != nil {
		return nil, err
	}
	r.update(func(st *Stats) { st.Reloads++ })
	if resp.notMod {
		return nil, nil
	}
	r.etag, r.lastMo = resp.etag, resp.lastMo
	pl, err := ParseMedia(string(resp.body), resp.final)
	if err != nil {
		return nil, err
	}
	r.update(func(st *Stats) { st.TargetDuration = pl.TargetDuration })
	return pl, nil
}

// playlist downloads a playlist, retrying what may pass (5xx, 429, network) a few times.
func (r *Reader) playlist(ctx context.Context, raw string, conditional bool) (*response, error) {
	etag, lastMo := "", ""
	if conditional {
		etag, lastMo = r.etag, r.lastMo
	}
	for attempt := 0; ; attempt++ {
		resp, err := r.f.get(ctx, raw, maxPlaylistBytes, r.t.playlistTO, etag, lastMo, 0, 0)
		if err == nil {
			r.update(func(st *Stats) { st.LastStatus = http.StatusOK })
			return resp, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		kind, wait, msg := r.classify(err, "the playlist")
		if kind != KindNetwork || attempt >= len(r.t.retryDelays) {
			return nil, &Error{Kind: kind, Msg: msg}
		}
		r.update(func(st *Stats) { st.Retries++ })
		if !sleep(ctx, max(wait, r.t.retryDelays[attempt])) {
			return nil, ctx.Err()
		}
	}
}

// segment downloads one segment and checks it is MPEG-TS. The kind tells the caller what went wrong.
func (r *Reader) segment(ctx context.Context, s Segment) ([]byte, Kind, error) {
	timeout := max(10*time.Second, 3*durOf(s.Duration))
	for attempt := 0; ; attempt++ {
		resp, err := r.f.get(ctx, s.URI, r.t.maxSegBytes, timeout, "", "", s.Offset, s.Length)
		if err == nil {
			r.update(func(st *Stats) { st.LastStatus = http.StatusOK })
			data := cleanTS(resp.body)
			if data == nil {
				return nil, KindBadSegment, newErr(KindBadSegment, "a segment is not MPEG-TS")
			}
			return data, "", nil
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		kind, wait, msg := r.classify(err, "a segment")
		if kind != KindNetwork || attempt >= len(r.t.retryDelays) {
			return nil, kind, &Error{Kind: kind, Msg: msg}
		}
		r.update(func(st *Stats) { st.Retries++ })
		if !sleep(ctx, max(wait, r.t.retryDelays[attempt])) {
			return nil, "", ctx.Err()
		}
	}
}

// classify turns a request error into a kind, how long to wait before retrying, and a message without the URL.
func (r *Reader) classify(err error, what string) (Kind, time.Duration, string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind, 0, e.Msg
	}
	if st := statusOf(err); st != 0 {
		r.update(func(s *Stats) { s.LastStatus = st })
		var h *httpError
		errors.As(err, &h)
		switch {
		case st == http.StatusUnauthorized || st == http.StatusForbidden:
			return KindAuth, 0, fmt.Sprintf("access denied (%d) on %s", st, what)
		case st == http.StatusNotFound || st == http.StatusGone:
			return KindGone, 0, fmt.Sprintf("%s was not found (%d)", what, st)
		case st == http.StatusTooManyRequests || st == http.StatusServiceUnavailable:
			return KindNetwork, max(h.retryAfter, time.Second), fmt.Sprintf("the server is busy (%d) on %s", st, what)
		case st >= 500:
			return KindNetwork, 0, fmt.Sprintf("server error (%d) on %s", st, what)
		default:
			return KindGone, 0, fmt.Sprintf("unexpected answer (%d) on %s", st, what)
		}
	}
	return KindNetwork, 0, netReason(err) + " on " + what
}

// netReason names a network failure without repeating the error text, which holds the URL.
func netReason(err error) string {
	var dnsErr *net.DNSError
	var ne net.Error
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection closed before the end of the data"
	case errors.As(err, &dnsErr):
		return "the server name could not be resolved"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF):
		return "connection reset"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case strings.Contains(err.Error(), "certificate"), strings.Contains(err.Error(), "tls:"):
		return "TLS error"
	}
	return "network error"
}
