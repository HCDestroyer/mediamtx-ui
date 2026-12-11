//go:build linux

package dvb

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// ioctl request numbers, built the way <asm-generic/ioctl.h> does.
const (
	iocNone  = 0
	iocWrite = 1
	iocRead  = 2
)

func ioc(dir, typ, nr, size uintptr) uintptr { return dir<<30 | size<<16 | typ<<8 | nr }

const dvbType = 'o'

var (
	feGetInfo        = ioc(iocRead, dvbType, 61, 168) // struct dvb_frontend_info
	feDiseqcMaster   = ioc(iocWrite, dvbType, 63, 7)  // struct dvb_diseqc_master_cmd
	feDiseqcBurst    = ioc(iocNone, dvbType, 65, 0)
	feSetTone        = ioc(iocNone, dvbType, 66, 0)
	feSetVoltage     = ioc(iocNone, dvbType, 67, 0)
	feReadStatus     = ioc(iocRead, dvbType, 69, 4)
	feReadSignal     = ioc(iocRead, dvbType, 71, 2)
	feReadSNR        = ioc(iocRead, dvbType, 72, 2)
	feSetProperty    = ioc(iocWrite, dvbType, 82, unsafe.Sizeof(dtvProperties{}))
	dmxStart         = ioc(iocNone, dvbType, 41, 0)
	dmxSetFilter     = ioc(iocWrite, dvbType, 44, unsafe.Sizeof(dmxPESFilter{}))
	dmxSetBufferSize = ioc(iocNone, dvbType, 45, 0)
)

// Frontend property commands and values (linux/dvb/frontend.h).
const (
	dtvTune           = 1
	dtvClear          = 2
	dtvFrequency      = 3
	dtvModulation     = 4
	dtvInversion      = 6
	dtvSymbolRate     = 8
	dtvInnerFEC       = 9
	dtvPilot          = 12
	dtvRolloff        = 13
	dtvDeliverySystem = 17
	dtvStreamID       = 42

	sysDVBS  = 5
	sysDVBS2 = 6

	fecAuto = 9

	feHasLock = 0x10

	voltage13  = 0
	voltage18  = 1
	toneOn     = 0
	toneOff    = 1
	burstMiniA = 0
	burstMiniB = 1
)

type dtvProperty struct {
	cmd      uint32
	reserved [3]uint32
	u        [48 + unsafe.Sizeof(uintptr(0))]byte // union: 32-byte buffer, length, 3 words, pointer
	result   int32
}

type dtvProperties struct {
	num   uint32
	props unsafe.Pointer
}

type dmxPESFilter struct {
	pid     uint16
	_       uint16
	input   uint32
	output  uint32
	pesType uint32
	flags   uint32
}

const (
	dmxInFrontend = 0
	dmxOutTSTap   = 2
	dmxPESOther   = 20
	dmxImmediate  = 4
	allPIDs       = 0x2000
	dvrBuffer     = 8 << 20
)

// ctlVal runs an ioctl whose argument is a plain value. It goes through SyscallConn instead of Fd(), which would
// switch the file back to blocking mode and break read deadlines.
func ctlVal(f *os.File, req, val uintptr) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ierr error
	if err := rc.Control(func(fd uintptr) {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, val); e != 0 {
			ierr = e
		}
	}); err != nil {
		return err
	}
	return ierr
}

// ctlPtr runs an ioctl whose argument is a pointer to a structure. The pointer stays a pointer until the call, so the
// garbage collector keeps the structure alive and valid.
func ctlPtr(f *os.File, req uintptr, p unsafe.Pointer) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ierr error
	if err := rc.Control(func(fd uintptr) {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(p)); e != 0 {
			ierr = e
		}
	}); err != nil {
		return err
	}
	return ierr
}

// OpenDevice is the Opener for real hardware.
func OpenDevice(a Adapter) (Device, error) {
	path := fmt.Sprintf("/dev/dvb/adapter%d/frontend%d", a.Adapter, a.Frontend)
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s does not exist: is the card's driver loaded?", path)
		}
		return nil, err
	}
	return &device{fe: f, adapter: a.Adapter, frontend: a.Frontend}, nil
}

