// Package capture gives the booth's audio as PCM: a sound card input, what an output plays (loopback, to take what
// ZaraRadio or RadioBOSS play without cables), or a test tone. On Windows it uses WASAPI in shared mode, in Go
// without C code.
package capture

import (
	"errors"
	"strconv"
	"strings"
)

// Format is the PCM a source gives: interleaved 32-bit float samples.
type Format struct {
	Rate     int `json:"rate"`
	Channels int `json:"channels"`
}

// Device is an audio endpoint the booth can take sound from.
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Loopback bool   `json:"loopback"` // what an output device plays
	Default  bool   `json:"default"`
}

// Source gives PCM in blocks of about 10 ms.
type Source interface {
	Format() Format
	// Read waits for the next block. The samples are interleaved and valid until the next Read.
	Read() ([]float32, error)
	// Name is the device's name, as people know it.
	Name() string
	Close() error
}

// Input ids besides a device's own id.
const (
	DefaultInput    = "default"  // the default recording device (microphone or line in)
	DefaultLoopback = "loopback" // what the default output device plays
	ToneInput       = "tone"     // a 440 Hz test tone at -12 dBFS; "tone:<hz>" for another pitch
)

// ErrUnsupported is returned where this system has no sound capture yet.
var ErrUnsupported = errors.New("this system has no sound capture yet: use the test tone")

// ErrClosed is what Read returns after Close.
var ErrClosed = errors.New("capture closed")

// Open opens an input by id: a device id from Devices, DefaultInput, DefaultLoopback or ToneInput.
func Open(id string) (Source, error) {
	if id == ToneInput || strings.HasPrefix(id, ToneInput+":") {
		hz := 440.0
		if s, ok := strings.CutPrefix(id, ToneInput+":"); ok {
			v, err := strconv.ParseFloat(s, 64)
			if err != nil || v <= 0 || v > 20000 {
				return nil, errors.New("tone: the pitch goes from 1 to 20000 Hz")
			}
			hz = v
		}
		return NewTone(hz, 48000, 2), nil
	}
	return openDevice(id)
}

// Devices lists the inputs: recording devices first, then outputs to take with loopback.
func Devices() ([]Device, error) {
	return listDevices()
}
