package radio

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// setTitle sends a title for a station's source the way an Icecast encoder does.
func setTitle(t *testing.T, addr, mount, pass, title string) {
	t.Helper()
	q := url.Values{"mount": {"/" + mount}, "mode": {"updinfo"}, "song": {title}}
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/admin/metadata?"+q.Encode(), nil)
	req.SetBasicAuth("source", pass)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("metadata: %v %v", res, err)
	}
	res.Body.Close()
}

func (s *suite) links(id string) map[string]linkState { return s.m.linkStates(id) }

func TestRelayFromAnotherStation(t *testing.T) {
	s := newSuite(t)
	addr, _ := s.addrs()
	net0 := s.station("net")
	src := startSource(t, addr, "net", net0.Inputs[0].Password, 5)
	defer src.close()
	waitFor(t, "network on the air", func() bool { return s.live("net").OnAir })
	setTitle(t, addr, "net", net0.Inputs[0].Password, "Noticias de la red")

	local := s.station("local", Input{ID: "net", Name: "Red", Priority: 0, URL: "http://" + addr + "/net"}, Input{ID: "booth", Priority: 10})
	if local.Inputs[0].Password != "" {
		t.Fatal("a relay keeps no password")
	}
	waitFor(t, "relay on the air", func() bool { return s.live("local").Input == "net" })
	waitFor(t, "the network's title comes along", func() bool { return s.live("local").Title == "Noticias de la red" })
	if st := s.links("local")["in/net"]; !st.Connected || st.Bytes == 0 {
		t.Fatalf("relay state %+v", st)
	}
	for _, x := range s.live("local").Sources {
		if x.Input == "net" && x.Agent != "relay" {
			t.Fatalf("relay source %+v", x)
		}
	}
	// A local booth goes over the relay; the listeners get its audio.
	booth := startSource(t, addr, "local", local.Inputs[1].Password, 6)
	waitFor(t, "booth over the relay", func() bool { return s.live("local").Input == "booth" })
	booth.close()
	waitFor(t, "relay back", func() bool { return s.live("local").Input == "net" })

	// Removing the relay input stops it.
	local.Inputs = local.Inputs[1:]
	if code := s.call("PUT", "/api/v1/radio/stations/local", local, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	waitFor(t, "relay gone", func() bool { return len(s.links("local")) == 0 && !s.live("local").OnAir })
}

// TestRelayShoutcastV1 pulls from a server that answers "ICY 200 OK" with titles every 1000 bytes.
func TestRelayShoutcastV1(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				buf := make([]byte, 2048)
				n, _ := c.Read(buf)
				if !bytes.Contains(buf[:n], []byte("Icy-MetaData: 1")) {
					return
				}
				_, _ = io.WriteString(c, "ICY 200 OK\r\nicy-name: Vieja\r\ncontent-type: audio/mpeg\r\nicy-metaint: 1000\r\n\r\n")
				audio := mp3Frames(9, 2000)
				meta := metaBlock("Viejo éxito")
				for i := 0; i < len(audio); i += 1000 {
					if _, err := c.Write(append(append([]byte{}, audio[i:min(i+1000, len(audio))]...), meta...)); err != nil {
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
		}
	}()
	s := newSuite(t)
	s.station("old", Input{ID: "sc", URL: "http://" + ln.Addr().String() + "/;stream.mp3"})
	waitFor(t, "SHOUTcast relay on the air", func() bool {
		v := s.live("old")
		return v.Input == "sc" && v.Format == FormatMP3 && v.Title == "Viejo éxito"
	})
}

func TestForwardToAnotherServer(t *testing.T) {
	s := newSuite(t)
	addr, _ := s.addrs()
	dest := s.station("dest")
	st := s.station("main")
	st.Forwards = []Forward{{ID: "cdn", URL: "http://" + addr + "/dest", Password: dest.Inputs[0].Password},
		{ID: "bad", URL: "http://" + addr + "/dest2", Password: "nope-nope"}}
	s.station("dest2")
	if code := s.call("PUT", "/api/v1/radio/stations/main", st, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	// Nothing on the air: the forward waits.
	time.Sleep(300 * time.Millisecond)
	if s.live("dest").OnAir {
		t.Fatal("forward connected with nothing on the air")
	}
	src := startSource(t, addr, "main", st.Inputs[0].Password, 4)
	defer src.close()
	waitFor(t, "destination on the air through the forward", func() bool {
		v := s.live("dest")
		return v.OnAir && len(v.Sources) == 1 && v.Sources[0].Agent == "Nodo Radio"
	})
	setTitle(t, addr, "main", st.Inputs[0].Password, "Pasa por el reenvío")
	waitFor(t, "title forwarded", func() bool { return s.live("dest").Title == "Pasa por el reenvío" })
	p := listen(t, addr, "dest", false)
	if got := p.audio(t, 2000); !bytes.Contains(got, mp3Frame(4)[:8]) {
		t.Fatal("destination listener got no audio")
	}
	waitFor(t, "wrong password reported", func() bool {
		st := s.links("main")["fw/bad"]
		return !st.Connected && st.Tries > 0 && strings.Contains(st.Error, "password")
	})
	if st := s.links("main")["fw/cdn"]; !st.Connected || st.Bytes == 0 {
		t.Fatalf("forward state %+v", st)
	}
}

func TestLinkValidation(t *testing.T) {
	s := newSuite(t)
	st := s.station("live")
	for _, c := range []struct {
		name string
		edit func(*Station)
	}{
		{"relay not http", func(s *Station) { s.Inputs = append(s.Inputs, Input{ID: "r", URL: "ftp://x/y"}) }},
		{"forward without mount", func(s *Station) { s.Forwards = []Forward{{URL: "http://tv.example:8000", Password: "x"}} }},
		{"forward without password", func(s *Station) { s.Forwards = []Forward{{URL: "http://tv.example:8000/live"}} }},
		{"two forwards, one id", func(s *Station) {
			s.Forwards = []Forward{{ID: "a", URL: "http://tv.example/a", Password: "x"}, {ID: "a", URL: "http://tv.example/b", Password: "x"}}
		}},
	} {
		x := st
		x.Inputs = append([]Input(nil), st.Inputs...)
		c.edit(&x)
		if code := s.call("PUT", "/api/v1/radio/stations/live", x, nil); code != 400 {
			t.Fatalf("%s: %d", c.name, code)
		}
	}
}

// TestFFmpegRelay pulls from FFmpeg serving plain HTTP (no ICY titles), like a web stream. Skipped without FFmpeg.
func TestFFmpegRelay(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	srv := exec.CommandContext(ctx, ff, "-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i", "sine=frequency=330",
		"-c:a", "aac", "-b:a", "64k", "-f", "adts", "-listen", "1", "http://127.0.0.1:"+strconv.Itoa(port)+"/stream.aac")
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Process.Kill(); _ = srv.Wait() }()
	s := newSuite(t)
	s.station("web", Input{ID: "web", URL: "http://127.0.0.1:" + strconv.Itoa(port) + "/stream.aac"})
	// FFmpeg may not listen yet at the first try; the relay tries again 2 s later.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if v := s.live("web"); v.Input == "web" && v.Format == FormatAAC {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("FFmpeg relay never on the air: %+v", s.links("web"))
		}
	}
}
