package link

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"nodo/agent/uplink"
	"nodo/enlace/gear"
)

// fakeOBS speaks obs-websocket 5 as its protocol document says, and keeps its profiles in files as OBS does.
type fakeOBS struct {
	mu       sync.Mutex
	password string
	version  string
	dir      string // of the profiles
	has      []string
	broken   []string // encoders it says it has and do not open
	now      string
	params   map[string]map[string]string // by profile: "Category/Name"
	servers  map[string]string
	video    map[string]map[string]any
	live     bool
	record   bool
	skipped  int
	frames   int
	rates    []string // the bitrates the stream took while it was on
	asked    []string
}

func newOBS(t *testing.T, version string, has ...string) (*fakeOBS, string) {
	f := &fakeOBS{password: "clave-buena", version: version, dir: filepath.Join(t.TempDir(), "obs-studio", "basic", "profiles"), has: has,
		params: map[string]map[string]string{}, servers: map[string]string{}, video: map[string]map[string]any{}}
	f.make("Mis eventos")
	f.servers[f.now] = "rtmp://otro"
	f.video[f.now] = map[string]any{"baseWidth": 1920.0, "baseHeight": 1080.0, "outputWidth": 1280.0, "outputHeight": 720.0, "fpsNumerator": 25.0, "fpsDenominator": 1.0}
	f.params[f.now]["Hotkeys/OBSBasic.StartStreaming"] = "F9"
	srv := httptest.NewServer(websocket.Server{Handler: f.serve})
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	return f, strings.TrimPrefix(srv.URL, "http://")
}

func (f *fakeOBS) make(name string) {
	f.now = name
	f.params[name] = map[string]string{"Audio/SampleRate": "48000", "Audio/ChannelSetup": "Stereo", "SimpleOutput/StreamEncoder": "x264"}
	f.video[name] = map[string]any{"baseWidth": 1280.0, "baseHeight": 720.0, "outputWidth": 1280.0, "outputHeight": 720.0, "fpsNumerator": 30.0, "fpsDenominator": 1.0}
	f.write()
}

// write leaves the profile's file as OBS does, in a folder with a name of its own.
func (f *fakeOBS) write() {
	d := filepath.Join(f.dir, strings.NewReplacer(" ", "_", "(", "", ")", "").Replace(f.now))
	_ = os.MkdirAll(d, 0o755)
	s := "\ufeff[General]\r\nName=" + f.now + "\r\n"
	for k, v := range f.params[f.now] {
		c, n, _ := strings.Cut(k, "/")
		s += "\r\n[" + c + "]\r\n" + n + "=" + v + "\r\n"
	}
	_ = os.WriteFile(filepath.Join(d, "basic.ini"), []byte(s), 0o644)
}

func (f *fakeOBS) enter(name string) bool {
	p := f.params[name]
	if p == nil {
		return false
	}
	f.now = name
	if e := p["SimpleOutput/StreamEncoder"]; e != "x264" && !slices.Contains(f.has, e) {
		p["SimpleOutput/StreamEncoder"] = "x264"
	}
	if f.live {
		f.rates = append(f.rates, f.bitrate())
	}
	return true
}