type device struct {
	fe       *os.File
	adapter  int
	frontend int
}

func (d *device) Close() error { return d.fe.Close() }

// properties builds the list of settings for a tune, in the order the kernel expects.
func tuneProperties(a Adapter, p Plan) [][2]uint32 {
	t := a.Tune
	system := uint32(sysDVBS2)
	if t.System == "dvbs" {
		system = sysDVBS
	}
	props := [][2]uint32{
		{dtvClear, 0},
		{dtvDeliverySystem, system},
		{dtvFrequency, p.IFkHz},
		{dtvModulation, modulation(t.Modulation, t.System)},
		{dtvInversion, tri(t.Inversion, 0, 1, 2)},
		{dtvSymbolRate, uint32(t.SymbolRateKsps) * 1000},
		{dtvInnerFEC, fec(t.FEC)},
	}
	if t.System == "dvbs2" {
		props = append(props,
			[2]uint32{dtvPilot, tri(t.Pilot, 0, 1, 2)},
			[2]uint32{dtvRolloff, rolloff(t.Rolloff)})
		if t.StreamID != nil {
			props = append(props, [2]uint32{dtvStreamID, uint32(*t.StreamID)})
		}
	}
	return append(props, [2]uint32{dtvTune, 0})
}

// tri maps on/off/auto to the kernel's numbering.
func tri(v string, on, off, auto uint32) uint32 {
	switch v {
	case "on":
		return on
	case "off":
		return off
	}
	return auto
}

func modulation(m, system string) uint32 {
	switch m {
	case "qpsk":
		return 0
	case "8psk":
		return 9
	case "16apsk":
		return 10
	case "32apsk":
		return 11
	}
	if system == "dvbs" {
		return 0 // QPSK
	}
	return 6 // QAM_AUTO: DVB-S2 drivers detect the constellation
}

func fec(v string) uint32 {
	codes := map[string]uint32{"1/2": 1, "2/3": 2, "3/4": 3, "4/5": 4, "5/6": 5, "7/8": 7, "8/9": 8, "3/5": 10, "9/10": 11}
	if c, ok := codes[v]; ok {
		return c
	}
	return fecAuto
}

func rolloff(v string) uint32 {
	switch v {
	case "35":
		return 0
	case "20":
		return 1
	case "25":
		return 2
	}
	return 3 // auto
}

func setProps(f *os.File, list [][2]uint32) error {
	props := make([]dtvProperty, len(list))
	for i, kv := range list {
		props[i].cmd = kv[0]
		binary.NativeEndian.PutUint32(props[i].u[:4], kv[1])
	}
	arg := dtvProperties{num: uint32(len(props)), props: unsafe.Pointer(&props[0])}
	return ctlPtr(f, feSetProperty, unsafe.Pointer(&arg))
}

