//go:build windows

package capture

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The monitor's playback, WASAPI in shared mode: the format the air has is asked of Windows, which converts it to
// the device's. The device is kept about renderAhead ahead; Write's queue is trimmed when it grows past
// renderKeep, so the monitor never drifts behind the air.

var iidIAudioRenderClient = guid("{F294ACFC-3146-4483-A7BF-ADDCA7C260E2}")

const (
	renderBuffer = 100 * time.Millisecond
	renderAhead  = 40 * time.Millisecond
	renderLow    = 10 * time.Millisecond // below this the device gets silence rather than run dry
	renderKeep   = 250 * time.Millisecond
	renderTrim   = 60 * time.Millisecond
)

type renderer struct {
	name string
	f    Format

	mu    sync.Mutex
	queue []float32
	err   error

	stop chan struct{}
	once sync.Once
	done chan struct{}
}

func openOutput(id string, f Format) (Sink, error) {
	wid := ""
	switch {
	case id == "" || id == DefaultOutput || id == DefaultLoopback:
	case strings.HasPrefix(id, outPrefix):
		wid = id[len(outPrefix):]
	default:
		return nil, fmt.Errorf("%q is not a playback device", id)
	}
	r := &renderer{f: f, stop: make(chan struct{}), done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		defer close(r.done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := comInit(); err != nil {
			ready <- err
			return
		}
		defer windows.CoUninitialize()
		r.run(wid, ready)
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return r, nil
}

func (r *renderer) run(wid string, ready chan<- error) {
	e, err := newEnumerator()
	if err != nil {
		ready <- err
		return
	}
	defer e.release()
	var dev *com
	if wid == "" {
		dev, err = defaultEndpoint(e, eRender)
	} else {
		dev, err = endpointByID(e, wid)
	}
	if err != nil {
		ready <- err
		return
	}
	defer dev.release()
	r.name = deviceName(dev)
	client, err := activateClient(dev)
	if err != nil {
		ready <- err
		return
	}
	defer client.release()
	ch := uint16(r.f.Channels)
	mask := uint32(0)
	switch ch {
	case 1:
		mask = 4 // front center
	case 2:
		mask = 3
	}
	want := waveFormatExt{tag: formatExt, channels: ch, samplesPerSec: uint32(r.f.Rate),
		avgBytesPerSec: uint32(r.f.Rate) * uint32(ch) * 4, blockAlign: ch * 4, bitsPerSample: 32, size: 22,
		validBits: 32, channelMask: mask, subFormat: subtypeFloat}
	if err := clientInit(client, streamAutoPCM|streamSRC, int64(renderBuffer/100), unsafe.Pointer(&want)); err != nil {
		ready <- err
		return
	}
	var size uint32
	if err := client.call(4, uintptr(unsafe.Pointer(&size))); err != nil { // GetBufferSize
		ready <- err
		return
	}
	var rc *com
	if err := client.call(14, uintptr(unsafe.Pointer(&iidIAudioRenderClient)), uintptr(unsafe.Pointer(&rc))); err != nil {
		ready <- err
		return
	}
	defer rc.release()
	if err := clientStart(client); err != nil {
		ready <- err
		return
	}
	defer func() { _ = clientStop(client) }()
	revert := proAudio()
	defer revert()
	ready <- nil
	if err := r.loop(client, rc, size); err != nil {
		r.mu.Lock()
		r.err = err
		r.mu.Unlock()
	}
}

func (r *renderer) loop(client, rc *com, size uint32) error {
	frames := func(d time.Duration) uint32 { return uint32(d.Seconds() * float64(r.f.Rate)) }
	ahead, low := min(frames(renderAhead), size), frames(renderLow)
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return nil
		case <-t.C:
		}
		var padding uint32
		if err := client.call(6, uintptr(unsafe.Pointer(&padding))); err != nil { // GetCurrentPadding
			return err
		}
		if padding >= ahead {
			continue
		}
		n := ahead - padding
		r.mu.Lock()
		have := uint32(len(r.queue) / r.f.Channels)
		r.mu.Unlock()
		if have < n && padding+have >= low {
			n = have // what there is: the device still has enough to wait for more
		}
		if n == 0 {
			continue
		}
		var data unsafe.Pointer
		if err := rc.call(3, uintptr(n), uintptr(unsafe.Pointer(&data))); err != nil { // GetBuffer
			return err
		}
		out := unsafe.Slice((*float32)(data), int(n)*r.f.Channels)
		r.mu.Lock()
		k := copy(out, r.queue)
		r.queue = r.queue[k:]
		r.mu.Unlock()
		clear(out[k:])                                    // short: silence rather than a click of old memory
		if err := rc.call(4, uintptr(n), 0); err != nil { // ReleaseBuffer
			return err
		}
	}
}

func (r *renderer) Write(b []float32) {
	keep := int(renderKeep.Seconds()*float64(r.f.Rate)) * r.f.Channels
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queue = append(r.queue, b...)
	if len(r.queue) > keep { // behind the air: drop the oldest
		trim := int(renderTrim.Seconds()*float64(r.f.Rate)) * r.f.Channels
		r.queue = append(r.queue[:0:0], r.queue[len(r.queue)-trim:]...)
	}
}

func (r *renderer) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err == nil {
		select {
		case <-r.done:
			return errors.New("the monitor stopped")
		default:
		}
	}
	return r.err
}

func (r *renderer) Name() string { return r.name }

func (r *renderer) Close() error {
	r.once.Do(func() { close(r.stop) })
	<-r.done
	return nil
}
