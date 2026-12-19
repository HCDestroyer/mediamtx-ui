// Package audit keeps the history of the agent: who changed what, what each service did, and who logged in.
// Entries are appended to a JSON-lines file (rotated by size) and the most recent ones are kept in memory
// for the panel.
package audit

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Kinds of entry.
const (
	KindChange  = "change"  // someone changed a configuration
	KindService = "service" // something happened to a running service
	KindAuth    = "auth"    // logins, password changes
	KindSystem  = "system"  // the agent itself
)

// Entry is one line of the history.
type Entry struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Level   string    `json:"level"` // info, warn, error
	Actor   string    `json:"actor,omitempty"`
	IP      string    `json:"ip,omitempty"`
	Service string    `json:"service,omitempty"`
	Action  string    `json:"action,omitempty"` // machine readable: service.update, mediamtx.apply, ...
	Message string    `json:"message"`
	Detail  []string  `json:"detail,omitempty"` // for a change: the fields that changed
	// Target is what a change is about when the action code does not say it (a subscriber's id, a reseller's user),
	// so the panel can show it next to the translated action.
	Target string `json:"target,omitempty"`
}

const memoryKept = 5000

// maxFile is the size in bytes before the file is rotated to <name>.1 (a variable so tests can shrink it).
var maxFile int64 = 8 << 20

// Log is safe for concurrent use. A nil *Log discards everything, so callers need no checks.
type Log struct {
	mu     sync.Mutex
	path   string
	file   *os.File
	size   int64
	next   int64
	recent []Entry
	now    func() time.Time
}

// Open loads the latest entries from dir/audit.jsonl and appends from there. An empty dir keeps the log in memory.
func Open(dir string) (*Log, error) {
	l := &Log{now: time.Now, next: 1}
	if dir == "" {
		return l, nil
	}
	l.path = filepath.Join(dir, "audit.jsonl")
	for _, p := range []string{l.path + ".1", l.path} {
		l.load(p)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	l.file = f
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
	return l, nil
}

func (l *Log) load(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.ID == 0 {
			continue // a half-written line after a crash
		}
		l.keep(e)
		if e.ID >= l.next {
			l.next = e.ID + 1
		}
	}
}

func (l *Log) keep(e Entry) {
	l.recent = append(l.recent, e)
	// Trim in batches: copying the newest memoryKept entries on every single event made each one cost thousands of
	// copies (and the garbage that goes with them) under the lock, which hurts when many services log at once.
	if len(l.recent) >= 2*memoryKept {
		l.recent = append([]Entry(nil), l.recent[len(l.recent)-memoryKept:]...)
	}
}

// Close releases the file.
func (l *Log) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

// Add records an entry; ID and time are filled in.
func (l *Log) Add(e Entry) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e.ID = l.next
	l.next++
	if e.At.IsZero() {
		e.At = l.now()
	}
	if e.Level == "" {
		e.Level = "info"
	}
	e.Message = oneLine(e.Message)
	l.keep(e)
	if l.file == nil {
		return
	}
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	line = append(line, '\n')
	if l.size+int64(len(line)) > maxFile {
		l.rotate()
	}
	if l.file != nil {
		if n, err := l.file.Write(line); err == nil {
			l.size += int64(n)
		}
	}
}

func (l *Log) rotate() {
	_ = l.file.Close()
	_ = os.Rename(l.path, l.path+".1")
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND|os.O_TRUNC, 0o600)
	if err != nil {
		l.file = nil
		return
	}
	l.file, l.size = f, 0
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

// Query selects entries; zero values match everything.
type Query struct {
	Service string
	Kind    string
	Level   string // minimum: info < warn < error
	Search  string // case-insensitive text in message, actor or service
	Before  int64  // only entries with an ID below this (paging)
	Limit   int
}

func rank(level string) int {
	switch level {
	case "error":
		return 2
	case "warn":
		return 1
	}
	return 0
}

// List returns matching entries, newest first.
func (l *Log) List(q Query) []Entry {
	if l == nil {
		return nil
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	needle := strings.ToLower(q.Search)
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Entry{}
	oldest := 0
	if len(l.recent) > memoryKept {
		oldest = len(l.recent) - memoryKept
	}
	for i := len(l.recent) - 1; i >= oldest && len(out) < q.Limit; i-- {
		e := l.recent[i]
		switch {
		case q.Before > 0 && e.ID >= q.Before,
			q.Service != "" && e.Service != q.Service,
			q.Kind != "" && e.Kind != q.Kind,
			rank(e.Level) < rank(q.Level):
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(e.Message+" "+e.Actor+" "+e.Service+" "+strings.Join(e.Detail, " ")), needle) {
			continue
		}
		out = append(out, e)
	}
	return out
}
