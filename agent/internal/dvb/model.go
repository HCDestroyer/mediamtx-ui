// Package dvb receives satellite transponders (DVB-S, DVB-S2 and DVB-S2X) through the Linux DVB API
// (/dev/dvb/adapterN/frontend0, demux0 and dvr0): the same interface Astra, DVBlast and TSDuck use, with no
// external program. One adapter is tuned once and shared by every service that reads it.
package dvb

import (
	"fmt"
	"regexp"
	"strings"
)

// Adapter is a saved receiver: which card, and which transponder it is tuned to.
type Adapter struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Adapter  int    `json:"adapter"`
	Frontend int    `json:"frontend,omitempty"`
	Tune     Tune   `json:"tune"`
}

// Tune is everything needed to lock a transponder.
type Tune struct {
	// System is "dvbs" or "dvbs2". DVB-S2X is received as "dvbs2": the Linux API has no separate system for it and
	// the driver detects the extended modes on its own.
	System string `json:"system"`
	// FreqMHz is the transponder frequency as published (downlink), not the intermediate frequency.
	FreqMHz int `json:"freqMhz"`
	// Pol is H, V, L (left circular) or R (right circular).
	Pol string `json:"pol"`
	// SymbolRateKsps is the symbol rate in thousands of symbols per second (27500).
	SymbolRateKsps int `json:"symbolRateKsps"`
	// The following default to "auto".
	Modulation string `json:"modulation,omitempty"` // auto, qpsk, 8psk, 16apsk, 32apsk
	FEC        string `json:"fec,omitempty"`        // auto, 1/2, 2/3, 3/4, 5/6, 7/8, 8/9, 9/10, 3/5, 4/5
	Rolloff    string `json:"rolloff,omitempty"`    // auto, 35, 25, 20
	Pilot      string `json:"pilot,omitempty"`      // auto, on, off
	Inversion  string `json:"inversion,omitempty"`  // auto, on, off
	// StreamID selects one stream of a multistream transponder (input stream identifier); nil means none.
	StreamID *int   `json:"streamId,omitempty"`
	LNB      LNB    `json:"lnb"`
	DiSEqC   DiSEqC `json:"diseqc"`
}

// LNB describes the converter. Universal is the common one: 9750 / 10600 MHz switching at 11700 MHz with a 22 kHz tone.
type LNB struct {
	Type string `json:"type"` // universal (default), single, custom
	// LOF1, LOF2 and SLOF are in MHz. Universal fixes them; single uses LOF1; custom uses all three (LOF2 and SLOF
	// zero mean a single band).
	LOF1 int `json:"lof1,omitempty"`
	LOF2 int `json:"lof2,omitempty"`
	SLOF int `json:"slof,omitempty"`
}