func (f *fakeOBS) file() map[string]any {
	b, _ := os.ReadFile(filepath.Join(f.dir, strings.NewReplacer(" ", "_", "(", "", ")", "").Replace(f.now), "streamEncoder.json"))
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

func (f *fakeOBS) bitrate() string {
	if f.params[f.now]["Output/Mode"] == "Advanced" {
		return fmt.Sprint(f.file()["bitrate"])
	}
	return f.params[f.now]["SimpleOutput/VBitrate"]
}

func (f *fakeOBS) do(kind string, d map[string]any) (out map[string]any, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, kind)
	str := func(k string) string { s, _ := d[k].(string); return s }
	p, out := f.params[f.now], map[string]any{}
	switch kind {
	case "GetVersion":
		out["obsVersion"] = f.version
	case "GetStreamStatus":
		out["outputActive"], out["outputSkippedFrames"], out["outputTotalFrames"] = f.live, f.skipped, f.frames
	case "GetRecordStatus":
		out["outputActive"] = f.record
	case "GetVirtualCamStatus", "GetReplayBufferStatus":
		return nil, 604
	case "GetStats":
		f.frames += 180
		out["cpuUsage"], out["activeFps"], out["renderTotalFrames"], out["renderSkippedFrames"], out["outputTotalFrames"], out["outputSkippedFrames"] = 7.5, 30, f.frames, 0, f.frames, f.skipped
	case "GetProfileList":
		names := []string{}
		for n := range f.params {
			names = append(names, n)
		}
		out["currentProfileName"], out["profiles"] = f.now, names
	case "CreateProfile":
		if f.params[str("profileName")] != nil {
			return nil, 601
		}
		f.make(str("profileName"))
	case "SetCurrentProfile":
		if !f.enter(str("profileName")) {
			return nil, 600
		}
	case "GetProfileParameter":
		if v, ok := p[str("parameterCategory")+"/"+str("parameterName")]; ok {
			out["parameterValue"] = v
		} else {
			out["parameterValue"] = nil
		}
	case "SetProfileParameter":
		if k := str("parameterCategory") + "/" + str("parameterName"); d["parameterValue"] == nil {
			delete(p, k)
		} else {
			p[k] = str("parameterValue")
		}
		f.write()
	case "GetVideoSettings":
		return f.video[f.now], 100
	case "SetVideoSettings":
		if f.live || f.record {
			return nil, 500
		}
		for k, v := range d {
			f.video[f.now][k] = v
		}
	case "GetStreamServiceSettings":
		out["streamServiceSettings"] = map[string]any{"server": f.servers[f.now]}
	case "SetStreamServiceSettings":
		s, _ := d["streamServiceSettings"].(map[string]any)
		f.servers[f.now], _ = s["server"].(string)
	case "StartStream":
		if f.live {
			return nil, 500
		}
		f.live = !slices.Contains(f.broken, p["SimpleOutput/StreamEncoder"])
	case "StopStream":
		if !f.live {
			return nil, 501
		}
		f.live = false
	default:
		return nil, 204
	}
	return out, 100
}

func (f *fakeOBS) serve(ws *websocket.Conn) {
	const salt, challenge = "c2FsdA==", "Y2hhbGxlbmdl"
	_ = websocket.JSON.Send(ws, map[string]any{"op": 0, "d": map[string]any{"rpcVersion": 1, "authentication": map[string]string{"challenge": challenge, "salt": salt}}})
	var id struct {
		D struct {
			Authentication string `json:"authentication"`
		} `json:"d"`
	}
	if websocket.JSON.Receive(ws, &id) != nil || id.D.Authentication != obsAnswer(f.password, salt, challenge) {
		return
	}
	_ = websocket.JSON.Send(ws, map[string]any{"op": 2, "d": map[string]any{"negotiatedRpcVersion": 1}})
	for {
		var r struct {
			D struct {
				Type string         `json:"requestType"`
				ID   string         `json:"requestId"`
				Data map[string]any `json:"requestData"`
			} `json:"d"`
		}
		if websocket.JSON.Receive(ws, &r) != nil {
			return
		}
		data, code := f.do(r.D.Type, r.D.Data)
		event := map[string]any{"eventType": "Other"} // events may come between
		if r.D.Type == "StartStream" && !f.live {
			event = map[string]any{"eventType": "StreamStateChanged", "eventData": map[string]any{"outputActive": false, "outputState": "OBS_WEBSOCKET_OUTPUT_STOPPED"}}
		}
		_ = websocket.JSON.Send(ws, map[string]any{"op": 5, "d": event})
		_ = websocket.JSON.Send(ws, map[string]any{"op": 7, "d": map[string]any{"requestType": r.D.Type, "requestId": r.D.ID, "requestStatus": map[string]any{"result": code == 100, "code": code}, "responseData": data}})
	}
}

