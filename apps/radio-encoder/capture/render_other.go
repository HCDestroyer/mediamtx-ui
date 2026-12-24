//go:build !windows

package capture

func openOutput(string, Format) (Sink, error) { return nil, ErrNoPlayback }
