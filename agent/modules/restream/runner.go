package restream

import (
	"context"
	"sync"
	"time"
)

// fault is an error with the code the panel puts in words.
type fault struct {
	code, detail string
}

func (f fault) Error() string {
	if f.detail == "" {
		return f.code
	}
	return f.code + ": " + f.detail
}

// States of a broadcast.
const (
	stateOff      = "off"
	stateStarting = "starting"
	stateLive     = "live"
	stateBackup   = "backup" // on the air with the backup
	stateFailing  = "failing"
)

// host is what a runner asks of the module.
type hostAPI interface {
	open(ctx context.Context, s Source, emit func([]byte)) error
	openClip(ctx context.Context, b Backup, emit func([]byte)) error
	readyClip(ctx context.Context, b Backup)
	hold(dest string, who *runner) bool
	free(dest string, who *runner)
	address(ctx context.Context, broadcast, dest string) (Destination, error)
	ended(broadcast, dest string)
}

// runner sends one broadcast: it reads the channel, changes to the backup when it fails, prepares the video once per
// quality and feeds every destination with it.
type runner struct {
	id     string
	ffmpeg string
	host   hostAPI

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	began  time.Time
	by     string // manual or schedule
	keep   bool   // it ends with the agent: what it published on the platforms goes on

	mu      sync.Mutex
	b       Broadcast
	again   context.CancelFunc // the sources changed: they are opened again
	from    string             // what is playing: main, spare or clip
	fault   fault              // of the source
	media   *Media             // of the main source
	epoch   *epoch
	news    chan struct{} // closed when there is another epoch
	quals   map[Quality]*rendition
	pushers map[string]*pusher
	leaving map[string]chan struct{} // destinations whose live video is being closed
	looks   map[string]Look          // what the platforms say
	stats   stats
}

func newRunner(id, ffmpeg string, h hostAPI, b Broadcast, began time.Time) *runner {
	r := &runner{id: id, ffmpeg: ffmpeg, host: h, b: b, began: began, by: "schedule", done: make(chan struct{}), news: make(chan struct{}),
		quals: map[Quality]*rendition{}, pushers: map[string]*pusher{}, looks: map[string]Look{}, leaving: map[string]chan struct{}{}, stats: newStats()}
	if b.Live {
		r.by = "manual"
	}
	return r
}

func (r *runner) start(after <-chan struct{}) {
	go func() {
		defer close(r.done)
		if after != nil { // the same broadcast is still closing its connections
			<-after
		}
		r.direct()
		r.mu.Lock()
		pushers := make([]*pusher, 0, len(r.pushers))
		for _, p := range r.pushers {
			pushers = append(pushers, p)
		}
		quals := make([]*rendition, 0, len(r.quals))
		for _, rd := range r.quals {
			quals = append(quals, rd)
		}
		keep := r.keep
		r.mu.Unlock()
		for _, p := range pushers {
			p.cancel()
		}
		for _, p := range pushers {
			<-p.done
			if !keep {
				r.host.ended(r.id, p.dest)
			}
		}
		for _, rd := range quals {
			rd.cancel()
			<-rd.done
		}
	}()
}

