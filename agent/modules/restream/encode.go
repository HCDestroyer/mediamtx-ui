package restream

import (
	"fmt"
	"math"
	"strconv"
)

// Plan is how a source goes out: what is copied, what is converted, and to what.
type Plan struct {
	// Copy sends the picture as it comes.
	Copy bool `json:"copy"`
	// Why the picture is converted, for the panel: codec, interlaced, format, vertical, or "" when the operator asked.
	Why string `json:"why,omitempty"`
	// Video is what the platforms receive.
	Video Video `json:"video"`
	Kbps  int   `json:"kbps,omitempty"` // of the picture; 0 when copied
	// AudioCopy sends the audio as it comes. Silent says the channel has none: platforms refuse a stream without it.
	AudioCopy bool `json:"audioCopy"`
	Silent    bool `json:"silent,omitempty"`
	track     int
	gpu       bool
	vertical  bool
	deint     bool
}

const audioKbps = 160

// kbpsFor is the picture's bitrate for a size and frame rate, in the range the platforms recommend for H.264.
func kbpsFor(height int, fps float64) int {
	k := 5000
	switch {
	case height <= 360:
		k = 900
	case height <= 480:
		k = 1600
	case height <= 540:
		k = 2200
	case height <= 720:
		k = 3500
	case height <= 1080:
		k = 5000
	case height <= 1440:
		k = 9000
	default:
		k = 18000
	}
	if fps > 31 {
		k = k * 6 / 5
	}
	return k
}

func even(n float64) int { return int(math.Round(n/2)) * 2 }

// makePlan decides how a source goes out with a quality.
func makePlan(m Media, q Quality) Plan {
	p := Plan{track: q.AudioTrack, gpu: q.GPU, vertical: q.Vertical}
	if p.track >= len(m.Audio) {
		p.track = 0
	}
	aac := false
	if len(m.Audio) == 0 || m.Audio[p.track].Rate == 0 {
		p.Silent = true
	} else {
		a := m.Audio[p.track]
		aac = a.Codec == "aac" && a.Channels == "stereo" && (a.Rate == 48000 || a.Rate == 44100)
	}
	v := Video{}
	if m.Video != nil {
		v = *m.Video
	}
	switch {
	case v.Codec != "h264":
		p.Why = "codec"
	case v.pixfmt != "yuv420p" && v.pixfmt != "yuvj420p" || v.Width == 0:
		p.Why = "format"
	case v.Interlaced:
		p.Why = "interlaced"
	case q.Vertical:
		p.Why = "vertical"
	}
	p.Copy = q.Mode == ModeCopy || q.Mode == ModeAuto && p.Why == "" && q.Height == 0 && q.Kbps == 0 && q.FPS == 0
	if p.Copy {
		p.Why, p.Video, p.AudioCopy = "", v, aac
		return p
	}
	// The picture is never made larger, and by default no larger than 1080: more costs a lot and few platforms take it.
	src := v.Height
	if src == 0 {
		src = 1080
	}
	h := q.Height
	if h == 0 {
		h = min(src, 1080)
	}
	if !q.Vertical {
		h = min(h, src)
	}
	fps := v.FPS
	if q.FPS > 0 {
		fps = float64(q.FPS)
	}
	if fps < 10 || fps > 61 {
		fps = 25
	}
	shape := v.shape
	if shape < 0.3 || shape > 4 {
		shape = 16.0 / 9
	}
	out := Video{Codec: "h264", FPS: fps, Height: even(float64(h)), Width: even(float64(h) * shape)}
	if q.Vertical {
		if q.Height == 0 || q.Height > 1080 {
			h = min(1080, max(720, src))
		}
		out.Width, out.Height = even(float64(h)), even(float64(h)*16/9)
	}
	p.deint = v.Interlaced || v.Codec == "mpeg2video"
	p.Video, p.Kbps = out, q.Kbps
	if p.Kbps == 0 {
		p.Kbps = kbpsFor(h, out.FPS)
	}
	return p
}

// follow makes a plan give a video like another's, so a change of source goes unnoticed.
func (p *Plan) follow(o Plan) {
	p.Video = Video{Codec: "h264", Width: even(float64(o.Video.Width)), Height: even(float64(o.Video.Height)), FPS: o.Video.FPS}
	if o.Copy && p.Video.Height > 1080 { // the platforms connect again anyway: no need to convert that much
		p.Video.Width, p.Video.Height = even(1080*float64(p.Video.Width)/float64(p.Video.Height)), 1080
	}
	if p.Video.Width == 0 || p.Video.Height == 0 {
		p.Video.Width, p.Video.Height = 1280, 720
	}
	if p.Video.FPS < 10 || p.Video.FPS > 61 {
		p.Video.FPS = 25
	}
	p.vertical = o.vertical
	if o.Kbps > 0 {
		p.Kbps = o.Kbps
	} else {
		p.Kbps = kbpsFor(p.Video.Height, p.Video.FPS)
	}
}

// alike says whether an open connection can go on when the video changes from one plan to the other.
func (p Plan) alike(o Plan) bool {
	return !p.Copy && !o.Copy && p.gpu == o.gpu && p.Kbps == o.Kbps && p.Video == o.Video
}