func (d *device) Tune(a Adapter, p Plan) error {
	fe := d.fe
	volt := uintptr(voltage13)
	if p.Voltage18 {
		volt = voltage18
	}
	if err := ctlVal(fe, feSetVoltage, volt); err != nil {
		return fmt.Errorf("setting the LNB voltage: %w", err)
	}
	// The usual sequence: tone off, DiSEqC, tone burst, then the band tone, with 15 ms between steps.
	_ = ctlVal(fe, feSetTone, toneOff)
	time.Sleep(15 * time.Millisecond)
	if len(p.DiSEqC) > 0 {
		var cmd [7]byte
		copy(cmd[:6], p.DiSEqC)
		cmd[6] = byte(len(p.DiSEqC))
		if err := ctlPtr(fe, feDiseqcMaster, unsafe.Pointer(&cmd[0])); err != nil {
			return fmt.Errorf("sending the DiSEqC command: %w", err)
		}
		time.Sleep(15 * time.Millisecond)
	}
	if p.Burst != "" {
		b := uintptr(burstMiniA)
		if p.Burst == "b" {
			b = burstMiniB
		}
		_ = ctlVal(fe, feDiseqcBurst, b)
		time.Sleep(15 * time.Millisecond)
	}
	tone := uintptr(toneOff)
	if p.HighBand {
		tone = toneOn
	}
	if err := ctlVal(fe, feSetTone, tone); err != nil {
		return fmt.Errorf("setting the 22 kHz tone: %w", err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := setProps(fe, tuneProperties(a, p)); err != nil {
		return fmt.Errorf("tuning the frontend: %w", err)
	}
	return nil
}

func (d *device) Status() (Status, error) {
	fe := d.fe
	var st uint32
	if err := ctlPtr(fe, feReadStatus, unsafe.Pointer(&st)); err != nil {
		return Status{}, err
	}
	out := Status{Lock: st&feHasLock != 0}
	var v uint16
	if ctlPtr(fe, feReadSignal, unsafe.Pointer(&v)) == nil {
		out.Signal = int(v) * 100 / 65535
	}
	if ctlPtr(fe, feReadSNR, unsafe.Pointer(&v)) == nil {
		out.Quality = int(v) * 100 / 65535
	}
	return out, nil
}

// Stream asks the demultiplexer for every PID and reads them from the dvr device.
func (d *device) Stream() (io.ReadCloser, error) {
	base := fmt.Sprintf("/dev/dvb/adapter%d/", d.adapter)
	dvr, err := os.OpenFile(base+"dvr0", os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	dmx, err := os.OpenFile(base+"demux0", os.O_RDWR, 0)
	if err != nil {
		dvr.Close()
		return nil, err
	}
	// A big buffer absorbs scheduling stalls; the drivers cap it, so a refusal is not an error.
	_ = ctlVal(dvr, dmxSetBufferSize, dvrBuffer)
	f := dmxPESFilter{pid: allPIDs, input: dmxInFrontend, output: dmxOutTSTap, pesType: dmxPESOther, flags: dmxImmediate}
	if err := ctlPtr(dmx, dmxSetFilter, unsafe.Pointer(&f)); err != nil {
		dmx.Close()
		dvr.Close()
		return nil, fmt.Errorf("configuring the demultiplexer: %w", err)
	}
	if err := ctlVal(dmx, dmxStart, 0); err != nil {
		dmx.Close()
		dvr.Close()
		return nil, fmt.Errorf("starting the demultiplexer: %w", err)
	}
	return &dvrStream{dvr: dvr, dmx: dmx}, nil
}

type dvrStream struct{ dvr, dmx *os.File }

func (s *dvrStream) Read(p []byte) (int, error) {
	for {
		// A deadline lets the reader notice a stalled card; without a signal nothing arrives at all.
		_ = s.dvr.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, err := s.dvr.Read(p)
		if err != nil && os.IsTimeout(err) && n == 0 {
			return 0, fmt.Errorf("no data from the card for 5 s")
		}
		if err == syscall.EOVERFLOW { // the driver buffer overflowed: data was lost, keep reading
			continue
		}
		return n, err
	}
}

func (s *dvrStream) Close() error {
	e1 := s.dmx.Close()
	e2 := s.dvr.Close()
	if e1 != nil {
		return e1
	}
	return e2
}

// Found is a receiver the system exposes.
type Found struct {
	Adapter  int    `json:"adapter"`
	Frontend int    `json:"frontend"`
	Name     string `json:"name"`
}

// Detect lists the frontends under /dev/dvb with the name the driver reports.
func Detect() []Found {
	var out []Found
	matches, _ := filepath.Glob("/dev/dvb/adapter*/frontend*")
	for _, m := range matches {
		a, err1 := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(m)), "adapter"))
		f, err2 := strconv.Atoi(strings.TrimPrefix(filepath.Base(m), "frontend"))
		if err1 != nil || err2 != nil {
			continue
		}
		found := Found{Adapter: a, Frontend: f}
		if file, err := os.OpenFile(m, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
			var info [168]byte
			if ctlPtr(file, feGetInfo, unsafe.Pointer(&info[0])) == nil {
				name := info[:128]
				if i := indexZero(name); i >= 0 {
					name = name[:i]
				}
				found.Name = string(name)
			}
			file.Close()
		}
		out = append(out, found)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Adapter != out[j].Adapter {
			return out[i].Adapter < out[j].Adapter
		}
		return out[i].Frontend < out[j].Frontend
	})
	return out
}

func indexZero(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}
