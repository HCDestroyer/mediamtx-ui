// Package preview lets the panel look at a running service in the browser.
//
// A service carries MPEG-TS in whatever codecs the source uses (MPEG-2, AC-3, MP2 …), which browsers cannot play.
// While somebody watches, FFmpeg turns one subscription of the service into a small H.264/AAC HLS stream in a
// private directory; when nobody asks for files for a few seconds the session, its FFmpeg and its files go away.
// Nothing runs for a service nobody is watching, and the number of sessions is capped because every one of them
// is an encoder.
package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"nodo/agent/internal/service"
)

// Source is where a preview takes the stream from: the MPEG-TS chunks of a running service and a function that
// releases the subscription.
type Source interface {
	Open(id string) (data <-chan []byte, release func(), err error)
}

// FromManager lets a service manager be a Source.
func FromManager(m *service.Manager) Source { return managerSource{m} }

type managerSource struct{ m *service.Manager }

func (s managerSource) Open(id string) (<-chan []byte, func(), error) {
	sub, err := s.m.Subscribe(id)
	if err != nil {
		return nil, nil, err
	}
	return sub.Data, sub.Close, nil
}

var (
	// ErrBusy is returned when the maximum number of previews is already running.
	ErrBusy = errors.New("too many previews are running")
	// ErrNoFFmpeg is returned when the FFmpeg binary cannot be found.
	ErrNoFFmpeg = errors.New("FFmpeg is needed for the preview and was not found")
	// ErrNotFound is returned for files of a session that does not exist (any more).
	ErrNotFound = errors.New("no preview for this service")
)

// Options tune a Manager; zero values take the defaults.
type Options struct {
	// MaxSessions is how many previews may run at once (default 3).
	MaxSessions int
	// Idle is how long a session lives without anybody fetching its files (default 20 s).
	Idle time.Duration
	// MaxAge ends a session whatever happens, so a forgotten tab cannot keep an encoder busy (default 30 min).
	MaxAge time.Duration
	// StartTimeout is how long Start waits for the first segment (default 15 s).
	StartTimeout time.Duration
	// Height is the picture height in pixels (default 360).
	Height int
}

// Manager runs the preview sessions.
type Manager struct {
	ffmpeg string
	src    Source
	dir    string
	opt    Options

	mu       sync.Mutex
	sessions map[string]*session
}

type session struct {
	id      string
	dir     string
	cancel  context.CancelFunc
	done    chan struct{}
	started time.Time

	mu     sync.Mutex
	touch  time.Time
	stderr []byte // the tail of FFmpeg's error output
	reason string // why the session ended, when it is not FFmpeg's own complaint
}

// New creates a Manager keeping its files under dir. Leftovers of an earlier run are removed.
func New(ffmpeg string, src Source, dir string, opt Options) *Manager {
	if opt.MaxSessions <= 0 {
		opt.MaxSessions = 3
	}
	if opt.Idle <= 0 {
		opt.Idle = 20 * time.Second
	}
	if opt.MaxAge <= 0 {
		opt.MaxAge = 30 * time.Minute
	}
	if opt.StartTimeout <= 0 {
		opt.StartTimeout = 15 * time.Second
	}
	if opt.Height <= 0 {
		opt.Height = 360
	}
	_ = os.RemoveAll(dir)
	return &Manager{ffmpeg: ffmpeg, src: src, dir: dir, opt: opt, sessions: map[string]*session{}}
}

// Start begins (or joins) the preview of a service and returns once the first segment can be played.
func (m *Manager) Start(ctx context.Context, id string) error {
	m.mu.Lock()
	if s, ok := m.sessions[id]; ok {
		select {
		case <-s.done: // ended on its own: start a new one below
			delete(m.sessions, id)
		default:
			s.poke()
			m.mu.Unlock()
			return m.waitReady(ctx, s)
		}
	}
	if len(m.sessions) >= m.opt.MaxSessions {
		m.mu.Unlock()
		return ErrBusy
	}
	// The service is checked first: "no such service" and "not running" say more than "no FFmpeg".
	data, release, err := m.src.Open(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	// The hub cuts a viewer that falls behind, so draining starts at once, before FFmpeg exists, and FFmpeg is
	// fed from this bounded queue later (when it is slow the oldest data is dropped).
	q := newChunkQueue(maxQueuedBytes)
	go func() {
		defer q.close()
		for chunk := range data {
			q.push(chunk)
		}
	}()
	bin, err := exec.LookPath(m.ffmpeg)
	if err != nil {
		release()
		m.mu.Unlock()
		return ErrNoFFmpeg
	}
	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		release()
		m.mu.Unlock()
		return err
	}
	dir, err := os.MkdirTemp(m.dir, "s")
	if err != nil {
		release()
		m.mu.Unlock()
		return err
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s := &session{id: id, dir: dir, cancel: cancel, done: make(chan struct{}), started: time.Now(), touch: time.Now()}
	m.sessions[id] = s
	m.mu.Unlock()

	go m.run(runCtx, s, bin, q, release)
	return m.waitReady(ctx, s)
}

// Stop ends the preview of a service; it is not an error when there is none.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s != nil {
		s.cancel()
		<-s.done
	}
}