// update applies a change of the broadcast while it is on. Turning a destination on or off never touches the others,
// and neither does changing the quality of one.
func (r *runner) update(b Broadcast, dests map[string]Destination) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if (b.Source != r.b.Source || b.Backup != r.b.Backup) && r.again != nil {
		r.again()
	}
	r.b = b
	want := map[string]Quality{}
	used := map[Quality]bool{}
	for _, t := range b.Targets {
		if _, ok := dests[t.ID]; ok && !t.Off {
			want[t.ID] = b.qualityOf(t)
			used[want[t.ID]] = true
		}
	}
	waits := map[string]<-chan struct{}{}
	for id, p := range r.pushers {
		q, ok := want[id]
		if ok && q == p.quality && dests[id].same(p.made) {
			continue
		}
		p.cancel()
		delete(r.pushers, id)
		r.stats.left(id, p.tally(time.Now()))
		waits[id] = p.done // the new connection waits for the old one to close
		if !ok {
			delete(r.looks, id)
			left := make(chan struct{})
			r.leaving[id] = left
			go func() {
				<-p.done
				r.host.ended(r.id, id)
				close(left)
			}()
		}
	}
	for q := range used {
		if r.quals[q] == nil {
			rd := &rendition{q: q, ffmpeg: r.ffmpeg, epochs: r.nextEpoch, moved: r.reconnect, fan: newFan(), done: make(chan struct{})}
			r.quals[q] = rd
			rd.start(r.ctx)
		}
	}
	for id, q := range want {
		if r.pushers[id] != nil {
			continue
		}
		after := waits[id]
		if after == nil {
			after = r.leaving[id]
		}
		delete(r.leaving, id)
		hold := func() bool {
			if after != nil {
				select {
				case <-after:
				default:
					return false
				}
			}
			return r.host.hold(id, r)
		}
		p := newPusher(r.ffmpeg, id, r.quals[q].fan, hold, func() { r.host.free(id, r) })
		p.quality, p.made = q, dests[id]
		p.address = func(ctx context.Context) (Destination, error) { return r.host.address(ctx, r.id, id) }
		r.pushers[id] = p
		p.start(r.ctx)
	}
	for q, rd := range r.quals {
		if !used[q] {
			rd.cancel()
			delete(r.quals, q)
		}
	}
}

// reconnect makes the destinations of a quality connect again.
func (r *runner) reconnect(rd *rendition) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pushers {
		if p.fan == rd.fan {
			p.reconnect()
		}
	}
}

// nextEpoch waits for an epoch in progress other than the one given; nil when the context ends.
func (r *runner) nextEpoch(ctx context.Context, not *epoch) *epoch {
	for {
		r.mu.Lock()
		e, news := r.epoch, r.news
		r.mu.Unlock()
		if e != nil && e != not {
			select {
			case <-e.ended:
			default:
				return e
			}
		}
		select {
		case <-news:
		case <-ctx.Done():
			return nil
		}
	}
}

func (r *runner) publish(e *epoch) {
	r.mu.Lock()
	r.epoch, r.from, r.fault = e, e.from, fault{}
	if e.from == fromMain {
		m := e.media
		r.media = &m
	}
	r.stats.source(e.from, time.Now())
	close(r.news)
	r.news = make(chan struct{})
	r.mu.Unlock()
}

// Times of the change to the backup and back.
const (
	backAfter  = 8 * time.Second // the main source must be back for this long
	firstAfter = 3 * time.Second // the same when it has not been on yet: the program begins, it does not come back from a cut
	startGrace = 8 * time.Second // what the main source has to appear when the broadcast starts
	giveUp     = time.Minute     // without a backup, the encoders wait this long for the signal
)

// sources are what a broadcast can play, in order.
type sources struct {
	main, spare, clip *tap
	began             time.Time
	shown             bool                 // the main one has been on
	bad               map[string]time.Time // what came and could not be played, and until when it is left alone
}

// fit says whether a source can play now.
func (s *sources) fit(name string) bool {
	t := s.tap(name)
	return t != nil && t.alive() && time.Now().After(s.bad[name])
}

// direct plays the best source there is, for as long as the broadcast is on.
func (r *runner) direct() {
	for r.ctx.Err() == nil {
		ctx, cancel := context.WithCancel(r.ctx)
		r.mu.Lock()
		r.again = cancel
		b := r.b
		r.mu.Unlock()
		s := &sources{began: time.Now(), bad: map[string]time.Time{}}
		s.main = &tap{read: func(ctx context.Context, emit func([]byte)) error { return r.host.open(ctx, b.Source, emit) }}
		go s.main.run(ctx)
		if b.Backup.Source.ID != "" { // it is kept open, so changing to it takes no time
			s.spare = &tap{read: func(ctx context.Context, emit func([]byte)) error { return r.host.open(ctx, b.Backup.Source, emit) }}
			go s.spare.run(ctx)
		}
		if b.Backup.Clip != "" {
			go r.host.readyClip(ctx, b.Backup) // drawn now, it comes in at once when it is needed
			s.clip = &tap{read: func(ctx context.Context, emit func([]byte)) error { return r.host.openClip(ctx, b.Backup, emit) }}
		}
		for ctx.Err() == nil {
			r.turn(ctx, s)
		}
		cancel()
	}
}

