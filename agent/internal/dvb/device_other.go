//go:build !linux

package dvb

import "fmt"

// OpenDevice is not available outside Linux: DVB cards are reached through the Linux DVB API.
func OpenDevice(Adapter) (Device, error) { return nil, fmt.Errorf("DVB receivers need Linux") }

// Found is a receiver the system exposes.
type Found struct {
	Adapter  int    `json:"adapter"`
	Frontend int    `json:"frontend"`
	Name     string `json:"name"`
}

// Detect lists nothing outside Linux.
func Detect() []Found { return nil }