// Close ends every session.
func (m *Manager) Close() {
	m.mu.Lock()
	all := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		s.cancel()
		<-s.done
	}
}

// Active is how many previews are running.
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

var fileName = regexp.MustCompile(`^(index\.m3u8|seg[0-9]{1,9}\.ts)$`)

// ServeFile answers a request for one file of a service's preview.
func (m *Manager) ServeFile(w http.ResponseWriter, r *http.Request, id, file string) {
	if !fileName.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		http.NotFound(w, r)
		return
	}
	s.poke()
	if strings.HasSuffix(file, ".m3u8") {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	} else {
		w.Header().Set("Content-Type", "video/mp2t")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, filepath.Join(s.dir, file))
}

func (s *session) poke() {
	s.mu.Lock()
	s.touch = time.Now()
	s.mu.Unlock()
}

func (s *session) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.touch)
}

// failure is what to tell the person when the preview ended before it played.
func (s *session) failure() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reason != "" {
		return s.reason
	}
	return ffmpegComplaint(string(s.stderr))
}

var (
	// decoderNoise matches the lines FFmpeg prints for damaged input it recovers from: they say nothing about why
	// it stopped and can bury the line that does.
	decoderNoise = regexp.MustCompile(`(?i)decod|non-existing pps|sps unavailable|no frame!|mmco|concealing|` +
		`last message repeated|invalid nal|missing picture|reserved bit|number of bands|channel element|` +
		`incomplete frame|corrupt input|bytestream`)
	// wrapperLine matches FFmpeg's closing lines that carry no reason of their own; FFmpeg 4.x and 5.x end a
	// failed output with "Error initializing output stream 0:0 -- " and put the cause on the line before.
	wrapperLine = regexp.MustCompile(`(?i)--\s*$|^conversion failed|error initializing output stream|nothing was written|` +
		`error while filtering|error while processing the decoded data`)
	logAddress = regexp.MustCompile(`\s*@ 0x[0-9a-f]+`)
)

// ffmpegComplaint picks from FFmpeg's error output the lines that say why it stopped: the last one, and when
// that one is only a wrapper, the lines before it that hold the cause.
func ffmpegComplaint(stderr string) string {
	var lines []string
	for _, l := range strings.Split(stderr, "\n") {
		l = strings.TrimSpace(logAddress.ReplaceAllString(l, ""))
		if l == "" || decoderNoise.MatchString(l) || (len(lines) > 0 && lines[len(lines)-1] == l) {
			continue
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		all := strings.Split(strings.TrimSpace(stderr), "\n")
		return strings.TrimSpace(all[len(all)-1])
	}
	first := len(lines) - 1
	for first > 0 && len(lines)-first < 3 && wrapperLine.MatchString(lines[first]) {
		first--
	}
	picked := lines[first:]
	for i, l := range picked {
		picked[i] = strings.TrimSpace(strings.TrimSuffix(l, "--"))
	}
	return strings.Join(picked, " · ")
}

func (s *session) setReason(r string) {
	s.mu.Lock()
	if s.reason == "" {
		s.reason = r
	}
	s.mu.Unlock()
}

// waitReady blocks until the playlist lists a segment, FFmpeg stops, or the time is up.
func (m *Manager) waitReady(ctx context.Context, s *session) error {
	timeout := time.NewTimer(m.opt.StartTimeout)
	defer timeout.Stop()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if data, err := os.ReadFile(filepath.Join(s.dir, "index.m3u8")); err == nil && bytes.Contains(data, []byte(".ts")) {
			return nil
		}
		select {
		case <-s.done:
			if msg := s.failure(); msg != "" {
				return fmt.Errorf("the preview could not start: %s", msg)
			}
			return errors.New("the preview ended: the service stopped")
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			s.cancel()
			return errors.New("the service sent no picture in time")
		case <-tick.C:
		}
	}
}

