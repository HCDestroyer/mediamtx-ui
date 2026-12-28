package restream

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nodo/agent/internal/module"
	"nodo/agent/internal/slate"
	"nodo/agent/internal/ts"
)

// These tests send real video: FFmpeg makes the channels, and another FFmpeg is the platform.

// channels are fake channels of the node that a test can cut.
type channels struct {
	module.Streams
	ffmpeg string
	args   map[string][]string

	mu    sync.Mutex
	cut   map[string]bool
	stop  map[string]context.CancelFunc
	mute  map[string]bool                // without signal, but on: only its tables and stuffing go out
	spoil map[string]func([]byte) []byte // what the road does to a channel
}

// quiet takes the pictures and the sound out, as a channel that lost its signal does.
func (c *channels) quiet(id string, b []byte) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if f := c.spoil[id]; f != nil {
		b = f(b)
	}
	if !c.mute[id] {
		return b
	}
	for i := 0; i+188 <= len(b); i += 188 {
		if pid := ts.PID(b[i:]); pid >= 0x100 && pid < 0x1000 {
			b[i+1], b[i+2] = 0x1F, 0xFF
		}
	}
	return b
}

func (c *channels) silence(id string, on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mute[id] = on
}

func (c *channels) ruin(id string, f func([]byte) []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spoil[id] = f
}

func (c *channels) Channels() []module.Channel { return nil }

