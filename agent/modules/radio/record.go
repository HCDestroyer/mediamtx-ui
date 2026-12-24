package radio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"nodo/agent/internal/audit"
	"nodo/agent/internal/host"
)

// The recording of the air: a station with it on writes what its listeners hear to files of one hour, the bytes as
// they are (nothing is encoded again), under radio-rec/<station>/<day>/<time>.<format>. The hours are the server's.
// A new file also starts when the format changes and after a gap, so a file's play time follows the clock. Old files
// go after the days the station keeps; recording stops before the disk is full.

// Recording is how a station records what is on the air.
type Recording struct {
	On bool `json:"on"`
	// Days the recordings are kept; 0 is recordDays.
	Days int `json:"days,omitempty"`
	// MaxGB is the most the station's recordings may take: the oldest go first. 0 is no limit.
	MaxGB int `json:"maxGB,omitempty"`
	// Hold records the waiting audio too.
	Hold bool `json:"hold,omitempty"`
}

const (
	recordDir     = "radio-rec"
	recordDays    = 30
	recordDaysMax = 3650
	recordGBMax   = 100000
	// recordGap is how long the air may be without audio before the recording goes on in another file.
	recordGap = 5 * time.Second
	// recordPace gathers the audio between writes to the disk, and recordRetry is the wait after a failed one.
	recordPace  = 500 * time.Millisecond
	recordRetry = 10 * time.Second
	// recordMinFree is the free disk recording leaves alone, and diskEvery how often it is checked.
	recordMinFree = 2 << 30
	diskEvery     = 30 * time.Second
	// janitorEvery is how often old recordings are looked for.
	janitorEvery = 10 * time.Minute
	dayLayout    = "2006-01-02"
	timeLayout   = "15-04-05"
)

var errDiskFull = errors.New("the disk is almost full")

func cleanRecording(r *Recording) error {
	if r.Days < 0 || r.Days > recordDaysMax {
		return fmt.Errorf("%w: recordings are kept 1 to %d days", ErrInvalid, recordDaysMax)
	}
	if r.MaxGB < 0 || r.MaxGB > recordGBMax {
		return fmt.Errorf("%w: the recordings' limit is 0 (none) to %d GB", ErrInvalid, recordGBMax)
	}
	return nil
}

func (r Recording) days() int {
	if r.Days == 0 {
		return recordDays
	}
	return r.Days
}

