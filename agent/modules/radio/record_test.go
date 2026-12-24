package radio

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// recStation is a station that records, with files of block.
func (s *suite) recStation(id string, block time.Duration, rec Recording) Station {
	s.t.Helper()
	s.m.mu.Lock()
	s.m.recBlock = block
	s.m.mu.Unlock()
	st := s.station(id)
	st.Record = rec
	if code := s.call("PUT", "/api/v1/radio/stations/"+id, st, nil); code != 200 {
		s.t.Fatalf("turn recording on: %d", code)
	}
	return st
}

// recorded is the content of a station's files in order, by "day/name".
func (s *suite) recorded(id string) (names []string, data map[string][]byte) {
	s.t.Helper()
	data = map[string][]byte{}
	dir := s.m.recordPath(id)
	days := recordingDays(dir)
	for i := len(days) - 1; i >= 0; i-- {
		for _, f := range recordingFiles(dir, days[i], "") {
			b, err := os.ReadFile(filepath.Join(dir, days[i], f.Name))
			if err != nil {
				s.t.Fatal(err)
			}
			names = append(names, days[i]+"/"+f.Name)
			data[days[i]+"/"+f.Name] = b
		}
	}
	return names, data
}

func (s *suite) recordedBytes(id string) int {
	_, data := s.recorded(id)
	n := 0
	for _, b := range data {
		n += len(b)
	}
	return n
}

func (s *suite) aired(id string) int {
	_, mt, _ := s.m.lookup(id)
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return int(mt.head)
}

// TestRecordingCutsWithoutLosingAFrame: every file starts and ends on a whole frame, and together they are what went
// on the air, byte for byte.
func TestRecordingCutsWithoutLosingAFrame(t *testing.T) {
	s := newSuite(t)
	st := s.recStation("live", time.Second, Recording{On: true})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 5)
	time.Sleep(3500 * time.Millisecond)
	if v := s.m.recordState("live"); v == nil || !v.Active || v.File == "" || v.Error != "" {
		t.Fatalf("state %+v", v)
	}
	src.close()
	waitFor(t, "everything on the disk", func() bool { return s.recordedBytes("live") == s.aired("live") })
	names, data := s.recorded("live")
	if len(names) < 3 || len(names) > 5 {
		t.Fatalf("files %v", names)
	}
	frame := len(mp3Frame(5))
	for _, n := range names {
		if b := data[n]; !strings.HasSuffix(n, ".mp3") || len(b)%frame != 0 || !bytes.HasPrefix(b, mp3Frame(5)) {
			t.Fatalf("%s: %d bytes, starts % x", n, len(b), b[:4])
		}
	}
}

// TestRecordingFollowsWhatIsOnTheAir: another format opens a file of its own, and the waiting audio is left out
// unless it is asked for.
func TestRecordingFollowsWhatIsOnTheAir(t *testing.T) {
	s := newSuite(t)
	st := s.recStation("live", time.Hour, Recording{On: true})
	addr, _ := s.addrs()
	body := map[string]string{"name": "e.mp3", "data": base64.StdEncoding.EncodeToString(mp3Frames(9, 80))}
	if code := s.call("PUT", "/api/v1/radio/stations/live/hold", body, nil); code != 200 {
		t.Fatalf("hold: %d", code)
	}
	waitFor(t, "waiting audio", func() bool { return s.live("live").Input == "hold" })
	time.Sleep(700 * time.Millisecond)
	if names, _ := s.recorded("live"); len(names) != 0 {
		t.Fatalf("the waiting audio was recorded: %v", names)
	}
	src := startSource(t, addr, "live", st.Inputs[0].Password, 5)
	waitFor(t, "a recording", func() bool { return s.recordedBytes("live") > 5000 })
	src.close()
	waitFor(t, "waiting audio back", func() bool { return s.live("live").Input == "hold" })
	waitFor(t, "the file closed", func() bool { return !s.m.recordState("live").Active })
	names, data := s.recorded("live")
	if len(names) != 1 || bytes.Contains(data[names[0]], bytes.Repeat([]byte{9}, 64)) {
		t.Fatalf("files %v hold the waiting audio", names)
	}

	// The same booth with AAC, now with the waiting audio recorded too.
	st.Record.Hold = true
	st.Hold = "e.mp3"
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("record the waiting audio: %d", code)
	}
	waitFor(t, "the waiting audio on the disk", func() bool { n, _ := s.recorded("live"); return len(n) == 2 })
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "SOURCE /live HTTP/1.0\r\nAuthorization: "+basic(st.Inputs[0].Password)+"\r\nContent-Type: audio/aac\r\n\r\n")
	_, _ = bufio.NewReader(c).ReadString('\n')
	for range 40 {
		_, _ = c.Write(bytes.Repeat(adtsFrame(300, 7), 4))
		time.Sleep(25 * time.Millisecond)
	}
	waitFor(t, "a file in AAC", func() bool {
		names, data := s.recorded("live")
		for _, n := range names {
			if strings.HasSuffix(n, ".aac") {
				return bytes.HasPrefix(data[n], adtsFrame(300, 7))
			}
		}
		return false
	})
}