// DiSEqC selects the satellite on a switch.
type DiSEqC struct {
	// Port is the committed port 1-4 (A-D); 0 sends nothing.
	Port int `json:"port,omitempty"`
	// ToneBurst is "a" or "b" for a simple 2-way switch; empty sends none.
	ToneBurst string `json:"toneBurst,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Normalize fills the defaults.
func (a *Adapter) Normalize() {
	a.ID = strings.TrimSpace(a.ID)
	a.Name = strings.TrimSpace(a.Name)
	t := &a.Tune
	t.System = strings.ToLower(strings.TrimSpace(t.System))
	if t.System == "" {
		t.System = "dvbs2"
	}
	t.Pol = strings.ToUpper(strings.TrimSpace(t.Pol))
	for _, f := range []*string{&t.Modulation, &t.FEC, &t.Rolloff, &t.Pilot, &t.Inversion} {
		*f = strings.ToLower(strings.TrimSpace(*f))
		if *f == "" {
			*f = "auto"
		}
	}
	t.LNB.Type = strings.ToLower(strings.TrimSpace(t.LNB.Type))
	if t.LNB.Type == "" {
		t.LNB.Type = "universal"
	}
	t.DiSEqC.ToneBurst = strings.ToLower(strings.TrimSpace(t.DiSEqC.ToneBurst))
}

// Validate checks that the adapter can be tuned.
func (a Adapter) Validate() error {
	if !idPattern.MatchString(a.ID) {
		return fmt.Errorf("id must be 1-40 characters: lowercase letters, digits, - and _")
	}
	if a.Adapter < 0 || a.Adapter > 63 || a.Frontend < 0 || a.Frontend > 63 {
		return fmt.Errorf("adapter and frontend must be between 0 and 63")
	}
	t := a.Tune
	if t.System != "dvbs" && t.System != "dvbs2" {
		return fmt.Errorf("system must be dvbs or dvbs2 (DVB-S2X is received as dvbs2)")
	}
	if t.FreqMHz < 950 || t.FreqMHz > 14000 {
		return fmt.Errorf("frequency must be the transponder frequency in MHz (for example 11880), got %d", t.FreqMHz)
	}
	if !strings.Contains("HVLR", t.Pol) || len(t.Pol) != 1 {
		return fmt.Errorf("polarization must be H, V, L or R")
	}
	if t.SymbolRateKsps < 1000 || t.SymbolRateKsps > 70000 {
		return fmt.Errorf("symbol rate must be in ksym/s between 1000 and 70000, for example 27500")
	}
	if err := oneOf("modulation", t.Modulation, "auto", "qpsk", "8psk", "16apsk", "32apsk"); err != nil {
		return err
	}
	if t.System == "dvbs" && t.Modulation != "auto" && t.Modulation != "qpsk" {
		return fmt.Errorf("DVB-S is QPSK only")
	}
	if err := oneOf("fec", t.FEC, "auto", "1/2", "2/3", "3/4", "5/6", "7/8", "8/9", "9/10", "3/5", "4/5"); err != nil {
		return err
	}
	if err := oneOf("rolloff", t.Rolloff, "auto", "35", "25", "20"); err != nil {
		return err
	}
	if err := oneOf("pilot", t.Pilot, "auto", "on", "off"); err != nil {
		return err
	}
	if err := oneOf("inversion", t.Inversion, "auto", "on", "off"); err != nil {
		return err
	}
	if t.StreamID != nil && (*t.StreamID < 0 || *t.StreamID > 255) {
		return fmt.Errorf("streamId must be between 0 and 255")
	}
	if t.DiSEqC.Port < 0 || t.DiSEqC.Port > 4 {
		return fmt.Errorf("the DiSEqC port must be 0 (none) or 1 to 4")
	}
	if err := oneOf("tone burst", t.DiSEqC.ToneBurst, "", "a", "b"); err != nil {
		return err
	}
	switch t.LNB.Type {
	case "universal":
	case "single":
		if t.LNB.LOF1 <= 0 {
			return fmt.Errorf("a single-band LNB needs its local oscillator (lof1, in MHz)")
		}
	case "custom":
		if t.LNB.LOF1 <= 0 || (t.LNB.LOF2 > 0) != (t.LNB.SLOF > 0) {
			return fmt.Errorf("a custom LNB needs lof1, and lof2 together with slof for two bands")
		}
	default:
		return fmt.Errorf("lnb type must be universal, single or custom")
	}
	if _, err := a.Plan(); err != nil {
		return err
	}
	return nil
}

func oneOf(what, v string, allowed ...string) error {
	for _, a := range allowed {
		if v == a {
			return nil
		}
	}
	return fmt.Errorf("%s must be one of %s", what, strings.Join(allowed, ", "))
}

// Plan is the hardware settings that follow from a Tune.
type Plan struct {
	IFkHz     uint32 // intermediate frequency the tuner is asked for
	HighBand  bool   // 22 kHz tone on
	Voltage18 bool   // 18 V (horizontal or left), otherwise 13 V
	DiSEqC    []byte // committed-switch command, empty when none
	Burst     string // "", "a" or "b"
}

// Plan works out the LNB settings: which oscillator, the tone, the voltage and the DiSEqC bytes.
func (a Adapter) Plan() (Plan, error) {
	t := a.Tune
	var lof int
	var high bool
	switch t.LNB.Type {
	case "universal":
		if t.FreqMHz >= 11700 {
			lof, high = 10600, true
		} else {
			lof = 9750
		}
	case "single":
		lof = t.LNB.LOF1
	case "custom":
		lof = t.LNB.LOF1
		if t.LNB.SLOF > 0 && t.FreqMHz >= t.LNB.SLOF {
			lof, high = t.LNB.LOF2, true
		}
	}
	ifMHz := t.FreqMHz - lof
	if ifMHz < 0 {
		ifMHz = -ifMHz // a C-band LNB sits above the signal
	}
	if ifMHz < 950 || ifMHz > 2150 {
		return Plan{}, fmt.Errorf("the intermediate frequency would be %d MHz, outside 950-2150: check the frequency and the LNB", ifMHz)
	}
	p := Plan{IFkHz: uint32(ifMHz) * 1000, HighBand: high, Voltage18: t.Pol == "H" || t.Pol == "L", Burst: t.DiSEqC.ToneBurst}
	if port := t.DiSEqC.Port; port > 0 {
		// Framing E0 (master, no reply), address 10 (any LNB/switcher), command 38 (write N0), then the committed
		// byte: F0 | port<<2 | polarization<<1 | band.
		data := byte(0xF0) | byte(port-1)<<2
		if p.Voltage18 {
			data |= 2
		}
		if high {
			data |= 1
		}
		p.DiSEqC = []byte{0xE0, 0x10, 0x38, data}
	}
	return p, nil
}
