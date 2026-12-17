package service

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// probeTS is a transport stream with program 101 (PMT 1331, H.264 on 1332, AAC "spa" on 1333) and null packets.
func probeTS(t *testing.T) []byte {
	t.Helper()
	var out []byte
	var ccPAT, ccPMT byte
	pmt := ts.BuildPMT(ts.PMT{Program: 101, PCRPID: 1332, Streams: []ts.ESInfo{
		{StreamType: 0x1B, PID: 1332},
		{StreamType: 0x0F, PID: 1333, Descriptors: ts.LanguageDescriptor("spa")},
	}})
	null := make([]byte, ts.PacketSize)
	null[0], null[1], null[2], null[3] = 0x47, 0x1F, 0xFF, 0x10
	for range 4 {
		for _, p := range ts.SectionPackets(ts.PIDPAT, ts.BuildPAT(1, 0, 101, 1331), &ccPAT) {
			out = append(out, p...)
		}
		for _, p := range ts.SectionPackets(1331, pmt, &ccPMT) {
			out = append(out, p...)
		}
		for range 50 {
			out = append(out, null...)
		}
	}
	return out
}

// fakeInput emits chunks until the context ends, recording whether it stopped early.
type fakeInput struct {
	data    []byte
	stopped chan struct{}
}

func (f *fakeInput) Run(ctx context.Context, emit func([]byte)) error {
	defer close(f.stopped)
	for {
		for i := 0; i+188*7 <= len(f.data); i += 188 * 7 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Millisecond):
			}
			emit(f.data[i : i+188*7])
		}
		if len(f.data) < 188*7 {
			<-ctx.Done()
			return ctx.Err()
		}
	}
}

func TestProbeStopsAsSoonAsThePMTArrives(t *testing.T) {
	in := &fakeInput{data: probeTS(t), stopped: make(chan struct{})}
	start := time.Now()
	res, err := probeInput(context.Background(), in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("took %v; it should stop at the PMT", took)
	}
	<-in.stopped
	p := res.Program
	if p.Number != 101 || p.PMTPID != 1331 || len(p.Streams) != 2 || p.Streams[0].PID != 1332 || p.Streams[1].Lang != "spa" {
		t.Fatalf("program %+v", p)
	}
	if res.Source != "read" || len(res.Programs) != 1 || res.Programs[0] != 101 {
		t.Fatalf("result %+v", res)
	}
}

func TestProbeExplainsWhatWasMissing(t *testing.T) {
	old := probeWait
	probeWait = 200 * time.Millisecond
	t.Cleanup(func() { probeWait = old })

	if _, err := probeInput(context.Background(), &fakeInput{stopped: make(chan struct{})}, 0); err == nil || !strings.Contains(err.Error(), "no data") {
		t.Fatalf("silent input: %v", err)
	}
	null := make([]byte, 188*7)
	for i := 0; i < len(null); i += 188 {
		null[i], null[i+1], null[i+2] = 0x47, 0x1F, 0xFF
	}
	if _, err := probeInput(context.Background(), &fakeInput{data: null, stopped: make(chan struct{})}, 0); err == nil || !strings.Contains(err.Error(), "no program table") {
		t.Fatalf("no PSI: %v", err)
	}
	if _, err := probeInput(context.Background(), &fakeInput{data: probeTS(t), stopped: make(chan struct{})}, 7); err == nil || !strings.Contains(err.Error(), "program 7") {
		t.Fatalf("missing program: %v", err)
	}
}

func TestProbeReadsAFileAndRefusesWhatItShouldNotOpen(t *testing.T) {
	m, _ := newManager(t)
	path := filepath.Join(t.TempDir(), "in.ts")
	if err := os.WriteFile(path, probeTS(t), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := m.Probe(context.Background(), "file://"+path)
	if err != nil {
		t.Fatal(err)
	}
	if res.Program.Number != 101 || res.Program.PMTPID != 1331 {
		t.Fatalf("program %+v", res.Program)
	}
	if _, err := m.Probe(context.Background(), "dvb://0#freq=11000"); !errors.Is(err, ErrProbeUnsupported) {
		t.Fatalf("dvb: %v", err)
	}
	if _, err := m.Probe(context.Background(), "nope"); !errors.Is(err, ErrProbeInvalid) {
		t.Fatalf("bad address: %v", err)
	}
	probing.Store(true)
	_, err = m.Probe(context.Background(), "file://"+path)
	probing.Store(false)
	if !errors.Is(err, ErrProbeBusy) {
		t.Fatalf("busy: %v", err)
	}
}

func TestProbeReusesAChannelThatAlreadyReadsTheInput(t *testing.T) {
	m, _ := newManager(t)
	in := freePort(t)
	svc := testService(in, freePort(t), freePort(t))
	if _, err := m.Create(svc); err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("udp", "127.0.0.1:"+strconv.Itoa(in))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	data := probeTS(t)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			for i := 0; i+188*7 <= len(data); i += 188 * 7 {
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
				_, _ = conn.Write(data[i : i+188*7])
			}
		}
	}()
	waitUntil(t, "the channel sees the program", func() bool { return m.runningProgram(svc.Inputs[0].URL) != nil })

	probing.Store(true) // were the input opened again, the probe would answer busy
	defer probing.Store(false)
	res, err := m.Probe(context.Background(), " "+svc.Inputs[0].URL+" ")
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != "running" || res.Program.Number != 101 || res.Program.PMTPID != 1331 {
		t.Fatalf("result %+v", res)
	}
}