// TestRecordingOggFilesPlayAlone: each file carries the stream's headers, whatever the minute it starts at.
func TestRecordingOggFilesPlayAlone(t *testing.T) {
	s := newSuite(t)
	st := s.recStation("opus", time.Second, Recording{On: true})
	addr, _ := s.addrs()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "SOURCE /opus HTTP/1.0\r\nAuthorization: "+basic(st.Inputs[0].Password)+"\r\nContent-Type: audio/ogg\r\n\r\n")
	_, _ = bufio.NewReader(c).ReadString('\n')
	_, _ = c.Write(opusHeaders())
	for i := range 100 {
		_, _ = c.Write(opusAudio(i*2, 2, 4))
		time.Sleep(25 * time.Millisecond)
	}
	waitFor(t, "three files", func() bool { n, _ := s.recorded("opus"); return len(n) >= 3 })
	names, data := s.recorded("opus")
	for _, n := range names {
		if !strings.HasSuffix(n, ".ogg") || bytes.Count(data[n], []byte("OpusHead")) != 1 || !bytes.HasPrefix(data[n], opusHeaders()) {
			t.Fatalf("%s does not start with one set of headers", n)
		}
	}
}

func TestRecordingStopsBeforeTheDiskIsFull(t *testing.T) {
	var free atomic.Uint64
	free.Store(recordMinFree - 1)
	s := newSuite(t)
	s.m.mu.Lock()
	s.m.recFree, s.m.recRetry = func(string) (uint64, bool) { return free.Load(), true }, 100*time.Millisecond
	s.m.mu.Unlock()
	st := s.recStation("live", time.Hour, Recording{On: true})
	addr, _ := s.addrs()
	src := startSource(t, addr, "live", st.Inputs[0].Password, 5)
	defer src.close()
	waitFor(t, "the full disk told", func() bool { return s.m.recordState("live").Error == errDiskFull.Error() })
	if n := s.recordedBytes("live"); n != 0 {
		t.Fatalf("%d bytes written to a full disk", n)
	}
	free.Store(recordMinFree * 2)
	waitFor(t, "recording again", func() bool {
		v := s.m.recordState("live")
		return v.Active && v.Error == "" && s.recordedBytes("live") > 0
	})
}

