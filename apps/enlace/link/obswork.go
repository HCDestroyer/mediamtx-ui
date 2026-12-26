package link

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"nodo/enlace/gear"
)

// The profiles this program keeps in OBS. The user's own stay as they are. The second one is only a place to go and come
// back from: OBS reads the bitrate again when the profile changes, without stopping the stream.
const (
	ownProfile  = "Nodo Enlace"
	twinProfile = "Nodo Enlace (ajuste)"
)

// obsView is what this program remembers of OBS between looks.
type obsView struct {
	conn  *obsConn
	host  string // what conn was made with
	pass  string
	past  []obsSample
	care  care
	dir   string // of the settings of this OBS, "" until it is found
	video int
}

type obsSample struct{ rendered, renderSkipped, encoded, encodeSkipped int }

// withOBS does something with OBS over the connection there is, or a new one, and keeps how OBS is after. One at a time.
func (a *App) withOBS(do func(*obsConn, string) error) error {
	a.obsLock.Lock()
	defer a.obsLock.Unlock()
	a.mu.Lock()
	host, pass, url := a.set.OBSHost, a.set.OBSPass, ""
	if t, err := ParseAddress(a.set.Address); err == nil {
		url = SourceURL(t, a.set.Port)
	}
	a.mu.Unlock()
	if host == "" {
		host = defaultOBS
	}
	v := &a.view
	if v.conn != nil && (v.host != host || v.pass != pass) {
		v.drop()
	}
	st, err := a.tryOBS(host, pass, url, do)
	if err != nil && v.conn == nil && !errors.Is(err, ErrOBSAway) && !errors.Is(err, ErrOBSPassword) {
		st, err = a.tryOBS(host, pass, url, do) // the connection was an old one
	}
	if err != nil {
		st.Error = err.Error()
	}
	a.mu.Lock()
	a.obs = st
	a.mu.Unlock()
	return err
}

func (a *App) tryOBS(host, pass, url string, do func(*obsConn, string) error) (OBSState, error) {
	v := &a.view
	if v.conn == nil {
		c, err := dialOBS(host, pass)
		if err != nil {
			v.past = nil
			return OBSState{}, err
		}
		v.conn, v.host, v.pass = c, host, pass
	}
	c := v.conn
	var err error
	if do != nil {
		err = do(c, url)
	}
	st, e := a.look(c, url)
	if e != nil {
		v.drop()
		if err == nil {
			err = e
		}
	}
	return st, err
}

func (v *obsView) drop() {
	if v.conn != nil {
		v.conn.close()
		v.conn = nil
	}
}

// look asks OBS how it is.
func (a *App) look(c *obsConn, url string) (OBSState, error) {
	v := &a.view
	st := OBSState{Connected: true}
	var version struct{ OBSVersion string }
	var s struct {
		OutputActive, OutputReconnecting       bool
		OutputSkippedFrames, OutputTotalFrames int
	}
	var service struct {
		StreamServiceSettings struct{ Server string }
	}
	var profiles struct{ CurrentProfileName string }
	var x struct {
		CPUUsage, ActiveFPS                    float64
		RenderSkippedFrames, RenderTotalFrames int
		OutputSkippedFrames, OutputTotalFrames int
	}
	for _, q := range []struct {
		kind string
		into any
	}{{"GetVersion", &version}, {"GetStreamStatus", &s}, {"GetStreamServiceSettings", &service}, {"GetProfileList", &profiles}, {"GetStats", &x}} {
		if err := c.ask(q.kind, nil, q.into); err != nil {
			return st, err
		}
	}
	st.Version, st.Streaming, st.Dropped, st.Frames = version.OBSVersion, s.OutputActive, s.OutputSkippedFrames, s.OutputTotalFrames
	st.Ready = url != "" && service.StreamServiceSettings.Server == url
	st.Profile, st.CPU, st.FPS = profiles.CurrentProfileName, x.CPUUsage, x.ActiveFPS
	st.Own = st.Profile == ownProfile
	if !st.Own && st.Profile != twinProfile {
		n, err := canvas(c)
		if err != nil {
			return st, err
		}
		a.mu.Lock()
		a.set.Canvas = &n
		a.mu.Unlock()
	}
	if !st.Streaming {
		v.past = nil
		return st, nil
	}
	v.past = append(v.past, obsSample{x.RenderTotalFrames, x.RenderSkippedFrames, x.OutputTotalFrames, x.OutputSkippedFrames})
	if len(v.past) > 8 {
		v.past = v.past[1:]
	}
	st.Trouble = strained(v.past)
	if st.Own {
		if v.video == 0 { // it was already streaming when this program opened
			v.video, _ = strconv.Atoi(c.param("SimpleOutput", "VBitrate"))
		}
		st.Video = v.video
	}
	return st, nil
}

// strained says which part of the computer does not manage: more than one picture in twenty was skipped in the last
// samples.
func strained(past []obsSample) string {
	if len(past) < 3 {
		return ""
	}
	from, to := past[0], past[len(past)-1]
	over := func(skipped, total int) bool { return total > 100 && skipped*20 > total }
	switch {
	case over(to.renderSkipped-from.renderSkipped, to.rendered-from.rendered):
		return "render"
	case over(to.encodeSkipped-from.encodeSkipped, to.encoded-from.encoded):
		return "encode"
	}
	return ""
}

