package capture

import "errors"

// Sink plays PCM on a sound card: the booth's monitor, which lets the operator hear the air on the booth's
// speakers or headphones.
type Sink interface {
	// Write queues interleaved samples in the format the sink was opened with; it never blocks. A sink kept fed
	// stays a few tens of milliseconds behind; one fed faster than it plays drops the oldest sound.
	Write(b []float32)
	// Err says why the sink stopped (the device was unplugged), nil while it plays.
	Err() error
	Name() string
	Close() error
}

// DefaultOutput is the default playback device.
const DefaultOutput = "default"

// ErrNoPlayback is returned where this system has no sound playback yet.
var ErrNoPlayback = errors.New("this system has no sound playback yet")

// OpenOutput opens a playback device for PCM in format f: DefaultOutput, or an output id from Devices (the ones
// with Loopback set).
func OpenOutput(id string, f Format) (Sink, error) {
	if f.Rate <= 0 || f.Channels <= 0 {
		return nil, errors.New("no sound format to play")
	}
	return openOutput(id, f)
}