func TestRecordingsAPI(t *testing.T) {
	s := newSuite(t)
	st := s.recStation("live", time.Hour, Recording{On: true})
	addr, _ := s.addrs()
	dir := s.m.recordPath("live")
	old := filepath.Join(dir, "2026-01-02")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	want := mp3Frames(3, 100)
	file := filepath.Join(old, "15-00-00.mp3")
	if err := os.WriteFile(file, want, 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 2, 15, 0, 0, 0, time.Local)
	_ = os.Chtimes(file, start.Add(time.Hour), start.Add(time.Hour))
	_ = os.WriteFile(filepath.Join(old, "notes.txt"), []byte("x"), 0o644)
	src := startSource(t, addr, "live", st.Inputs[0].Password, 5)
	defer src.close()
	waitFor(t, "a recording", func() bool { return s.recordedBytes("live") > len(want) })

	const base = "/api/v1/radio"
	var v recordingsView
	if code := s.call("GET", base+"/stations/live/recordings", nil, &v); code != 200 || len(v.Days) != 2 ||
		v.Days[1] != (recordedDay{Day: "2026-01-02", Files: 1, Seconds: 3600, Bytes: int64(len(want))}) || v.Token == "" {
		t.Fatalf("list %d %+v", code, v)
	}
	var files []recordedFile
	if s.call("GET", base+"/stations/live/recordings/"+v.Days[0].Day, nil, &files); len(files) != 1 || !files[0].Live {
		t.Fatalf("today %+v", files)
	}

	get := func(path, rng string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", s.api.URL+base+path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}
	path := "/recordings/live/2026-01-02/15-00-00.mp3"
	if res, _ := get(path, ""); res.StatusCode != 403 {
		t.Fatalf("without the token: %d", res.StatusCode)
	}
	res, b := get(path+"?dl=1&t="+v.Token, "")
	if res.StatusCode != 200 || !bytes.Equal(b, want) || res.Header.Get("Content-Type") != "audio/mpeg" ||
		res.Header.Get("Content-Disposition") != `attachment; filename="live_2026-01-02_15-00-00.mp3"` {
		t.Fatalf("download: %d, %d bytes, %v", res.StatusCode, len(b), res.Header)
	}
	if res, b := get(path+"?t="+v.Token, "bytes=417-833"); res.StatusCode != 206 || !bytes.Equal(b, want[417:834]) {
		t.Fatalf("a part: %d, %d bytes", res.StatusCode, len(b))
	}
	// A token is for one station and for a while, and only recordings are served.
	s.station("other")
	for _, bad := range []string{
		"/recordings/other/2026-01-02/15-00-00.mp3?t=" + v.Token,
		path + "?t=" + s.m.recordToken("live", time.Now().Add(-time.Second)),
		path + "?t=9" + v.Token,
		"/recordings/live/2026-01-02/notes.txt?t=" + v.Token,
		"/recordings/live/..%2F..%2F/radio.json?t=" + v.Token,
		"/recordings/live/2026-01-02/..%2F..%2F..%2Fradio.json?t=" + v.Token,
	} {
		if res, _ := get(bad, ""); res.StatusCode != 403 && res.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, res.StatusCode)
		}
	}

	live := v.Days[0].Day + "/" + files[0].Name
	if code := s.call("DELETE", base+"/stations/live/recordings/"+live, nil, nil); code != 400 {
		t.Fatalf("deleting the file being written: %d", code)
	}
	if code := s.call("DELETE", base+"/stations/live/recordings/2026-01-02", nil, nil); code != 200 {
		t.Fatalf("deleting a day: %d", code)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	if code := s.call("DELETE", base+"/stations/live/recordings/2026-01-02/15-00-00.mp3", nil, nil); code != 404 {
		t.Fatalf("deleting it again: %d", code)
	}
	// The recordings go with the station.
	if code := s.call("DELETE", base+"/stations/live", nil, nil); code != 204 {
		t.Fatalf("delete the station: %d", code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("recordings of a deleted station: %v", err)
	}
}

func TestOldRecordingsExpire(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	add := func(age int, size int) string {
		start := now.AddDate(0, 0, -age)
		name := start.Format(dayLayout) + "/" + start.Format(timeLayout) + ".mp3"
		p := filepath.Join(dir, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, start, start)
		return p
	}
	files := []string{add(40, 10), add(31, 10), add(3, 100), add(2, 100), add(1, 100)}
	left := func() (out string) {
		for _, f := range files {
			if _, err := os.Stat(f); err == nil {
				out += "1"
			} else {
				out += "0"
			}
		}
		return out
	}
	if n, b := expireRecordings(dir, "", now.AddDate(0, 0, -30), 0); n != 2 || b != 20 || left() != "00111" {
		t.Fatalf("by days: %d files, %d bytes, left %s", n, b, left())
	}
	if len(recordingDays(dir)) != 3 {
		t.Fatalf("empty days stay: %v", recordingDays(dir))
	}
	if n, _ := expireRecordings(dir, "", now.AddDate(0, 0, -30), 250); n != 1 || left() != "00011" {
		t.Fatalf("by size: %d files, left %s", n, left())
	}
	rel, _ := filepath.Rel(dir, files[3])
	if n, _ := expireRecordings(dir, filepath.ToSlash(rel), now, 0); n != 1 || left() != "00010" {
		t.Fatalf("the file being written goes: %d files, left %s", n, left())
	}
}

func TestNextCut(t *testing.T) {
	for _, c := range []struct {
		zone       int // minutes
		now, block string
		want       string
	}{
		{0, "10:15:00", "1h", "11:00:00"},
		{-360, "23:59:59", "1h", "00:00:00"},
		{330, "10:15:00", "1h", "11:00:00"},
		{345, "10:00:00", "1h", "11:00:00"},
	} {
		z := time.FixedZone("z", c.zone*60)
		now, _ := time.ParseInLocation(time.DateTime, "2026-12-24 "+c.now, z)
		block, _ := time.ParseDuration(c.block)
		if got := nextCut(now, block).Format(time.TimeOnly); got != c.want {
			t.Errorf("zone %d, %s: %s, want %s", c.zone, c.now, got, c.want)
		}
	}
}

func TestRecordingSettings(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	for _, bad := range []Recording{{Days: -1}, {Days: recordDaysMax + 1}, {MaxGB: -1}, {MaxGB: recordGBMax + 1}} {
		st.Record = bad
		if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 400 {
			t.Errorf("%+v: %d", bad, code)
		}
	}
	if s.m.recordState("live") != nil {
		t.Error("recording without being asked to")
	}
	if got := fmt.Sprint(Recording{}.days(), Recording{Days: 7}.days()); got != "30 7" {
		t.Error(got)
	}
}