func (m *Manager) args(dir string) []string {
	return []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-fflags", "+genpts+discardcorrupt", "-analyzeduration", "1000000", "-probesize", "1500000", "-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0?", "-map", "0:a:0?", "-sn", "-dn",
		"-threads", "2",
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-pix_fmt", "yuv420p",
		"-vf", fmt.Sprintf("fps=15,scale=-2:%d", m.opt.Height),
		"-b:v", "700k", "-maxrate", "900k", "-bufsize", "1400k", "-g", "30", "-sc_threshold", "0",
		"-c:a", "aac", "-b:a", "96k", "-ac", "2",
		// Audio waits here until the video encoder has its first picture; FFmpeg 4.x gives up at 128 packets
		// ("Too many packets buffered"), which an HD channel joined between keyframes can exceed.
		"-max_muxing_queue_size", "1024",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "6",
		"-hls_flags", "delete_segments+independent_segments+omit_endlist",
		"-hls_segment_filename", filepath.Join(dir, "seg%d.ts"),
		filepath.Join(dir, "index.m3u8"),
	}
}

// run owns a session: it feeds FFmpeg from the subscription and tears everything down at the end.
func (m *Manager) run(ctx context.Context, s *session, bin string, q *chunkQueue, release func()) {
	defer func() {
		release()
		_ = os.RemoveAll(s.dir)
		m.mu.Lock()
		if m.sessions[s.id] == s {
			delete(m.sessions, s.id)
		}
		m.mu.Unlock()
		close(s.done)
	}()

	cmd := exec.CommandContext(ctx, bin, m.args(s.dir)...)
	cmd.Stderr = &lockedWriter{s: s}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		s.setReason(err.Error())
		return
	}
	defer s.cancel()

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	// FFmpeg does not read its input while it analyses it: this goroutine feeds it from the queue Start fills.
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			chunk, ok := q.pop(ctx)
			if !ok { // the service stopped, or the session was cancelled
				_ = stdin.Close()
				if ctx.Err() == nil {
					s.setReason(errServiceStopped)
				}
				return
			}
			if _, err := stdin.Write(chunk); err != nil {
				return
			}
		}
	}()

	// Idle and age limits run apart from the writes, which can block while FFmpeg is stuck: cancelling the
	// context kills FFmpeg and unblocks them.
	go func() {
		watch := time.NewTicker(time.Second)
		defer watch.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-watch.C:
				if s.idleFor() > m.opt.Idle || time.Since(s.started) > m.opt.MaxAge {
					s.cancel()
					return
				}
			}
		}
	}()

	<-exited
	s.cancel()
	<-writerDone
}

const (
	maxQueuedBytes    = 16 << 20
	errServiceStopped = "the service stopped sending"
)

// chunkQueue is a FIFO of chunks that never blocks the producer: beyond max bytes it drops the oldest ones.
type chunkQueue struct {
	mu     sync.Mutex
	chunks [][]byte
	size   int
	max    int
	closed bool
	wake   chan struct{}
}

func newChunkQueue(max int) *chunkQueue { return &chunkQueue{max: max, wake: make(chan struct{}, 1)} }

func (q *chunkQueue) push(c []byte) {
	q.mu.Lock()
	q.chunks = append(q.chunks, c)
	q.size += len(c)
	for q.size > q.max && len(q.chunks) > 1 {
		q.size -= len(q.chunks[0])
		q.chunks[0] = nil
		q.chunks = q.chunks[1:]
	}
	q.mu.Unlock()
	q.signal()
}

func (q *chunkQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}

func (q *chunkQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// pop waits for the next chunk. It reports false once the queue is closed and empty, or ctx is done.
func (q *chunkQueue) pop(ctx context.Context) ([]byte, bool) {
	for {
		q.mu.Lock()
		if len(q.chunks) > 0 {
			c := q.chunks[0]
			q.chunks[0] = nil
			q.chunks = q.chunks[1:]
			q.size -= len(c)
			q.mu.Unlock()
			return c, true
		}
		closed := q.closed
		q.mu.Unlock()
		if closed {
			return nil, false
		}
		select {
		case <-q.wake:
		case <-ctx.Done():
			return nil, false
		}
	}
}

// lockedWriter keeps the tail of FFmpeg's error output for the message shown when the preview cannot start.
type lockedWriter struct{ s *session }

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.stderr = append(w.s.stderr, p...)
	if extra := len(w.s.stderr) - 8192; extra > 0 { // room for the cause behind a burst of decoder complaints
		w.s.stderr = w.s.stderr[extra:]
	}
	return len(p), nil
}