// withFake is the program beside an OBS whose settings are in this computer, or not.
func withFake(t *testing.T, f *fakeOBS, host string, here bool, g gear.Gear) *App {
	t.Helper()
	opened = func(...string) []string { return nil } // one that is open in this computer is not for the tests
	if here {                                        // where OBS keeps its settings
		root := filepath.Dir(filepath.Dir(filepath.Dir(f.dir)))
		t.Setenv("AppData", root)
		t.Setenv("XDG_CONFIG_HOME", root)
	} else {
		t.Setenv("AppData", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	}
	a, _ := open(t)
	a.gear = g
	set := a.State().Settings
	set.OBS, set.Address, set.OBSHost, set.OBSPass, set.Port = true, address, host, f.password, freePort(t)
	if err := a.Apply(set); err != nil {
		t.Fatal(err)
	}
	return a
}

var desk = gear.Gear{CPU: "Intel Core i7-8700K", Threads: 12, GPUs: []gear.GPU{{Name: "NVIDIA GeForce GTX 1650", Maker: gear.NVIDIA}}}

func TestOBSIsSetUpAndStarted(t *testing.T) {
	// The example of the protocol's document.
	if got := obsAnswer("supersecretpassword", "lM1GncleQOaCu9lT1yeUZhFYnqhsLLP1G5lAGo3ixaI=", "+IxH4CnCiqpX1rM9scsNynZzbOe4KhDeYcTNS3PDaeY="); got != "1Ct943GAT+6YQUUX47Ia/ncufilbe6+oD6lY+5kaCu4=" {
		t.Errorf("the answer to the challenge: %s", got)
	}
	f, host := newOBS(t, "32.0.1", "nvenc", "nvenc_hevc")
	a := withFake(t, f, host, true, desk)
	set := a.State().Settings
	set.OBSPass = "mala"
	_ = a.Apply(set)
	if err := a.SetUpOBS(); err != ErrOBSPassword {
		t.Errorf("a wrong password: %v", err)
	}
	set.OBSPass = f.password
	_ = a.Apply(set)
	if err := a.withOBS(nil); err != nil {
		t.Fatal(err)
	}
	if o := a.State().OBS; !o.Connected || o.Ready || o.Own || o.Version != "32.0.1" || o.Profile != "Mis eventos" {
		t.Errorf("%+v", o)
	}
	f.record = true
	if err := a.SetUpOBS(); err != ErrOBSActive {
		t.Errorf("while it records: %v", err)
	}
	f.record = false
	if err := a.SetUpOBS(); err != nil {
		t.Fatal(err)
	}
	st := a.State()
	if !st.OBS.Ready || !st.OBS.Own || f.servers[ownProfile] != st.Source.URL {
		t.Errorf("%+v %s", st.OBS, f.servers[ownProfile])
	}
	// What the user had is as it was, and theirs is the canvas, the rate and the keys.
	if f.servers["Mis eventos"] != "rtmp://otro" || f.video["Mis eventos"]["outputHeight"] != 720.0 {
		t.Error("the user's profile was changed")
	}
	if p, v := f.params[ownProfile], f.video[ownProfile]; p["Hotkeys/OBSBasic.StartStreaming"] != "F9" || p["NodoEnlace/Mark"] != "" ||
		p["Output/Mode"] != "Advanced" || p["AdvOut/Encoder"] != "obs_nvenc_h264_tex" || v["baseWidth"] != 1920.0 || v["outputHeight"] != 1080.0 || v["fpsNumerator"] != 25.0 {
		t.Errorf("%v %v", p, v)
	}
	if e := f.file(); e["keyint_sec"] != 2.0 || e["bitrate"] != float64(st.Settings.Using.Video) || e["rate_control"] != "CBR" {
		t.Errorf("%v", e)
	}
	if err := a.StreamOBS(true); err != nil || !a.State().OBS.Streaming {
		t.Errorf("%v %+v", err, a.State().OBS)
	}
	if err := a.StreamOBS(true); err != nil {
		t.Errorf("starting twice: %v", err)
	}
	if err := a.SetUpOBS(); err != ErrOBSBusy {
		t.Errorf("changing it while it streams: %v", err)
	}
	if err := a.withOBS(func(c *obsConn, _ string) error { return a.tune(c, 2000) }); err != nil || !f.live || f.rates[len(f.rates)-1] != "2000" || a.State().OBS.Video != 2000 {
		t.Errorf("the bitrate while it streams: %v %v", err, f.rates)
	}
	if err := a.StreamOBS(false); err != nil || a.State().OBS.Streaming {
		t.Errorf("%v", err)
	}
	if err := a.RestoreOBS(); err != nil || f.now != "Mis eventos" || a.State().OBS.Own {
		t.Errorf("going back: %v %s", err, f.now)
	}
	if err := a.SetUpOBS(); err != nil || f.now != ownProfile || len(f.params) != 3 {
		t.Errorf("again: %v %s %d", err, f.now, len(f.params))
	}
}

func TestOBSOfOtherComputersAndVersions(t *testing.T) {
	for _, c := range []struct {
		name, version string
		here          bool
		has, broken   []string
		g             gear.Gear
		encoder, mode string
	}{
		{"in another computer", "32.0.0", false, []string{"nvenc"}, nil, desk, "nvenc", "Simple"},
		{"an old one", "28.0.0", true, []string{"nvenc"}, nil, desk, "nvenc", "Simple"},
		{"a card without its encoder", "32.0.0", true, nil, nil, desk, "x264", "Advanced"},
		{"no card at all", "32.0.0", false, nil, nil, gear.Gear{CPU: "Intel Celeron N4020", Threads: 2}, "x264", "Simple"},
		{"an encoder that does not open", "32.0.0", true, []string{"nvenc", "qsv"}, []string{"nvenc"},
			gear.Gear{Threads: 8, GPUs: []gear.GPU{{Name: "Intel UHD Graphics 630", Maker: gear.Intel}, {Name: "GeForce GTX 1050", Maker: gear.NVIDIA}}}, "qsv", "Advanced"},
	} {
		f, host := newOBS(t, c.version, c.has...)
		f.broken = c.broken
		a := withFake(t, f, host, c.here, c.g)
		if err := a.SetUpOBS(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if err := a.StreamOBS(true); err != nil || !f.live {
			t.Errorf("%s: it does not start: %v", c.name, err)
		}
		u := a.State().Settings.Using
		if u.Encoder.ID != c.encoder || f.params[ownProfile]["Output/Mode"] != c.mode {
			t.Errorf("%s: %s in mode %s", c.name, u.Encoder.ID, f.params[ownProfile]["Output/Mode"])
		}
		if c.mode == "Simple" && c.encoder == "x264" && f.params[ownProfile]["SimpleOutput/x264Settings"] != "keyint=50" {
			t.Errorf("%s: %v", c.name, f.params[ownProfile])
		}
		if err := a.withOBS(func(c *obsConn, _ string) error { return a.tune(c, 900) }); err != nil || f.rates[len(f.rates)-1] != "900" {
			t.Errorf("%s: the bitrate while it streams: %v %v", c.name, err, f.rates)
		}
	}
}

// Another sound would make OBS ask to start again, in a window that stops everything.
func TestOBSWithAnotherSoundKeepsItsProfile(t *testing.T) {
	f, host := newOBS(t, "32.0.0", "nvenc")
	f.params["Mis eventos"]["Audio/SampleRate"] = "44100"
	a := withFake(t, f, host, true, desk)
	if err := a.SetUpOBS(); err != nil || f.now != "Mis eventos" || len(f.params) != 1 || !a.State().OBS.Ready || a.State().Settings.Using != nil {
		t.Errorf("%v %s %d %+v", err, f.now, len(f.params), a.State().OBS)
	}
}

func TestAComputerThatDoesNotManageGetsSomethingLighter(t *testing.T) {
	f, host := newOBS(t, "32.0.0")
	a := withFake(t, f, host, true, gear.Gear{CPU: "Intel Core i5", Threads: 8})
	if err := a.SetUpOBS(); err != nil {
		t.Fatal(err)
	}
	if err := a.StreamOBS(true); err != nil {
		t.Fatal(err)
	}
	for range 4 { // a third of the pictures are lost
		f.mu.Lock()
		f.skipped += 60
		f.mu.Unlock()
		_ = a.withOBS(nil)
	}
	if o := a.State().OBS; o.Trouble != "encode" {
		t.Errorf("%+v", o)
	}
	var sizes []int
	for {
		sizes = append(sizes, a.State().Settings.Using.Height)
		if err := a.LightenOBS(); err == ErrLightest {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if !f.live {
			t.Fatal("it did not go on streaming")
		}
	}
	if !slices.Equal(sizes, []int{1080, 720, 540, 480, 360}) {
		t.Errorf("%v", sizes)
	}
	set := a.State().Settings
	set.Want = gear.WantMotion
	if _ = a.Apply(set); a.State().Settings.Most != 0 {
		t.Error("another choice begins again")
	}
}

func TestOBSIsFound(t *testing.T) {
	f, host := newOBS(t, "32.0.0")
	a := withFake(t, f, "127.0.0.1:1", true, desk)
	dir := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(f.dir))), "obs-studio", "plugin_config", "obs-websocket")
	_ = os.MkdirAll(dir, 0o755)
	_, port, _ := strings.Cut(host, ":")
	put := func(on bool) {
		_ = os.WriteFile(filepath.Join(dir, "config.json"), fmt.Appendf(nil, `{"server_enabled":%v,"server_port":%s,"auth_required":true,"server_password":"clave-buena"}`, on, port), 0o644)
	}
	put(false)
	if err := a.FindOBS(); err != ErrOBSOff {
		t.Errorf("with its remote control off: %v", err)
	}
	put(true)
	if err := a.FindOBS(); err != nil || !a.State().OBS.Connected || !a.State().Settings.OBS || a.State().Settings.OBSHost != host {
		t.Errorf("%v %+v", err, a.State().OBS)
	}
}

