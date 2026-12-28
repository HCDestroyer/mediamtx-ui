package restream

import (
	"fmt"
	"math/rand/v2"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"nodo/agent/internal/ts"
)

// What should not happen to a channel, and does. In every case the platform keeps one connection, and what it receives
// never goes back in time.

// rough puts a channel on the air, does something to it and looks at what the platform got.
type rough struct {
	*suite
	c    *channels
	p    *site
	id   string
	dest string
}

func newRough(t *testing.T, backup Backup) *rough {
	t.Helper()
	t.Parallel()
	s, c := realSuite(t)
	c.args["uno"], c.args["dos"] = picture("640x360", 25, "red"), picture("640x480", 30, "blue")
	r := &rough{suite: s, c: c, p: newSite(t, c.ffmpeg)}
	r.dest = s.destination("Canal", r.p.url, "key-0123456789").ID
	r.id = s.broadcast(Broadcast{Name: "x", Source: Source{"service", "uno"}, Backup: backup, Targets: []Target{{ID: r.dest}}, Quality: Quality{Mode: ModeEncode, Height: 360}}).ID
	s.call("POST", "/broadcasts/"+r.id+"/start", nil, nil)
	r.wait(40*time.Second, fromMain)
	time.Sleep(3 * time.Second)
	return r
}

func (r *rough) wait(limit time.Duration, from string) Status {
	r.t.Helper()
	return r.waitState(r.id, limit, "it plays "+from, func(st Status) bool {
		return st.From == from && len(st.Outputs) == 1 && st.Outputs[0].Live && st.Targets[r.dest].State == pushLive
	})
}

// end stops it and checks what arrived; gap is the longest time between two pictures that is taken as well.
func (r *rough) end(least int, gap float64) {
	r.t.Helper()
	time.Sleep(3 * time.Second)
	st := r.status(r.id)
	r.call("POST", "/broadcasts/"+r.id+"/stop", nil, nil)
	waitFor(r.t, 15*time.Second, "the end", func() bool { r.m.mu.Lock(); defer r.m.mu.Unlock(); return len(r.m.closing) == 0 })
	time.Sleep(500 * time.Millisecond)
	if n := r.p.connections(); n != 1 {
		r.t.Errorf("%d connections, %+v", n, st.Targets[r.dest])
	}
	list, text := times(r.t, r.c.ffmpeg, r.p.file(1))
	if len(list) < least || !strings.Contains(text, "Audio: aac") {
		r.t.Fatalf("%d pictures in\n%s", len(list), text)
	}
	worst, at := 0.0, 0.0
	for i := 1; i < len(list); i++ {
		step := list[i] - list[i-1]
		if step <= 0 {
			r.t.Errorf("picture %d goes back %.3f s, at %.1f", i, step, list[i])
		}
		if step > worst {
			worst, at = step, list[i]
		}
	}
	if worst > gap {
		r.t.Errorf("%.2f s without pictures, at %.1f", worst, at)
	}
	r.t.Logf("%d pictures, the longest gap %.2f s", len(list), worst)
	if out, _ := exec.Command(r.c.ffmpeg, "-v", "error", "-i", r.p.file(1), "-f", "null", "-").CombinedOutput(); len(out) > 0 {
		r.t.Errorf("the video has errors: %.400s", out)
	}
}

// without takes the packets of some PIDs out.
func without(pids ...uint16) func([]byte) []byte {
	return func(b []byte) []byte {
		for i := 0; i+188 <= len(b); i += 188 {
			for _, pid := range pids {
				if ts.PID(b[i:]) == pid {
					b[i+1], b[i+2] = 0x1F, 0xFF
				}
			}
		}
		return b
	}
}

func TestRoughSoundGoesAway(t *testing.T) {
	r := newRough(t, Backup{Clip: clipCard})
	r.c.ruin("uno", without(0x101))
	time.Sleep(6 * time.Second)
	before := r.status(r.id).Targets[r.dest].Bytes
	time.Sleep(5 * time.Second)
	if st := r.status(r.id); st.From != fromMain || !st.Outputs[0].Live || st.Targets[r.dest].Bytes < before+100_000 {
		t.Errorf("the picture stopped with the sound: %+v", st)
	}
	r.c.ruin("uno", nil)
	r.end(300, 1)
}

