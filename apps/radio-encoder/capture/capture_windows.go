//go:build windows

package capture

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Device ids: "in:" or "out:" (an output taken with loopback) and the WASAPI endpoint id.
const (
	inPrefix  = "in:"
	outPrefix = "out:"
	// wantRate and wantChannels are asked of Windows, which converts in shared mode; a device that refuses gives its
	// own mix format, which FFmpeg converts.
	wantRate     = 48000
	wantChannels = 2
	bufferDur    = 200 * time.Millisecond
	pollEvery    = 5 * time.Millisecond
	// idleFill: a loopback gets no packets while nothing plays; after this long without any the source makes
	// silence, so the station stays on the air with a steady clock.
	idleFill = 60 * time.Millisecond
)

// comInit starts COM on this thread (multithreaded apartment); S_FALSE says it was already started.
func comInit() error {
	err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	if errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return nil
	}
	return err
}

// withCOM runs f on a thread of its own with COM started (multithreaded apartment).
func withCOM(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := comInit(); err != nil {
			done <- err
			return
		}
		defer windows.CoUninitialize()
		done <- f()
	}()
	return <-done
}

func listDevices() ([]Device, error) {
	var out []Device
	err := withCOM(func() error {
		e, err := newEnumerator()
		if err != nil {
			return err
		}
		defer e.release()
		for _, flow := range []uint32{eCapture, eRender} {
			def := ""
			if d, err := defaultEndpoint(e, flow); err == nil {
				def = deviceID(d)
				d.release()
			}
			ds, err := enumEndpoints(e, flow)
			if err != nil {
				return err
			}
			for _, d := range ds {
				id := deviceID(d)
				name := deviceName(d)
				d.release()
				if name == "" {
					name = id
				}
				prefix := inPrefix
				if flow == eRender {
					prefix = outPrefix
				}
				out = append(out, Device{ID: prefix + id, Name: name, Loopback: flow == eRender, Default: id == def})
			}
		}
		return nil
	})
	return out, err
}

// wasapi is a running capture.
type wasapi struct {
	name   string
	f      Format
	blocks chan []float32
	errc   chan error
	stop   chan struct{}
	once   sync.Once
	done   chan struct{}
}

