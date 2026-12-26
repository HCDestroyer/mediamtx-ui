package link

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"nodo/enlace/gear"
)

// What a new profile takes from the user's: with other sound settings OBS would have to start again, the colours are
// those of their cameras, and the keys go on working.
var inherited = map[string][]string{
	"Audio": {"SampleRate", "ChannelSetup", "MonitoringDeviceId", "MonitoringDeviceName"},
	"Video": {"ColorFormat", "ColorSpace", "ColorRange", "SdrWhiteLevel", "HdrNominalPeakLevel", "ScaleType", "AutoRemux"},
	"Hotkeys": {"OBSBasic.StartStreaming", "OBSBasic.StopStreaming", "OBSBasic.ForceStopStreaming", "OBSBasic.StartRecording", "OBSBasic.StopRecording",
		"OBSBasic.PauseRecording", "OBSBasic.UnpauseRecording", "OBSBasic.StartVirtualCam", "OBSBasic.StopVirtualCam", "OBSBasic.EnablePreview",
		"OBSBasic.DisablePreview", "OBSBasic.EnablePreviewProgram", "OBSBasic.DisablePreviewProgram", "OBSBasic.Transition", "OBSBasic.ResetStats", "OBSBasic.Screenshot"},
	"SimpleOutput": {"FilePath", "RecFormat2"},
	"AdvOut":       {"RecFilePath", "RecFormat2"},
}

func (c *obsConn) param(category, name string) string {
	var p struct{ ParameterValue *string }
	if c.ask("GetProfileParameter", map[string]any{"parameterCategory": category, "parameterName": name}, &p) != nil || p.ParameterValue == nil {
		return ""
	}
	return *p.ParameterValue
}

func (c *obsConn) setParam(category, name, value string) error {
	return c.ask("SetProfileParameter", map[string]any{"parameterCategory": category, "parameterName": name, "parameterValue": value}, nil)
}

func (c *obsConn) profile(name string) error {
	return c.ask("SetCurrentProfile", map[string]any{"profileName": name}, nil)
}

// again has OBS read the profile once more, by leaving it and coming back.
func (c *obsConn) again() error {
	if err := c.profile(twinProfile); err != nil {
		return err
	}
	return c.profile(ownProfile)
}

// plan is the stream for this computer now, made with e. The caller holds the lock.
func (a *App) plan(e gear.Encoder) gear.Plan {
	n := gear.Need{Want: a.set.Want, Mbps: a.set.total()}
	if k := a.set.Canvas; k != nil {
		n.Width, n.Height, n.Rate = k.Width, k.Height, k.Rate
	}
	return gear.Make(e.AtMost(a.set.Most), n)
}

// likely is the encoder OBS took the last time, or the best this computer should have. The caller holds the lock.
func (a *App) likely() gear.Encoder {
	list := a.gear.Encoders(a.set.HEVC)
	if u := a.set.Using; u != nil && !(a.set.HEVC && !u.Encoder.HEVC && u.Encoder.Hardware()) {
		for _, e := range list {
			if e.ID == u.Encoder.ID {
				return e
			}
		}
	}
	for _, e := range list {
		if !slices.Contains(a.broken, e.ID) {
			return e
		}
	}
	return list[len(list)-1]
}

