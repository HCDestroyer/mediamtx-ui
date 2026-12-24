package radio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOutputArgs(t *testing.T) {
	a := outputArgs(FormatMP3, Output{Codec: "aac", Kbps: 48, Mono: true})
	for _, want := range [][]string{{"-f", "mp3", "-i", "pipe:0"}, {"-c:a", "aac"}, {"-b:a", "48k"}, {"-ac", "1"}, {"-f", "adts", "pipe:1"}} {
		if !containsRun(a, want) {
			t.Fatalf("%v lacks %v", a, want)
		}
	}
	a = outputArgs(FormatAAC, Output{Codec: "opus", Kbps: 32})
	if !containsRun(a, []string{"-f", "aac", "-i"}) || !containsRun(a, []string{"-c:a", "libopus"}) || !containsRun(a, []string{"-f", "ogg", "pipe:1"}) {
		t.Fatalf("opus args %v", a)
	}
}

func containsRun(a, run []string) bool {
	for i := range a {
		if i+len(run) <= len(a) && slices.Equal(a[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

func TestOutputValidation(t *testing.T) {
	s := newSuite(t)
	s.station("other")
	st := s.station("live")
	for _, c := range []struct {
		name string
		outs []Output
	}{
		{"unknown codec", []Output{{Codec: "flac", Kbps: 64}}},
		{"bitrate too low", []Output{{Codec: "mp3", Kbps: 8}}},
		{"another station's mount", []Output{{ID: "other", Codec: "aac", Kbps: 64}}},
		{"its own mount", []Output{{ID: "live", Codec: "aac", Kbps: 64}}},
		{"twice the same", []Output{{ID: "x", Codec: "aac", Kbps: 64}, {ID: "X", Codec: "mp3", Kbps: 64}}},
		{"reserved", []Output{{ID: "admin", Codec: "aac", Kbps: 64}}},
	} {
		x := st
		x.Outputs = c.outs
		if code := s.call("PUT", "/api/v1/radio/stations/live", x, nil); code != 400 {
			t.Fatalf("%s: %d", c.name, code)
		}
	}
	st.Outputs = []Output{{Codec: "aac"}}
	var saved Station
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, &saved); code != 200 {
		t.Fatalf("save: %d", code)
	}
	if len(saved.Outputs) != 1 || saved.Outputs[0].ID != "live-aac64" || saved.Outputs[0].Kbps != 64 {
		t.Fatalf("defaults %+v", saved.Outputs)
	}
	// A new station cannot take an output's mount point.
	if code := s.call("POST", "/api/v1/radio/stations", Station{ID: "live-aac64", Name: "X"}, nil); code != 400 {
		t.Fatalf("station on an output's mount: %d", code)
	}
}

// ffmpegBooth sends a tone to a station the way a booth with FFmpeg does.
func ffmpegBooth(t *testing.T, ctx context.Context, addr, mount, pass, codec string) *exec.Cmd {
	t.Helper()
	args := []string{"-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi", "-i", "sine=frequency=440", "-ac", "2"}
	if codec == "aac" {
		args = append(args, "-c:a", "aac", "-b:a", "96k", "-content_type", "audio/aac", "-f", "adts")
	} else {
		args = append(args, "-c:a", "libmp3lame", "-b:a", "128k", "-content_type", "audio/mpeg", "-f", "mp3")
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", append(args, "icecast://source:"+pass+"@"+addr+"/"+mount)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

func waitLong(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !cond(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// TestTranscodedOutputs encodes a station to AAC and Opus with FFmpeg, follows its titles, and keeps going when the
// booths change format. Skipped without FFmpeg.
func TestTranscodedOutputs(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("no ffmpeg")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := newSuite(t)
	addr, _ := s.addrs()
	st := s.station("live", Input{ID: "main", Priority: 0}, Input{ID: "booth", Priority: 10})
	st.Outputs = []Output{{ID: "live-aac", Codec: "aac", Kbps: 48}, {ID: "live-opus", Codec: "opus", Kbps: 32, Mono: true}}
	st.Public = true // listed on the status page
	if code := s.call("PUT", "/api/v1/radio/stations/live", st, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	time.Sleep(200 * time.Millisecond)
	if s.live("live-aac").OnAir {
		t.Fatal("an output on the air with the station off the air")
	}
	ffmpegBooth(t, ctx, addr, "live", st.Inputs[0].Password, "mp3")
	waitLong(t, "AAC output on the air", 10*time.Second, func() bool { v := s.live("live-aac"); return v.OnAir && v.Format == FormatAAC })
	waitLong(t, "Opus output on the air", 10*time.Second, func() bool { v := s.live("live-opus"); return v.OnAir && v.Format == FormatOgg })

	p := listen(t, addr, "live-aac", false)
	if got := p.audio(t, 4000); !bytes.Contains(got, []byte{0xFF, 0xF1}) && !bytes.Contains(got, []byte{0xFF, 0xF9}) {
		t.Fatal("no ADTS frames on the AAC output")
	}
	o := listen(t, addr, "live-opus", false)
	if got := o.audio(t, 2000); !bytes.HasPrefix(got, []byte("OggS")) || !bytes.Contains(got, []byte("OpusHead")) {
		t.Fatal("the Opus output does not start with its headers")
	}
	setTitle(t, addr, "live", st.Inputs[0].Password, "Va a todas las salidas")
	waitFor(t, "title on the output", func() bool { return s.live("live-aac").Title == "Va a todas las salidas" })

	var views []stationView
	s.call("GET", "/api/v1/radio/stations", nil, &views)
	for _, v := range views {
		if v.ID == "live" && (!v.Links["out/live-aac"].Connected || !v.OutputsLive["live-opus"].OnAir) {
			t.Fatalf("station view %+v %+v", v.Links, v.OutputsLive)
		}
	}
	// A booth sending AAC takes the air: the outputs start again with the new format and stay up.
	ffmpegBooth(t, ctx, addr, "live", st.Inputs[1].Password, "aac")
	waitLong(t, "booth on the air", 10*time.Second, func() bool { return s.live("live").Input == "booth" })
	waitLong(t, "AAC output back", 15*time.Second, func() bool {
		v := s.live("live-aac")
		return v.OnAir && len(v.Sources) == 1 && time.Since(v.Sources[0].Since) < 10*time.Second
	})
	if got := p.audio(t, 2000); len(got) == 0 {
		t.Fatal("the AAC listener lost the output")
	}
	var status struct {
		Icestats struct {
			Source []map[string]any `json:"source"`
		} `json:"icestats"`
	}
	getJSON(t, "http://"+addr+"/status-json.xsl", &status)
	var mounts []string
	for _, src := range status.Icestats.Source {
		mounts = append(mounts, src["listenurl"].(string))
	}
	// Each output has its own listeners' address, with its own key.
	if j := strings.Join(mounts, " "); !strings.Contains(j, "/radio-live-aac-48-") || !strings.Contains(j, "/radio-live-opus-32-") {
		t.Fatalf("status lacks the outputs: %v", mounts)
	}
}

func getJSON(t *testing.T, url string, out any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}