// choose is the source to play now; "" when there is none yet.
func (s *sources) choose(playing string) string {
	after := backAfter
	if !s.shown {
		after = firstAfter
	}
	if s.fit(fromMain) && (playing == "" || playing == fromMain || s.main.steady(after)) {
		return fromMain
	}
	if playing == "" && time.Since(s.began) < startGrace {
		return ""
	}
	if s.fit(fromSpare) {
		return fromSpare
	}
	if s.clip != nil {
		return fromClip
	}
	return ""
}

func (s *sources) tap(name string) *tap {
	switch name {
	case fromMain:
		return s.main
	case fromSpare:
		return s.spare
	}
	return s.clip
}

// turn plays one source until it fails, changes, or a better one is there.
func (r *runner) turn(ctx context.Context, s *sources) {
	r.mu.Lock()
	playing := r.from
	r.mu.Unlock()
	name := s.choose(playing)
	if name == "" {
		r.lost(s.main.why(), time.Since(s.began) > startGrace)
		sleep(ctx, 200*time.Millisecond)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t := s.tap(name)
	if name == fromClip {
		go t.run(ctx)
	}
	q := newQueue(encodeQueue)
	defer q.close()
	had := t.attach(func(b []byte) { q.push(b) })
	defer t.detach()
	if name == fromClip {
		had = 2 * time.Second // it is Nodo's own: its first pictures tell everything
	}
	head, media, err := identify(ctx, r.ffmpeg, q, had)
	if err != nil {
		if ctx.Err() == nil {
			f := fault{code: codeSignal}
			if ff, ok := err.(fault); ok {
				f = ff
			}
			if name == fromClip && t.why().detail != "" {
				f = t.why()
			}
			r.lost(f, true)
			s.bad[name] = time.Now().Add(10 * time.Second)
			r.mu.Lock()
			r.from = "" // the next turn chooses afresh
			r.mu.Unlock()
			sleep(ctx, time.Second)
		}
		return
	}
	e := newEpoch(name, media, fromPicture(head))
	defer e.end()
	w := newWatch()
	w.feed(head)
	w.sps, w.next = nil, nil // the sample may hold a change; what comes next is what counts
	r.publish(e)
	s.shown = s.shown || name == fromMain
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	chunks := make(chan []byte)
	go func() {
		for {
			b, ok := q.pop(ctx)
			if !ok {
				return
			}
			select {
			case chunks <- b:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-chunks:
			if layout, picture := w.feed(b); layout || picture && r.copying() {
				return
			}
			e.write(b)
		case <-tick.C:
			if t.alive() {
				r.found()
				if next := s.choose(name); next == fromMain && name != fromMain || name == fromClip && next == fromSpare {
					return
				}
				continue
			}
			if next := s.choose(name); next != "" && next != name {
				return
			}
			r.lost(t.why(), true)
			if t.quiet() > giveUp {
				r.mu.Lock()
				r.from = ""
				r.mu.Unlock()
				return
			}
		}
	}
}

// copying says whether some quality sends the video as it comes.
func (r *runner) copying() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rd := range r.quals {
		rd.mu.Lock()
		c := rd.plan != nil && rd.plan.Copy
		rd.mu.Unlock()
		if c {
			return true
		}
	}
	return false
}

func (r *runner) lost(f fault, say bool) {
	if !say {
		return
	}
	r.mu.Lock()
	r.fault = f
	r.stats.source("", time.Now())
	r.mu.Unlock()
}

func (r *runner) found() {
	r.mu.Lock()
	if r.fault.code != "" {
		r.fault = fault{}
		r.stats.source(r.from, time.Now())
	}
	r.mu.Unlock()
}