// setUp fills the two profiles and leaves OBS in the good one.
func (a *App) setUp(c *obsConn, url string) error {
	var list struct {
		CurrentProfileName string
		Profiles           []string
	}
	if err := c.ask("GetProfileList", nil, &list); err != nil {
		return err
	}
	mine := list.CurrentProfileName == ownProfile || list.CurrentProfileName == twinProfile
	a.mu.Lock()
	if theirs := slices.DeleteFunc(slices.Clone(list.Profiles), func(n string) bool { return n == ownProfile || n == twinProfile }); !slices.Contains(theirs, a.set.UserProfile) {
		a.set.UserProfile = ""
		if len(theirs) == 1 {
			a.set.UserProfile = theirs[0]
		}
	}
	a.mu.Unlock()
	keep := map[string]map[string]string{}
	if !mine {
		// OBS asks, with a window that stops everything, to start again when a profile has another sound. A new one comes with
		// these values.
		sound := c.param("Audio", "SampleRate") + " " + c.param("Audio", "ChannelSetup")
		a.mu.Lock()
		has := a.set.UserAudio
		a.mu.Unlock()
		if has == "" || !slices.Contains(list.Profiles, ownProfile) || !slices.Contains(list.Profiles, twinProfile) {
			has = "48000 Stereo"
		}
		if !strings.EqualFold(strings.TrimSpace(sound), has) && strings.TrimSpace(sound) != "" {
			return a.inPlace(c, url)
		}
		for category, names := range inherited {
			keep[category] = map[string]string{}
			for _, n := range names {
				if v := c.param(category, n); v != "" {
					keep[category][n] = v
				}
			}
		}
		n, err := canvas(c)
		if err != nil {
			return err
		}
		a.mu.Lock()
		a.set.UserProfile, a.set.UserAudio, a.set.Canvas = list.CurrentProfileName, has, &n
		a.mu.Unlock()
	}
	for _, name := range []string{twinProfile, ownProfile} {
		do := "SetCurrentProfile"
		if !slices.Contains(list.Profiles, name) {
			do = "CreateProfile"
		}
		if err := c.ask(do, map[string]any{"profileName": name}, nil); err != nil {
			return err
		}
		for category, values := range keep {
			for n, v := range values {
				if err := c.setParam(category, n, v); err != nil {
					return err
				}
			}
		}
	}
	e, err := a.working(c)
	if err != nil {
		return err
	}
	a.mu.Lock()
	p, base := a.plan(e), a.set.Canvas
	a.mu.Unlock()
	a.view.dir = a.findDir(c)
	id := advancedID(p.Encoder.ID)
	if a.view.dir == "" || !recent(c.version()) {
		id = ""
	}
	for _, name := range []string{twinProfile, ownProfile} {
		if err := c.profile(name); err != nil {
			return err
		}
		if err := fillProfile(c, p, id, url, base); err != nil {
			return err
		}
	}
	if id != "" {
		if err := a.writeEncoder(p); err != nil {
			return err
		}
	}
	if err := c.again(); err != nil { // the outputs are made with what the profile has when it comes in
		return err
	}
	a.view.video, a.view.past, a.view.care = p.Video, nil, care{}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.set.Using, a.set.Exact = &p, id != ""
	return save(a.path, a.set)
}

// inPlace only changes where the user's profile sends to: a new one would make OBS start again.
func (a *App) inPlace(c *obsConn, url string) error {
	a.mu.Lock()
	a.set.Using = nil
	a.mu.Unlock()
	return c.setService(url)
}

func (c *obsConn) setService(url string) error {
	return c.ask("SetStreamServiceSettings", map[string]any{"streamServiceType": "rtmp_custom",
		"streamServiceSettings": map[string]any{"server": url, "key": "", "use_auth": false}}, nil)
}

// working is the best encoder that OBS has here. OBS changes one it does not have for the processor's when a profile
// comes in, and so tells.
func (a *App) working(c *obsConn) (gear.Encoder, error) {
	a.mu.Lock()
	list := a.gear.Encoders(a.set.HEVC)
	broken := slices.Clone(a.broken)
	a.mu.Unlock()
	for _, e := range list {
		if !e.Hardware() || slices.Contains(broken, e.ID) {
			continue
		}
		if err := c.setParam("SimpleOutput", "StreamEncoder", e.ID); err != nil {
			return e, err
		}
		if err := c.again(); err != nil {
			return e, err
		}
		if c.param("SimpleOutput", "StreamEncoder") == e.ID {
			return e, nil
		}
	}
	return list[len(list)-1], nil
}

func fillProfile(c *obsConn, p gear.Plan, advanced, url string, base *Canvas) error {
	mode := "Simple"
	if advanced != "" {
		mode = "Advanced"
	}
	set := [][3]string{
		{"Output", "Mode", mode}, {"Output", "Reconnect", "true"}, {"Output", "RetryDelay", "2"}, {"Output", "MaxRetries", "10000"},
		{"SimpleOutput", "StreamEncoder", p.Encoder.ID}, {"SimpleOutput", "VBitrate", strconv.Itoa(p.Video)}, {"SimpleOutput", "ABitrate", strconv.Itoa(p.Audio)},
		{"SimpleOutput", presetParam(p.Encoder.ID), p.Preset},
	}
	if advanced != "" {
		set = append(set, [][3]string{{"AdvOut", "Encoder", advanced}, {"AdvOut", "TrackIndex", "1"}, {"AdvOut", "Track1Bitrate", strconv.Itoa(p.Audio)}}...)
	} else if !p.Encoder.Hardware() { // the only encoder that takes options of its own there
		set = append(set, [][3]string{{"SimpleOutput", "UseAdvanced", "true"}, {"SimpleOutput", "x264Settings", "keyint=" + strconv.Itoa(int(2*p.Rate.Per()+0.5))}}...)
	}
	for _, x := range set {
		if err := c.setParam(x[0], x[1], x[2]); err != nil {
			return err
		}
	}
	v := map[string]any{"outputWidth": p.Width, "outputHeight": p.Height, "fpsNumerator": p.Rate.Num, "fpsDenominator": p.Rate.Den}
	if base != nil && base.Width > 0 {
		v["baseWidth"], v["baseHeight"] = base.Width, base.Height
	}
	if err := c.ask("SetVideoSettings", v, nil); err != nil {
		return err
	}
	return c.setService(url)
}

