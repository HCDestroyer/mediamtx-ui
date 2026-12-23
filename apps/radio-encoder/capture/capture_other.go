//go:build !windows

package capture

// Linux and macOS capture come later (PipeWire/ALSA, CoreAudio): the cloud booth takes its sound from the
// network and files, and the test tone works everywhere.

func listDevices() ([]Device, error) { return nil, nil }

func openDevice(string) (Source, error) { return nil, ErrUnsupported }