func TestRoughOnlySoundIsLeft(t *testing.T) {
	r := newRough(t, Backup{Source: Source{"service", "dos"}})
	r.c.ruin("uno", without(0x100))
	r.wait(15*time.Second, fromSpare)
	r.c.ruin("uno", nil)
	r.wait(25*time.Second, fromMain)
	r.end(300, 5) // the sound went on without pictures until it was noticed
}

func TestRoughTheClockStartsAgain(t *testing.T) {
	r := newRough(t, Backup{Clip: clipCard})
	for range 3 { // as a source that restarts: it is there again at once, from another hour
		r.c.set("uno", false)
		r.c.set("uno", true)
		time.Sleep(6 * time.Second)
	}
	r.wait(20*time.Second, fromMain)
	r.end(300, 1)
}

func TestRoughDamagedPackets(t *testing.T) {
	r := newRough(t, Backup{Clip: clipCard})
	r.c.ruin("uno", func(b []byte) []byte {
		for i := 0; i+188 <= len(b); i += 188 {
			switch rand.IntN(60) {
			case 0: // damaged
				for range 20 {
					b[i+rand.IntN(188)] = byte(rand.Uint32())
				}
			case 1: // lost
				b[i+1], b[i+2] = 0x1F, 0xFF
			}
		}
		if rand.IntN(8) == 0 { // and out of step
			at := rand.IntN(len(b))
			b = append(b[:at:at], append(make([]byte, 1+rand.IntN(180)), b[at:]...)...)
		}
		return b
	})
	time.Sleep(12 * time.Second)
	r.c.ruin("uno", nil)
	r.wait(30*time.Second, fromMain)
	r.end(200, 8)
}

func TestRoughTheSignalComesAndGoes(t *testing.T) {
	r := newRough(t, Backup{Source: Source{"service", "dos"}, Clip: clipCard})
	for range 4 { // never there long enough to go back to it
		r.c.silence("uno", true)
		time.Sleep(4 * time.Second)
		r.c.silence("uno", false)
		time.Sleep(3 * time.Second)
	}
	if st := r.status(r.id); st.From != fromSpare {
		t.Errorf("it plays %s", st.From)
	}
	r.wait(25*time.Second, fromMain)
	r.end(500, 1.5)
}

func TestRoughAnotherPictureSize(t *testing.T) {
	r := newRough(t, Backup{Clip: clipCard})
	r.c.mu.Lock()
	r.c.args["uno"] = append(picture("720x576", 50, "green"), "-c:v", "mpeg2video")
	r.c.mu.Unlock()
	r.c.set("uno", false)
	r.c.set("uno", true)
	time.Sleep(12 * time.Second)
	r.wait(20*time.Second, fromMain)
	r.end(250, 4)
}

func TestRoughNothingToFallBackOn(t *testing.T) {
	r := newRough(t, Backup{Source: Source{"service", "none"}})
	r.c.silence("uno", true)
	r.waitState(r.id, 15*time.Second, "it says so", func(st Status) bool { return st.State == stateFailing && st.Error != "" })
	time.Sleep(5 * time.Second)
	r.c.silence("uno", false)
	r.wait(25*time.Second, fromMain)
	r.end(150, 20)
}

// A platform that takes the connection and never says a word does not hold the others, and is told.
func TestRoughAPlatformThatNeverAnswers(t *testing.T) {
	r := newRough(t, Backup{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	d := r.destination("Muda", fmt.Sprintf("rtmp://%s/live", l.Addr()), "key-0123456789")
	r.call("PUT", "/broadcasts/"+r.id, Broadcast{Name: "x", Source: Source{"service", "uno"}, Targets: []Target{{ID: r.dest}, {ID: d.ID}}, Quality: Quality{Mode: ModeEncode, Height: 360}}, nil)
	r.waitState(r.id, 60*time.Second, "it says so", func(st Status) bool {
		return st.Targets[d.ID].State == pushRetrying && st.Targets[d.ID].Error == codeUnreachable && st.Targets[r.dest].State == pushLive
	})
	r.end(500, 1)
}