func presetParam(encoder string) string {
	switch strings.TrimSuffix(encoder, "_hevc") {
	case "nvenc":
		return "NVENCPreset2"
	case "amd":
		return "AMDPreset"
	case "qsv":
		return "QSVPreset"
	}
	return "Preset"
}

// advancedID is the name of an encoder in OBS's advanced mode, since its version 31.
func advancedID(encoder string) string {
	return map[string]string{"nvenc": "obs_nvenc_h264_tex", "nvenc_hevc": "obs_nvenc_hevc_tex", "amd": "h264_texture_amf", "amd_hevc": "h265_texture_amf",
		"qsv": "obs_qsv11_v2", "x264": "obs_x264"}[encoder]
}

func (c *obsConn) version() string {
	var v struct{ OBSVersion string }
	_ = c.ask("GetVersion", nil, &v)
	return v.OBSVersion
}

func recent(version string) bool {
	n, _, _ := strings.Cut(version, ".")
	major, _ := strconv.Atoi(n)
	return major >= 31
}

// encoderSettings are those of the advanced mode: only there may the key pictures come every two seconds, which a Nodo
// needs to cut the video in parts.
func encoderSettings(p gear.Plan) map[string]any {
	s := map[string]any{"rate_control": "CBR", "bitrate": p.Video, "keyint_sec": 2, "preset": p.Preset}
	if p.Encoder.HEVC {
		s["profile"] = "main"
	} else {
		s["profile"] = "high"
	}
	switch strings.TrimSuffix(p.Encoder.ID, "_hevc") {
	case "nvenc":
		// How many B-frames a card can make depends on the format: OBS knows.
		s["lookahead"], s["tune"], s["multipass"] = false, "hq", "qres"
		if p.Preset < "p5" {
			s["multipass"] = "disabled"
		}
	case "qsv":
		delete(s, "preset")
		s["target_usage"] = map[string]string{"quality": "TU2", "balanced": "TU4", "speed": "TU7"}[p.Preset]
	}
	return s
}

// writeEncoder leaves the encoder's settings where OBS reads them, in both profiles.
func (a *App) writeEncoder(p gear.Plan) error {
	b, err := json.Marshal(encoderSettings(p))
	if err != nil {
		return err
	}
	for _, name := range []string{twinProfile, ownProfile} {
		dir := profileDir(a.view.dir, name)
		if dir == "" {
			return ErrOBSMissing
		}
		if err := writeWhole(filepath.Join(dir, "streamEncoder.json"), b); err != nil {
			return err
		}
	}
	return nil
}

// tune changes the bitrate, without a cut if it is streaming.
func (a *App) tune(c *obsConn, video int) error {
	a.mu.Lock()
	using, exact := a.set.Using, a.set.Exact
	a.mu.Unlock()
	if using == nil {
		return nil
	}
	p := *using
	p.Video = video
	if exact {
		if a.view.dir == "" {
			if a.view.dir = a.findDir(c); a.view.dir == "" {
				return ErrOBSMissing
			}
		}
		if err := a.writeEncoder(p); err != nil {
			return err
		}
	}
	rate := strconv.Itoa(video)
	if err := c.setParam("SimpleOutput", "VBitrate", rate); err != nil {
		return err
	}
	if err := c.profile(twinProfile); err != nil {
		return err
	}
	err := c.setParam("SimpleOutput", "VBitrate", rate)
	if e := c.profile(ownProfile); e != nil {
		return e
	}
	if err == nil {
		a.view.video = video
	}
	return err
}

// findDir is the folder with the profiles of the OBS on the other side, if it is one of this computer: a mark left in the
// profile by the remote control has to be in its file.
func (a *App) findDir(c *obsConn) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	mark := hex.EncodeToString(b)
	if c.setParam("NodoEnlace", "Mark", mark) != nil {
		return ""
	}
	defer c.ask("SetProfileParameter", map[string]any{"parameterCategory": "NodoEnlace", "parameterName": "Mark", "parameterValue": nil}, nil)
	for _, base := range configDirs() {
		dir := profilesOf(base)
		if d := profileDir(dir, ownProfile); d != "" {
			if ini, err := os.ReadFile(filepath.Join(d, "basic.ini")); err == nil && strings.Contains(string(ini), mark) {
				return dir
			}
		}
	}
	return ""
}

// profileDir is the folder of a profile, whose name is not quite the profile's.
func profileDir(profiles, name string) string {
	found, _ := filepath.Glob(filepath.Join(profiles, "*", "basic.ini"))
	for _, f := range found {
		if iniValue(f, "General", "Name") == name {
			return filepath.Dir(f)
		}
	}
	return ""
}
