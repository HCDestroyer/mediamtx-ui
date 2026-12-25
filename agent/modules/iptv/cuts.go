package iptv

import (
	"context"
	"sync"
	"time"
)

// Cuts: a stream is one request that lasts for hours, so what lets it start (the account, the device) is looked at
// again while it plays. What changes in the panel cuts at once; what changes by itself (a term that ends, a payment
// that does not come) is seen by a round every cutsEvery.

const cutsEvery = 30 * time.Second

func (m *Module) runCuts(ctx context.Context) {
	t := time.NewTicker(cutsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.cutEnded()
		}
	}
}

// cutEnded stops the streams of the accounts that may not watch any more and of the devices that are not theirs.
func (m *Module) cutEnded() {
	for sub, devices := range m.screens.watching() {
		v, err := m.store.Subscriber(sub)
		if err != nil && err != ErrNotFound {
			continue // the database is busy: the next round looks again
		}
		// The operator's own channel stays open for an account cut for not paying.
		if err == ErrNotFound || !m.store.CanWatch(v) && !(v.State == StateCut && m.config().CutChannel > 0) {
			m.screens.kick(sub)
			continue
		}
		for _, id := range devices {
			if !m.deviceOf(id, sub) {
				m.kickDevice(id)
			}
		}
	}
	for _, id := range m.listeners.devices() {
		d, err := m.store.Device(id)
		if err != nil && err != ErrNotFound {
			continue
		}
		sub, serr := m.store.Subscriber(d.SubscriberID)
		if err != nil || d.State != DevEnabled || serr == nil && !m.store.CanWatch(sub) {
			m.listeners.kick(id, listenRadio)
		}
	}
}

func (m *Module) deviceOf(id, sub int64) bool {
	d, err := m.store.Device(id)
	return err == nil && d.State == DevEnabled && d.SubscriberID == sub || err != nil && err != ErrNotFound
}

// kickDevice ends everything a device has open.
func (m *Module) kickDevice(id int64) {
	m.screens.kickDevice(id)
	m.listeners.kick(id, listenRadio)
}

// listeners are the long answers a device holds that are not screens: the radio and the live events. A device needs
// one of each; a few more cover a reconnection before the old connection dies, and several tabs of the web TV.
type listeners struct {
	mu   sync.Mutex
	open map[int64][]*listener
}

type listener struct {
	kind   string
	cancel context.CancelFunc
}

const (
	listenRadio  = "radio"
	listenEvents = "events"

	maxRadios = 2
	maxEvents = 4
)

// add opens one for a device; past max, the oldest of its kind ends. The caller calls done when it is over.
func (l *listeners) add(ctx context.Context, device int64, kind string, max int) (_ context.Context, done func()) {
	ctx, cancel := context.WithCancel(ctx)
	it := &listener{kind: kind, cancel: cancel}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[int64][]*listener{}
	}
	same := 0
	for _, o := range l.open[device] {
		if o.kind == kind {
			same++
		}
	}
	for i := 0; same >= max && i < len(l.open[device]); {
		if o := l.open[device][i]; o.kind == kind {
			o.cancel()
			l.drop(device, o)
			same--
			continue
		}
		i++
	}
	l.open[device] = append(l.open[device], it)
	return ctx, func() {
		cancel()
		l.mu.Lock()
		defer l.mu.Unlock()
		l.drop(device, it)
	}
}

func (l *listeners) drop(device int64, it *listener) {
	list := l.open[device]
	for i, o := range list {
		if o == it {
			l.open[device] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(l.open[device]) == 0 {
		delete(l.open, device)
	}
}

// kick ends the ones of a kind.
func (l *listeners) kick(device int64, kind string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, o := range append([]*listener(nil), l.open[device]...) {
		if o.kind == kind {
			o.cancel()
			l.drop(device, o)
		}
	}
}

func (l *listeners) devices() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]int64, 0, len(l.open))
	for id := range l.open {
		out = append(out, id)
	}
	return out
}