// The quality goes down before anything is lost, stays at what the links give and comes back with them, without going up
// and down all the time.
func TestTheQualityFollowsTheLinks(t *testing.T) {
	const step = lookEvery
	var k care
	now, room := time.Unix(1000, 0), 9000.0
	video, queue, late := 6000, 0.0, uint64(0) // kbit
	var past [4]float64
	changes := 0
	run := func(d time.Duration) (mean float64) {
		n := 0
		for end := now.Add(d); now.Before(end); now = now.Add(step) {
			queue += float64(video+160) * 1.06 * step.Seconds()
			out := min(queue, room*step.Seconds())
			queue -= out
			copy(past[1:], past[:])
			past[0] = out / step.Seconds()
			if queue > 2*room { // two seconds
				queue = 2 * room
				late++
			}
			taken := 0.0
			for _, x := range past {
				taken += x
			}
			to := k.next(now, video, 6000, 160, 1000*queue/room, 250, late, taken/float64(len(past)))
			if to != video {
				changes++
			}
			video = to
			mean += float64(video)
			n++
		}
		return mean / float64(n)
	}
	run(time.Minute)
	if video != 6000 || changes != 0 {
		t.Fatalf("with room: %d, %d changes", video, changes)
	}
	room = 3000
	run(30 * time.Second)
	if late > 0 || video > 2700 || video < 2000 {
		t.Errorf("with 3 Mbit/s: %d, %d late", video, late)
	}
	changes = 0
	if mean := run(20 * time.Minute); changes > 30 || late > 0 || mean < 2100 {
		t.Errorf("in 20 minutes: %d changes, %d late, %.0f kbit/s", changes, late, mean)
	}
	room = 9000
	run(8 * time.Minute)
	if video != 6000 {
		t.Errorf("when the links came back: %d", video)
	}
	k.with(3, now) // a network leaves and is back soon: so is the quality
	k.with(2, now)
	room = 3000
	run(15 * time.Second)
	low := video
	k.with(3, now)
	room = 9000
	if run(75 * time.Second); low > 2700 || video != 6000 {
		t.Errorf("a network left and came back: %d and then %d", low, video)
	}
	room = 3000 // the same without knowing why
	run(20 * time.Second)
	room = 9000
	if run(130 * time.Second); video != 6000 {
		t.Errorf("two minutes after: %d", video)
	}
	room = 500 // almost nothing: it does what it can, and comes back
	run(time.Minute)
	if video > 400 {
		t.Errorf("with half a Mbit/s: %d", video)
	}
	room = 9000
	if run(8 * time.Minute); video != 6000 {
		t.Errorf("after almost nothing: %d", video)
	}
}

func TestWhatTheLinksGive(t *testing.T) {
	s := Settings{Uses: map[string]string{"b": uplink.UseOff}, Memory: Memory{Measured: []uplink.Capacity{{ID: "a", Mbps: 8}, {ID: "b", Mbps: 50}, {ID: "c", Mbps: 3}, {ID: "d"}}}}
	if s.total() != 11 {
		t.Error(s.total())
	}
	if s.Mirror = true; s.total() != 3 {
		t.Error("with a copy by each link, the slowest one counts")
	}
}