// ratio writes a frame rate as FFmpeg needs it: 29.97 is really 30000/1001.
func ratio(fps float64) string {
	if up := math.Ceil(fps); up-fps > 0.001 && math.Abs(up*1000/1001-fps) < 0.01 {
		return fmt.Sprintf("%d/1001", int(up)*1000)
	}
	return strconv.FormatFloat(fps, 'f', -1, 64)
}

// Every picture goes out with the same colours, whatever the source says of its own.
const (
	bt709   = ":out_color_matrix=bt709:out_range=tv"
	colours = "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709"
)

// filter is the chain of the picture. Broadcast channels often have pixels that are not square; platforms show them as
// if they were, so the picture is made square. It always fills the same frame, with bars when its shape is another.
func (p Plan) filter() string {
	pre := "[0:v:0]"
	if p.deint {
		pre += "yadif=deint=interlaced,"
	}
	pre += "fps=" + ratio(p.Video.FPS) + ","
	w, h := p.Video.Width, p.Video.Height
	if !p.vertical {
		return fmt.Sprintf("%sscale=w='if(gt(dar,%d/%d),%d,trunc(%d*dar/2)*2)':h='if(gt(dar,%d/%d),trunc(%d/dar/2)*2,%d)'"+bt709+",setsar=1,"+
			"pad=%d:%d:(ow-iw)/2:(oh-ih)/2,format=yuv420p,"+colours+"[v]", pre, w, h, w, h, w, h, w, h, w, h)
	}
	// The background is blurred small and then enlarged: it looks the same and costs far less.
	return fmt.Sprintf("%sscale=w='trunc(ih*dar/2)*2':h=ih"+bt709+",setsar=1,split[a][b];"+
		"[a]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,boxblur=8:2,eq=brightness=-0.12,scale=%d:%d,setsar=1[bg];"+
		"[b]scale=w=%d:h=%d:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1[fg];[bg][fg]overlay=(W-w)/2:(H-h)/2,format=yuv420p,"+colours+"[v]",
		pre, w/8*2, h/8*2, w/8*2, h/8*2, w, h, w, h)
}

// unevenArgs keep the picture going out when the sound stops coming, or the other way round: FFmpeg would hold back up
// to 10 s of one while it waits for the other, more than what platforms put up with. It cannot be much less than this:
// the picture comes out of the encoder a couple of seconds after its sound.
var unevenArgs = []string{"-max_interleave_delta", "4000000"}

// args is FFmpeg's command line: the source's MPEG-TS on stdin, what every destination gets on stdout.
// from is the time its video begins at.
func (p Plan) args(from float64) []string {
	a := []string{"-hide_banner", "-loglevel", "warning", "-nostats",
		"-fflags", "+genpts+discardcorrupt", "-analyzeduration", "5000000", "-probesize", "8000000", "-f", "mpegts", "-i", "pipe:0"}
	audio := fmt.Sprintf("0:a:%d", p.track)
	if p.Silent {
		a = append(a, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		audio = "1:a:0"
	}
	if p.Copy {
		a = append(a, "-map", "0:v:0", "-map", audio, "-c:v", "copy")
	} else {
		gop := strconv.Itoa(int(math.Round(p.Video.FPS * 2))) // platforms ask for a keyframe every 2 seconds
		k := strconv.Itoa(p.Kbps) + "k"
		a = append(a, "-filter_complex", p.filter(), "-map", "[v]", "-map", audio)
		if p.gpu {
			a = append(a, "-c:v", "h264_nvenc", "-preset", "p4", "-rc", "cbr", "-no-scenecut", "1")
		} else {
			a = append(a, "-c:v", "libx264", "-preset", "veryfast", "-keyint_min", gop, "-sc_threshold", "0")
		}
		a = append(a, "-profile:v", "high", "-b:v", k, "-maxrate", k, "-bufsize", strconv.Itoa(p.Kbps*2)+"k", "-g", gop, "-bf", "2")
	}
	switch {
	case p.AudioCopy:
		a = append(a, "-c:a", "copy")
	default:
		a = append(a, "-c:a", "aac", "-b:a", strconv.Itoa(audioKbps)+"k", "-ar", "48000", "-ac", "2")
		if !p.Silent {
			a = append(a, "-af", "aresample=async=1000")
		}
	}
	if p.Silent {
		a = append(a, "-shortest")
	}
	return append(append(a, unevenArgs...), "-max_muxing_queue_size", "2048", "-output_ts_offset", strconv.FormatFloat(from, 'f', 3, 64), "-flush_packets", "1", "-muxdelay", "0", "-muxpreload", "0", "-f", "mpegts", "pipe:1")
}

// pushArgs sends what the encoder made to one destination, without touching it, and tells how it goes on stdout. It
// starts with a keyframe (see fan.subscribe), so there is little to look at: an old FFmpeg uses all the time it is given.
func pushArgs(d Destination) []string {
	a := []string{"-hide_banner", "-loglevel", "warning", "-nostats", "-progress", "pipe:1",
		"-fflags", "+genpts", "-analyzeduration", "1500000", "-probesize", "8000000", "-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0", "-map", "0:a:0?", "-c", "copy"}
	a = append(a, unevenArgs...)
	if d.rtmp() {
		return append(a, "-f", "flv", "-flvflags", "no_duration_filesize", d.address())
	}
	return append(a, "-f", "mpegts", d.address())
}