func openDevice(id string) (Source, error) {
	flow, wid := uint32(eCapture), ""
	switch {
	case id == DefaultInput || id == "":
	case id == DefaultLoopback:
		flow = eRender
	case strings.HasPrefix(id, inPrefix):
		wid = id[len(inPrefix):]
	case strings.HasPrefix(id, outPrefix):
		flow, wid = eRender, id[len(outPrefix):]
	default:
		return nil, fmt.Errorf("unknown input %q", id)
	}
	w := &wasapi{blocks: make(chan []float32, 64), errc: make(chan error, 1), stop: make(chan struct{}),
		done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		defer close(w.done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := comInit(); err != nil {
			ready <- err
			return
		}
		defer windows.CoUninitialize()
		w.run(flow, wid, ready)
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return w, nil
}

func (w *wasapi) run(flow uint32, wid string, ready chan<- error) {
	e, err := newEnumerator()
	if err != nil {
		ready <- err
		return
	}
	defer e.release()
	var dev *com
	if wid == "" {
		dev, err = defaultEndpoint(e, flow)
	} else {
		dev, err = endpointByID(e, wid)
	}
	if err != nil {
		ready <- err
		return
	}
	defer dev.release()
	w.name = deviceName(dev)
	client, err := activateClient(dev)
	if err != nil {
		ready <- err
		return
	}
	defer client.release()
	var flags uint32
	if flow == eRender {
		flags = streamLoopback
	}
	conv, err := w.initClient(client, flags)
	if err != nil {
		ready <- err
		return
	}
	cc, err := clientCapture(client)
	if err != nil {
		ready <- err
		return
	}
	defer cc.release()
	if err := clientStart(client); err != nil {
		ready <- err
		return
	}
	defer func() { _ = clientStop(client) }()
	revert := proAudio()
	defer revert()
	ready <- nil
	if err := w.loop(cc, conv); err != nil {
		w.errc <- err
	}
}

// initClient asks for float 48 kHz stereo (Windows converts), or else takes the device's mix format.
func (w *wasapi) initClient(client *com, flags uint32) (func(unsafe.Pointer, int) []float32, error) {
	want := waveFormatExt{tag: formatExt, channels: wantChannels, samplesPerSec: wantRate,
		avgBytesPerSec: wantRate * wantChannels * 4, blockAlign: wantChannels * 4, bitsPerSample: 32, size: 22,
		validBits: 32, channelMask: 3, subFormat: subtypeFloat}
	if clientInit(client, flags|streamAutoPCM|streamSRC, int64(bufferDur/100), unsafe.Pointer(&want)) == nil {
		w.f = Format{Rate: wantRate, Channels: wantChannels}
		return converter(&want)
	}
	mix, free, err := clientMixFormat(client)
	if err != nil {
		return nil, err
	}
	defer free()
	conv, err := converter(mix)
	if err != nil {
		return nil, err
	}
	if err := clientInit(client, flags, int64(bufferDur/100), unsafe.Pointer(mix)); err != nil {
		return nil, err
	}
	w.f = Format{Rate: int(mix.samplesPerSec), Channels: int(mix.channels)}
	return conv, nil
}

// converter turns a WASAPI buffer of n frames into float samples.
func converter(f *waveFormatExt) (func(unsafe.Pointer, int) []float32, error) {
	ch := int(f.channels)
	isFloat := f.tag == formatFloat || (f.tag == formatExt && f.subFormat == subtypeFloat)
	isPCM := f.tag == formatPCM || (f.tag == formatExt && f.subFormat == subtypePCM)
	var buf []float32
	out := func(n int) []float32 {
		buf = make([]float32, n*ch) // a new block each time: it goes to a channel
		return buf
	}
	switch {
	case isFloat && f.bitsPerSample == 32:
		return func(p unsafe.Pointer, n int) []float32 {
			b := out(n)
			copy(b, unsafe.Slice((*float32)(p), n*ch))
			return b
		}, nil
	case isPCM && f.bitsPerSample == 16:
		return func(p unsafe.Pointer, n int) []float32 {
			b := out(n)
			for i, v := range unsafe.Slice((*int16)(p), n*ch) {
				b[i] = float32(v) / 32768
			}
			return b
		}, nil
	case isPCM && f.bitsPerSample == 32:
		return func(p unsafe.Pointer, n int) []float32 {
			b := out(n)
			for i, v := range unsafe.Slice((*int32)(p), n*ch) {
				b[i] = float32(float64(v) / 2147483648)
			}
			return b
		}, nil
	case isPCM && f.bitsPerSample == 24:
		return func(p unsafe.Pointer, n int) []float32 {
			b := out(n)
			raw := unsafe.Slice((*byte)(p), n*ch*3)
			for i := range b {
				v := int32(raw[i*3])<<8 | int32(raw[i*3+1])<<16 | int32(raw[i*3+2])<<24
				b[i] = float32(float64(v) / 2147483648)
			}
			return b
		}, nil
	}
	return nil, fmt.Errorf("the sound device uses a format this booth does not read (%d bits, tag %#x)", f.bitsPerSample, f.tag)
}

func (w *wasapi) loop(cc *com, conv func(unsafe.Pointer, int) []float32) error {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	last := time.Now() // the time the audio given so far reaches
	for {
		select {
		case <-w.stop:
			return nil
		case <-t.C:
		}
		got := false
		for {
			n, err := captureNext(cc)
			if err != nil {
				return err
			}
			if n == 0 {
				break
			}
			data, frames, flags, err := captureBuffer(cc)
			if err != nil {
				return err
			}
			var b []float32
			if flags&bufferSilent != 0 || data == nil {
				b = make([]float32, int(frames)*w.f.Channels)
			} else {
				b = conv(data, int(frames))
			}
			if err := captureRelease(cc, frames); err != nil {
				return err
			}
			w.push(b)
			got = true
		}
		now := time.Now()
		if got {
			last = now
		} else if gap := now.Sub(last); gap >= idleFill {
			if gap > time.Second { // the computer slept: that time is gone
				gap, last = time.Second, now.Add(-time.Second)
			}
			frames := int(gap.Seconds() * float64(w.f.Rate))
			w.push(make([]float32, frames*w.f.Channels))
			last = last.Add(time.Duration(float64(frames) / float64(w.f.Rate) * float64(time.Second)))
		}
	}
}

// push hands a block to Read; when Read falls behind, the oldest block goes.
func (w *wasapi) push(b []float32) {
	for {
		select {
		case w.blocks <- b:
			return
		default:
		}
		select {
		case <-w.blocks:
		default:
		}
	}
}

func (w *wasapi) Format() Format { return w.f }
func (w *wasapi) Name() string   { return w.name }

func (w *wasapi) Read() ([]float32, error) {
	select {
	case b := <-w.blocks:
		return b, nil
	case err := <-w.errc:
		w.errc <- err
		return nil, err
	case <-w.stop:
		return nil, ErrClosed
	}
}

func (w *wasapi) Close() error {
	w.once.Do(func() { close(w.stop) })
	<-w.done
	return nil
}