func canvas(c *obsConn) (Canvas, error) {
	var v struct{ BaseWidth, BaseHeight, FPSNumerator, FPSDenominator int }
	err := c.ask("GetVideoSettings", nil, &v)
	return Canvas{Width: v.BaseWidth, Height: v.BaseHeight, Rate: gear.Rate{Num: v.FPSNumerator, Den: v.FPSDenominator}}, err
}

// pollOBS looks at OBS every second while it streams and every three when not.
func (a *App) pollOBS() {
	a.mu.Lock()
	on, now := a.set.OBS, time.Now()
	if on && !a.obs.Streaming && now.Sub(a.looked) < 2900*time.Millisecond {
		a.mu.Unlock()
		return
	}
	a.looked = now
	if !on {
		a.obs = OBSState{}
	}
	a.mu.Unlock()
	if !on {
		a.obsLock.Lock()
		a.view.drop()
		a.obsLock.Unlock()
		return
	}
	_ = a.withOBS(nil)
}

// still makes sure that nothing in OBS keeps its video from changing.
func still(c *obsConn) error {
	for _, q := range []string{"GetStreamStatus", "GetRecordStatus", "GetVirtualCamStatus", "GetReplayBufferStatus"} {
		var s struct{ OutputActive bool }
		if err := c.ask(q, nil, &s); err != nil {
			continue // there is no virtual camera, or no replay buffer
		}
		if s.OutputActive {
			if q == "GetStreamStatus" {
				return ErrOBSBusy
			}
			return ErrOBSActive
		}
	}
	return nil
}

// SetUpOBS makes OBS send here with the quality this computer and its links manage, in a profile of its own.
func (a *App) SetUpOBS() error {
	return a.withOBS(func(c *obsConn, url string) error {
		if url == "" {
			return ErrNoAddress
		}
		if err := still(c); err != nil {
			return err
		}
		return a.setUp(c, url)
	})
}

// StreamOBS starts or stops OBS's stream.
func (a *App) StreamOBS(on bool) error {
	return a.withOBS(func(c *obsConn, url string) error {
		if !on {
			return stopStream(c)
		}
		return a.startStream(c, url)
	})
}

func stopStream(c *obsConn) error {
	if err := c.ask("StopStream", nil, nil); err != nil && !strings.Contains(err.Error(), "(501)") { // it was not on
		return err
	}
	for range 40 {
		if on, _ := streaming(c); !on {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ErrOBSBusy
}

func streaming(c *obsConn) (on, trying bool) {
	var s struct{ OutputActive, OutputReconnecting bool }
	_ = c.ask("GetStreamStatus", nil, &s)
	return s.OutputActive, s.OutputReconnecting
}

func start(c *obsConn) error {
	begin := time.Now()
	c.stopped = false
	if err := c.ask("StartStream", nil, nil); err != nil && !strings.Contains(err.Error(), "(500)") { // it was already on
		return err
	}
	for range 60 {
		on, trying := streaming(c)
		if on && !trying {
			return nil
		}
		if c.stopped { // at once: it did not get to call anybody
			if time.Since(begin) < 1500*time.Millisecond {
				return errEncoder
			}
			return ErrOBSStart
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ErrOBSStart
}

// startStream starts OBS's stream. An encoder that OBS said it had may still fail to open (the card is busy with other
// streams, or its driver is old): then the next one takes its place.
func (a *App) startStream(c *obsConn, url string) error {
	err := start(c)
	if err == ErrOBSStart { // the server took too long to answer
		_ = stopStream(c)
		err = start(c)
	}
	for range 3 {
		if !errors.Is(err, errEncoder) {
			return err
		}
		var in struct{ CurrentProfileName string }
		_ = c.ask("GetProfileList", nil, &in)
		a.mu.Lock()
		p := a.set.Using
		if p == nil || !p.Encoder.Hardware() || in.CurrentProfileName != ownProfile {
			a.mu.Unlock()
			return err
		}
		if a.broken = append(a.broken, p.Encoder.ID); slices.Contains(a.broken[:len(a.broken)-1], p.Encoder.ID) {
			a.mu.Unlock()
			return err
		}
		a.mu.Unlock()
		if e := stopStream(c); e != nil {
			return err
		}
		if e := a.setUp(c, url); e != nil {
			return e
		}
		err = start(c)
	}
	return err
}

// RestoreOBS goes back to the profile the user had.
func (a *App) RestoreOBS() error {
	return a.withOBS(func(c *obsConn, _ string) error {
		if err := still(c); err != nil {
			return err
		}
		a.mu.Lock()
		name := a.set.UserProfile
		a.mu.Unlock()
		if name == "" {
			return nil
		}
		return c.ask("SetCurrentProfile", map[string]any{"profileName": name}, nil)
	})
}

// LightenOBS chooses a lighter stream because the computer does not manage this one. The size of the picture cannot
// change while streaming, so there is a cut of a few seconds.
func (a *App) LightenOBS() error {
	return a.withOBS(func(c *obsConn, url string) error {
		a.mu.Lock()
		p, was := a.set.Using, a.set.Most
		if p == nil {
			a.mu.Unlock()
			return ErrLightest
		}
		a.set.Most = p.Pixels() * 8 / 10
		if a.plan(p.Encoder).Pixels() >= p.Pixels() {
			a.set.Most = was
			a.mu.Unlock()
			return ErrLightest
		}
		a.mu.Unlock()
		on, _ := streaming(c)
		if on {
			if err := stopStream(c); err != nil {
				return err
			}
		}
		if err := still(c); err != nil {
			return err
		}
		if err := a.setUp(c, url); err != nil || !on {
			return err
		}
		return a.startStream(c, url)
	})
}