// recordState is how a station's recording is doing.
type recordState struct {
	// Active: a file is being written, File (day/name) since Since.
	Active bool      `json:"active"`
	File   string    `json:"file,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	Error  string    `json:"error,omitempty"`
}

// recorder writes a station's air to files.
type recorder struct {
	station string
	dir     string // the station's folder
	hold    bool   // the waiting audio too
	block   time.Duration
	retry   time.Duration // the wait after a failure
	free    func(path string) (uint64, bool)
	event   func(err error) // a failure (once), or nil when it writes again

	cancel context.CancelFunc
	done   chan struct{}

	mu sync.Mutex
	st recordState
}

func (r *recorder) state() recordState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}

// syncRecordLocked starts, restarts or stops a station's recorder to match its settings.
func (m *Module) syncRecordLocked(s Station, mt *mount) {
	want := s.Record.On && !s.Disabled && mt != nil
	if r := m.recs[s.ID]; r != nil {
		if want && r.hold == s.Record.Hold {
			return
		}
		r.cancel()
		<-r.done // it never takes m.mu
		delete(m.recs, s.ID)
	}
	if !want {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	r := &recorder{station: s.ID, dir: m.recordPath(s.ID), hold: s.Record.Hold, block: m.recBlock, retry: m.recRetry, free: m.recFree,
		event: m.recordNotice(s.ID), cancel: cancel, done: make(chan struct{})}
	m.recs[s.ID] = r
	go func() {
		defer close(r.done)
		r.run(ctx, mt)
	}()
}

func (m *Module) recordPath(id string) string { return filepath.Join(m.dir, recordDir, id) }

// recordNotice writes to the log and the history when a recording stops because of the disk, and when it goes on.
func (m *Module) recordNotice(station string) func(error) {
	return func(err error) {
		if err != nil {
			m.log.Warn("recording stopped", "station", station, "err", err)
			m.audit.Add(audit.Entry{Kind: audit.KindService, Level: "error", Service: station, Action: "radio.record",
				Message: "recording stopped: " + err.Error()})
			return
		}
		m.log.Info("recording again", "station", station)
		m.audit.Add(audit.Entry{Kind: audit.KindService, Level: "info", Service: station, Action: "radio.record",
			Message: "recording again"})
	}
}

// diskFree is the free space of the disk path is on; false when it is unknown.
func diskFree(path string) (uint64, bool) {
	// The folder may not exist yet: its disk is that of the first parent that does.
	for {
		if _, err := os.Stat(path); err == nil {
			mb, ok := host.DiskFreeMB(path)
			return mb << 20, ok
		}
		up := filepath.Dir(path)
		if up == path {
			return 0, false
		}
		path = up
	}
}

// ---- following the ring ----

// tailRead is a piece of the ring for the recorder.
type tailRead struct {
	n    int
	wake <-chan struct{}
	// moved: another feeder took the air (or none) at this point of the ring. cut: the point asked for a new file.
	moved, cut bool
	// lost: the reader fell out of the ring and jumped ahead.
	lost   bool
	closed bool

	// What is on the air, with moved or cut.
	onAir, hold bool
	format      Format
	ctype       string
	rate        int
	hdr         []byte // Ogg headers a file that starts here needs first
}

// tail copies what follows pos into dst. It stops where the feeder on the air changed (air is the switch the reader
// knows) and, with cut, at the next point a file can start.
func (m *mount) tail(pos *uint64, air *uint64, cut bool, dst []byte) tailRead {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t := tailRead{wake: m.wake, closed: m.closed}
	if m.closed {
		return t
	}
	if *pos < m.oldestLocked() {
		*pos, t.lost = m.liveLocked(), true
	}
	limit := m.head
	point := func() tailRead {
		t.onAir, t.format, t.ctype, t.rate = m.active != nil, m.format, m.ctype, m.rate
		t.hold = m.active != nil && m.active.hold
		if m.format == FormatOgg && *pos > m.hdrOff {
			t.hdr = append([]byte(nil), m.hdr...)
		}
		return t
	}
	if *air != m.switches {
		if *pos >= m.airOff {
			*air, t.moved = m.switches, true
			return point()
		}
		limit = m.airOff
	}
	if cut {
		if off, ok := m.syncAfterLocked(*pos); ok && off <= limit {
			if off == *pos {
				t.cut = true
				return point()
			}
			limit = off
		}
	}
	for t.n < len(dst) && *pos < limit {
		i := int(*pos % ringSize)
		end := min(len(m.data), i+int(limit-*pos))
		c := copy(dst[t.n:], m.data[i:end])
		t.n += c
		*pos += uint64(c)
	}
	return t
}

// syncAfterLocked is the first sync point at pos or after it.
func (m *mount) syncAfterLocked(pos uint64) (uint64, bool) {
	first := uint64(0)
	if m.nsync > syncMax {
		first = m.nsync - syncMax
	}
	found, ok := uint64(0), false
	for i := m.nsync; i > first; i-- {
		sp := m.syncs[(i-1)%syncMax]
		if sp.off < pos {
			break
		}
		found, ok = sp.off, true
	}
	return found, ok
}

// ---- writing ----

// nextCut is the next whole block of the clock after now: with one hour, the next o'clock of the server's time.
func nextCut(now time.Time, block time.Duration) time.Time {
	_, off := now.Zone()
	shift := time.Duration(off) * time.Second
	return now.Add(shift).Truncate(block).Add(block - shift)
}

func recordExt(f Format, ctype string) string {
	switch f {
	case FormatMP3, FormatAAC, FormatOgg:
		return string(f)
	}
	return "bin"
}

// createRecording makes the file for a recording that starts at now; two in the same second get different names.
func createRecording(dir string, now time.Time, ext string) (*os.File, string, error) {
	day := now.Format(dayLayout)
	if err := os.MkdirAll(filepath.Join(dir, day), 0o755); err != nil {
		return nil, "", err
	}
	for i := 1; ; i++ {
		name := now.Format(timeLayout)
		if i > 1 {
			name += fmt.Sprintf("_%d", i)
		}
		name += "." + ext
		f, err := os.OpenFile(filepath.Join(dir, day, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue
		}
		return f, day + "/" + name, err
	}
}

func (r *recorder) run(ctx context.Context, mt *mount) {
	var (
		file  *os.File
		empty bool // nothing but headers in it yet
		// What the open file holds: a feeder with another format needs a new one.
		format Format
		rate   int
		now    tailRead // what is on the air, from the last moved or cut
		cutAt  time.Time
		wrote  time.Time
		disk   time.Time // when the free space was last checked
		failed bool
		pos    uint64
		air    = ^uint64(0)
		buf    = make([]byte, 64<<10)
	)
	mt.mu.RLock()
	pos = mt.startLocked(0)
	mt.mu.RUnlock()
	set := func(f func(*recordState)) {
		r.mu.Lock()
		f(&r.st)
		r.mu.Unlock()
	}
	closeFile := func() {
		if file != nil {
			_ = file.Close()
			if empty {
				_ = os.Remove(file.Name())
			}
			file = nil
			set(func(s *recordState) { s.Active, s.File, s.Since = false, "", time.Time{} })
		}
	}
	defer closeFile()
	sleep := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	// fail closes the file and waits before the next try, which starts at what is on the air then.
	fail := func(err error) bool {
		closeFile()
		set(func(s *recordState) { s.Error = err.Error() })
		if !failed {
			failed = true
			r.event(err)
		}
		if !sleep(r.retry) {
			return false
		}
		mt.mu.RLock()
		pos = mt.startLocked(0)
		mt.mu.RUnlock()
		return true
	}
	room := func() error {
		if free, ok := r.free(r.dir); ok && free < recordMinFree {
			return errDiskFull
		}
		disk = time.Now()
		return nil
	}
	open := func() error {
		if err := room(); err != nil {
			return err
		}
		start := time.Now()
		f, name, err := createRecording(r.dir, start, recordExt(now.format, now.ctype))
		if err != nil {
			return err
		}
		if _, err := f.Write(now.hdr); err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			return err
		}
		file, format, rate, wrote, empty = f, now.format, now.rate, start, true
		cutAt = nextCut(start, r.block)
		set(func(s *recordState) { s.Active, s.File, s.Since = true, name, start })
		return nil
	}
	for ctx.Err() == nil {
		wants := now.onAir && (!now.hold || r.hold)
		// A file starts only at a point the reader asked for: at the hour, and to begin after a failure.
		t := mt.tail(&pos, &air, wants && (file == nil || !time.Now().Before(cutAt)), buf)
		if t.closed {
			return
		}
		if t.lost {
			closeFile()
		}
		switch {
		case t.moved:
			now = t
			if file != nil && now.onAir && (now.format != format || now.rate != rate || (now.hold && !r.hold)) {
				closeFile()
			}
		case t.cut:
			now = t
			closeFile()
			if err := open(); err != nil && !fail(err) {
				return
			}
		case t.n > 0:
			if file == nil {
				continue // waiting audio that is not recorded, or bytes before the first point a file can start at
			}
			var err error
			if time.Since(disk) > diskEvery {
				err = room()
			}
			if err == nil {
				_, err = file.Write(buf[:t.n])
			}
			if err != nil {
				if !fail(err) {
					return
				}
				continue
			}
			wrote, empty = time.Now(), false
			if failed {
				failed = false
				set(func(s *recordState) { s.Error = "" })
				r.event(nil)
			}
		default:
			if file != nil && time.Since(wrote) > recordGap {
				closeFile()
			}
			select {
			case <-t.wake:
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			if !sleep(recordPace) {
				return
			}
		}
	}
}