func (c *channels) OpenTS(id string) (<-chan []byte, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut[id] || c.args[id] == nil {
		return nil, nil, fmt.Errorf("%s is stopped", id)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.stop[id] = cancel
	cmd := exec.CommandContext(ctx, c.ffmpeg, append(append([]string{"-loglevel", "error"}, c.args[id]...), "-flush_packets", "1", "-f", "mpegts", "pipe:1")...)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, nil, err
	}
	data := make(chan []byte, 200)
	go func() {
		defer close(data)
		defer cmd.Wait()
		buf := make([]byte, 188*50)
		for {
			n, err := io.ReadFull(out, buf)
			if n > 0 {
				select {
				case data <- c.quiet(id, append([]byte(nil), buf[:n]...)):
				case <-ctx.Done():
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return data, cancel, nil
}

func (c *channels) set(id string, on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cut[id] = !on
	if !on && c.stop[id] != nil {
		c.stop[id]()
	}
}

// picture is a channel of a colour with a tone, in H.264 and AAC.
func picture(size string, fps int, colour string) []string {
	return []string{"-re", "-f", "lavfi", "-i", fmt.Sprintf("color=%s:s=%s:r=%d,noise=alls=20:allf=t", colour, size, fps), "-re", "-f", "lavfi", "-i", "sine=r=48000",
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-pix_fmt", "yuv420p", "-g", fmt.Sprint(fps), "-b:v", "600k", "-c:a", "aac", "-ac", "2"}
}

// site is a platform that takes RTMP and writes each connection to a file.
type site struct {
	url  string
	dir  string
	mu   sync.Mutex
	seen int
}

func newSite(t *testing.T, ffmpeg string) *site {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	s := &site{url: fmt.Sprintf("rtmp://127.0.0.1:%d/live", port), dir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n := 1; ctx.Err() == nil; n++ {
			s.mu.Lock()
			s.seen = n
			s.mu.Unlock()
			cmd := exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-listen", "1", "-f", "flv", "-i", s.url+"/key-0123456789", "-c", "copy", "-y", s.file(n))
			_ = cmd.Run()
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return s
}

func (s *site) file(n int) string { return filepath.Join(s.dir, fmt.Sprintf("%d.flv", n)) }

// connections is how many there have been, with the one that is waited for left out.
func (s *site) connections() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 1; i <= s.seen; i++ {
		if st, err := os.Stat(s.file(i)); err == nil && st.Size() > 0 {
			n++
		}
	}
	return n
}

func realSuite(t *testing.T) (*suite, *channels) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || testing.Short() {
		t.Skip("it needs FFmpeg")
	}
	s := newSuite(t, t.TempDir(), nil)
	s.m.cfg.FFmpeg = ffmpeg
	if s.m.slates, err = slate.Open(t.TempDir(), ffmpeg); err != nil {
		t.Fatal(err)
	}
	c := &channels{ffmpeg: ffmpeg, args: map[string][]string{}, cut: map[string]bool{}, stop: map[string]context.CancelFunc{}, mute: map[string]bool{},
		spoil: map[string]func([]byte) []byte{}}
	if err := s.m.Start(c); err != nil {
		t.Fatal(err)
	}
	return s, c
}

func (s *suite) status(id string) Status {
	s.t.Helper()
	var o struct{ Broadcasts []BroadcastView }
	s.call("GET", "", nil, &o)
	for _, b := range o.Broadcasts {
		if b.ID == id {
			return b.Status
		}
	}
	s.t.Fatal("the broadcast is not there")
	return Status{}
}

// waitState waits for a state, and tells what there was when it does not come.
func (s *suite) waitState(id string, limit time.Duration, what string, cond func(Status) bool) Status {
	s.t.Helper()
	var last Status
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if last = s.status(id); cond(last) {
			return last
		}
	}
	s.t.Fatalf("%s: %+v", what, last)
	return last
}

// times are the times of the pictures of a file, in seconds.
func times(t *testing.T, ffmpeg, file string) (list []float64, listing string) {
	t.Helper()
	out, _ := exec.Command(ffmpeg, "-hide_banner", "-i", file, "-map", "0:v", "-c", "copy", "-f", "framecrc", "-").Output()
	for _, l := range strings.Split(string(out), "\n") {
		var stream, dts, pts, dur int
		if n, _ := fmt.Sscanf(l, "%d, %d, %d, %d", &stream, &dts, &pts, &dur); n == 4 {
			list = append(list, float64(dts)/1000)
		}
	}
	text, _ := exec.Command(ffmpeg, "-hide_banner", "-i", file).CombinedOutput()
	return list, string(text)
}

func TestEachPlatformHasItsQuality(t *testing.T) {
	t.Parallel()
	s, c := realSuite(t)
	c.args["uno"] = picture("1280x720", 25, "red")
	big, small := newSite(t, c.ffmpeg), newSite(t, c.ffmpeg)
	a, b := s.destination("Grande", big.url, "key-0123456789"), s.destination("Chico", small.url, "key-0123456789")
	v := s.broadcast(Broadcast{Name: "x", Source: Source{"service", "uno"}, Targets: []Target{{ID: a.ID}, {ID: b.ID, Quality: &Quality{Mode: ModeEncode, Height: 360}}}})
	s.call("POST", "/broadcasts/"+v.ID+"/start", nil, nil)
	live := func(st Status) bool {
		return st.State == stateLive && st.Targets[a.ID].State == pushLive && st.Targets[b.ID].State == pushLive && st.Targets[a.ID].Kbps > 0
	}
	st := s.waitState(v.ID, 40*time.Second, "both on the air", live)
	if len(st.Outputs) != 2 {
		t.Fatalf("outputs: %+v", st.Outputs)
	}
	for _, o := range st.Outputs {
		if o.Targets[0] == a.ID && (!o.Plan.Copy || o.Plan.Video.Height != 720) || o.Targets[0] == b.ID && (o.Plan.Copy || o.Plan.Video.Height != 360) {
			t.Fatalf("output: %+v", o)
		}
	}
	// One changes to 480 and then off: the other goes on in the same connection.
	next := Broadcast{Name: "x", Title: "t", Source: Source{"service", "uno"}, Targets: []Target{{ID: a.ID}, {ID: b.ID, Quality: &Quality{Mode: ModeEncode, Height: 480}}}}
	if code := s.call("PUT", "/broadcasts/"+v.ID, next, nil); code != 200 {
		t.Fatal(code)
	}
	s.waitState(v.ID, 40*time.Second, "both on the air again", func(st Status) bool {
		return live(st) && len(st.Outputs) == 2 && (st.Outputs[0].Plan.Video.Height == 480 || st.Outputs[1].Plan.Video.Height == 480)
	})
	var pic []byte
	waitFor(t, 15*time.Second, "a picture", func() bool {
		var a struct{ Data []byte }
		code := s.call("GET", "/broadcasts/"+v.ID+"/picture", nil, &a)
		pic = a.Data
		return code == 200 && len(pic) > 1000 && pic[0] == 0xFF
	})
	s.call("PUT", "/broadcasts/"+v.ID+"/targets/"+b.ID, map[string]bool{"off": true}, nil)
	s.waitState(v.ID, 10*time.Second, "one off", func(st Status) bool {
		return len(st.Targets) == 1 && len(st.Outputs) == 1 && st.Targets[a.ID].State == pushLive
	})
	s.call("POST", "/broadcasts/"+v.ID+"/stop", nil, nil)
	waitFor(t, 15*time.Second, "the end", func() bool { s.m.mu.Lock(); defer s.m.mu.Unlock(); return len(s.m.closing) == 0 })
	time.Sleep(500 * time.Millisecond)
	if n := big.connections(); n != 1 {
		t.Errorf("the untouched destination connected %d times", n)
	}
	if n := small.connections(); n != 2 {
		t.Errorf("the changed destination connected %d times", n)
	}
	for file, size := range map[string]string{big.file(1): "1280x720", small.file(1): "640x360", small.file(2): "854x480"} {
		if list, text := times(t, c.ffmpeg, file); !strings.Contains(text, size) || !strings.Contains(text, "Audio: aac") || len(list) < 25 {
			t.Errorf("%s: %d pictures in\n%s", size, len(list), text)
		}
	}
	var h struct{ Sessions []Session }
	s.call("GET", "/history", nil, &h)
	if len(h.Sessions) != 1 || len(h.Sessions[0].Targets) != 2 || h.Sessions[0].Targets[0].Bytes == 0 || h.Sessions[0].Targets[1].Seconds < 1 {
		t.Errorf("history: %+v", h)
	}
}

// The channel fails: first the backup channel goes out, then the waiting screen, then the channel again. The platform
// sees one connection and one video that never goes back in time.
func TestTheOutputsStayUp(t *testing.T) {
	t.Parallel()
	s, c := realSuite(t)
	c.args["uno"], c.args["dos"] = picture("1280x720", 25, "red"), picture("640x480", 30, "blue")
	p := newSite(t, c.ffmpeg)
	d := s.destination("Canal", p.url, "key-0123456789")
	v := s.broadcast(Broadcast{Name: "x", Source: Source{"service", "uno"}, Backup: Backup{Source: Source{"service", "dos"}, Clip: clipCard}, Targets: []Target{{ID: d.ID}},
		Quality: Quality{Mode: ModeEncode, Height: 360}})
	s.call("POST", "/broadcasts/"+v.ID+"/start", nil, nil)
	on := func(from string) func(Status) bool {
		return func(st Status) bool {
			return st.From == from && len(st.Outputs) == 1 && st.Outputs[0].Live && st.Targets[d.ID].State == pushLive
		}
	}
	s.waitState(v.ID, 40*time.Second, "the channel", on(fromMain))
	time.Sleep(3 * time.Second)
	c.silence("uno", true) // no signal, but its tables still come
	if st := s.waitState(v.ID, 15*time.Second, "the backup channel", on(fromSpare)); st.State != stateBackup {
		t.Errorf("state %s", st.State)
	}
	time.Sleep(3 * time.Second)
	c.set("dos", false)
	s.waitState(v.ID, 20*time.Second, "the waiting screen", on(fromClip))
	time.Sleep(3 * time.Second)
	c.silence("uno", false)
	if st := s.waitState(v.ID, 30*time.Second, "the channel again", on(fromMain)); st.State != stateLive || st.Targets[d.ID].Retries != 0 {
		t.Errorf("status %+v", st)
	}
	time.Sleep(4 * time.Second)
	s.call("POST", "/broadcasts/"+v.ID+"/stop", nil, nil)
	waitFor(t, 15*time.Second, "the end", func() bool { s.m.mu.Lock(); defer s.m.mu.Unlock(); return len(s.m.closing) == 0 })
	time.Sleep(500 * time.Millisecond)
	if n := p.connections(); n != 1 {
		t.Errorf("%d connections", n)
	}
	list, text := times(t, c.ffmpeg, p.file(1))
	if len(list) < 300 || !strings.Contains(text, "640x360") {
		t.Fatalf("%d pictures in\n%s", len(list), text)
	}
	for i := 1; i < len(list); i++ {
		if step := list[i] - list[i-1]; step <= 0 || step > 0.8 {
			t.Errorf("picture %d comes %.3f s after the one before, at %.1f", i, step, list[i])
		}
	}
	if out, _ := exec.Command(c.ffmpeg, "-v", "error", "-i", p.file(1), "-f", "null", "-").CombinedOutput(); len(out) > 0 {
		t.Errorf("the video has errors: %.600s", out)
	}
	var h struct{ Sessions []Session }
	s.call("GET", "/history", nil, &h)
	if h.Sessions[0].Switches != 1 || h.Sessions[0].Backup < 5 {
		t.Errorf("history: %+v", h.Sessions[0])
	}
}
