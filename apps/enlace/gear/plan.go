package gear

import (
	"cmp"
	"slices"
)

// What the user prefers when not everything fits.
const (
	WantAuto   = ""       // a good balance, up to 1080p as the platforms take
	WantMotion = "motion" // sports: 50 or 60 pictures a second before size
	WantMost   = "most"   // all the computer and the links give, up to 4K
	WantSave   = "save"   // little data and little work
)

// Wants are all of them.
var Wants = []string{WantAuto, WantMotion, WantMost, WantSave}

// Encoders, with the names OBS gives them in its simple output mode.
const (
	encNVENC     = "nvenc"
	encNVENCHEVC = "nvenc_hevc"
	encAMD       = "amd"
	encAMDHEVC   = "amd_hevc"
	encQSV       = "qsv"
	encX264      = "x264"
)

// Encoder is a way to compress the picture.
type Encoder struct {
	ID    string `json:"id"`
	Name  string `json:"name"` // the card's or the processor's
	HEVC  bool   `json:"hevc"`
	speed int    // the pixels a second it manages with ease
	fast  bool   // with strength to spare: it may take more care of the picture
}

// Hardware says whether a card does the work.
func (e Encoder) Hardware() bool { return e.ID != encX264 }

// AtMost is the encoder with no more than so many pixels a second to do, for a computer that did not manage more; 0 is no
// limit.
func (e Encoder) AtMost(pixels int) Encoder {
	if pixels > 0 {
		e.speed, e.fast = min(e.speed, pixels), false
	}
	return e
}

const (
	px360p30  = 640 * 360 * 30
	px480p30  = 854 * 480 * 30
	px720p30  = 1280 * 720 * 30
	px1080p30 = 1920 * 1080 * 30
	px1080p60 = 2 * px1080p30
	px1440p60 = 2560 * 1440 * 60
	px4k30    = 3840 * 2160 * 30
	px4k60    = 2 * px4k30
)

// Encoders are the ways this computer probably has, the best first; OBS tells later which ones work. The processor is
// always there, as the last one.
func (g Gear) Encoders(hevc bool) []Encoder {
	var out []Encoder
	add := func(c GPU, id, idHEVC string, speed int, fast bool) {
		if hevc && idHEVC != "" {
			out = append(out, Encoder{ID: idHEVC, Name: c.Name, HEVC: true, speed: speed, fast: fast})
		}
		out = append(out, Encoder{ID: id, Name: c.Name, speed: speed, fast: fast})
	}
	cards := slices.Clone(g.GPUs)
	order := map[string]int{NVIDIA: 0, AMD: 1, Intel: 2}
	slices.SortStableFunc(cards, func(a, b GPU) int { return cmp.Compare(order[a.Maker], order[b.Maker]) })
	for _, c := range cards {
		switch c.Maker {
		case NVIDIA:
			switch {
			case has(c.Name, "rtx"):
				add(c, encNVENC, encNVENCHEVC, px4k60, true)
			case has(c.Name, "gtx 16", "gtx 10", "gtx 9", "titan", "quadro p", "tesla"):
				add(c, encNVENC, encNVENCHEVC, px4k30, false)
			default: // old or small ones; many have no encoder, and OBS says so
				add(c, encNVENC, "", px1080p30, false)
			}
		case AMD:
			switch {
			case has(c.Name, " rx 6", " rx 7", " rx 9", "780m", "880m", "890m"):
				add(c, encAMD, encAMDHEVC, px4k60, true)
			case has(c.Name, " rx ", "vega 56", "vega 64", "680m", "vii"):
				add(c, encAMD, encAMDHEVC, px1440p60, false)
			default:
				add(c, encAMD, "", px1080p30, false)
			}
		case Intel:
			switch {
			case has(c.Name, "arc"):
				add(c, encQSV, "", px4k60, true)
			case has(c.Name, "iris"):
				add(c, encQSV, "", px1440p60, false)
			case has(c.Name, "uhd"):
				add(c, encQSV, "", px1080p60, false)
			default:
				add(c, encQSV, "", px1080p30, false)
			}
		}
	}
	cpu := Encoder{ID: encX264, Name: g.CPU}
	switch n := g.strength(); {
	case n <= 1:
		cpu.speed = px360p30
	case n <= 3:
		cpu.speed = px480p30
	case n <= 5:
		cpu.speed = px720p30
	case n <= 10:
		cpu.speed = px1080p30
	case n <= 20:
		cpu.speed = px1080p60
	default:
		cpu.speed = px1440p60
	}
	return append(out, cpu)
}

// step is a size and rate with the kbit/s it needs in H.264: with less than least it looks worse than the next one, and
// more than good hardly shows.
type step struct {
	height int
	quick  bool // 50 or 60 pictures a second
	least  int
	good   int
}

var steps = map[string][]step{
	WantAuto:   {{1080, true, 6500, 8000}, {1080, false, 3500, 6000}, {720, false, 1800, 3500}, {540, false, 1100, 1800}, {480, false, 750, 1200}, {360, false, 0, 800}},
	WantMotion: {{1080, true, 5000, 9000}, {720, true, 2800, 5000}, {540, true, 1700, 2800}, {480, false, 750, 1700}, {360, false, 0, 800}},
	WantMost: {{2160, true, 28000, 45000}, {2160, false, 17000, 30000}, {1440, true, 12000, 20000}, {1440, false, 8500, 14000}, {1080, true, 5500, 12000},
		{1080, false, 3500, 8000}, {720, true, 3300, 6000}, {720, false, 1800, 4000}, {540, false, 1100, 2000}, {480, false, 750, 1200}, {360, false, 0, 800}},
	WantSave: {{720, false, 1300, 2000}, {540, false, 900, 1300}, {480, false, 600, 900}, {360, false, 0, 600}},
}

// Rate is a number of pictures a second.
type Rate struct {
	Num int `json:"num"`
	Den int `json:"den"`
}

// Per is the rate as people say it.
func (r Rate) Per() float64 {
	if r.Den == 0 {
		return 0
	}
	return float64(r.Num) / float64(r.Den)
}

// family is the slow and the quick rate of the cameras in use: 25 and 50 in some countries, 30 and 60 in others.
func (r Rate) family() (slow, quick Rate) {
	switch p := r.Per(); {
	case p > 24.5 && p < 25.5 || p > 49.5 && p < 50.5:
		return Rate{25, 1}, Rate{50, 1}
	case r.Den == 1001:
		return Rate{30000, 1001}, Rate{60000, 1001}
	}
	return Rate{30, 1}, Rate{60, 1}
}

// Need is what a plan is made from.
type Need struct {
	Want string
	// Mbps is what the links give together, 0 when nobody measured it.
	Mbps float64
	// Width and Height are those of the canvas; 0 when unknown.
	Width, Height int
	Rate          Rate // the one in use
}

// Plan is a stream this computer and its links manage.
type Plan struct {
	Encoder Encoder `json:"encoder"`
	Preset  string  `json:"preset"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Rate    Rate    `json:"rate"`
	Video   int     `json:"video"` // kbit/s
	Audio   int     `json:"audio"`
	// By says what keeps it from being better: "links", "computer", "canvas" or nothing.
	By string `json:"by,omitempty"`
}

// Pixels is how many it makes a second.
func (p Plan) Pixels() int { return int(float64(p.Width*p.Height) * p.Rate.Per()) }

const (
	useOfLinks = 0.7  // of what the links gave: the rest is for what is sent again and for the bad moments
	useOfHEVC  = 0.65 // what it needs for the picture H.264 gives
	unknown    = 6000 // kbit/s to count on when the links were not measured
	leastVideo = 300
)

// Make chooses the best stream an encoder and the links manage.
func Make(e Encoder, n Need) Plan {
	list := steps[n.Want]
	if list == nil {
		list = steps[WantAuto]
	}
	w, h := n.Width, n.Height
	if w <= 0 || h <= 0 {
		w, h = 1920, 1080
	}
	short := min(w, h) // a portrait canvas counts by its narrow side
	room := float64(unknown)
	if n.Mbps > 0 {
		room = n.Mbps * 1000 * useOfLinks
	}
	audio := 160
	if room < 2500 {
		audio = 96
	}
	room = max(leastVideo, (room-float64(audio))/1.05) // and the wrapping
	slow, quick := n.Rate.family()
	p := Plan{Encoder: e, Audio: audio}
	for i, s := range list {
		rate := slow
		if s.quick {
			rate = quick
		}
		need := 1.0
		if e.HEVC {
			need = useOfHEVC
		}
		width, height := scale(w, h, min(s.height, short))
		by := ""
		last := i == len(list)-1
		switch {
		case s.height > short && !last && list[i+1].height >= short:
			by = "canvas" // the next one has the canvas's own size, or is still over it
		case float64(width*height)*rate.Per() > float64(e.speed)*1.02 && !last:
			by = "computer"
		case room < float64(s.least)*need && !last:
			by = "links"
		}
		if by != "" {
			if by != "canvas" || p.By == "" {
				p.By = by
			}
			continue
		}
		p.Width, p.Height, p.Rate = width, height, rate
		p.Video = int(min(room, float64(s.good)*need)) / 50 * 50
		break
	}
	p.Preset = preset(e, float64(p.Pixels()))
	return p
}

// scale gives the size with a short side of about short, even and with the canvas's shape.
func scale(w, h, short int) (int, int) {
	even := func(a, b, c int) int { return (a*b/c + 1) / 2 * 2 }
	if w >= h {
		return even(w, short, h), short / 2 * 2
	}
	return short / 2 * 2, even(h, short, w)
}

// preset is how much care the encoder takes: the more, the better the picture and the more work.
func preset(e Encoder, pixels float64) string {
	load := pixels / float64(max(1, e.speed))
	switch e.ID {
	case encNVENC, encNVENCHEVC:
		switch {
		case e.fast && load <= 0.5:
			return "p6"
		case load <= 0.5:
			return "p5"
		case load <= 1:
			return "p4"
		}
		return "p2"
	case encAMD, encAMDHEVC, encQSV:
		switch {
		case load <= 0.5:
			return "quality"
		case load <= 1:
			return "balanced"
		}
		return "speed"
	}
	switch {
	case load <= 0.2:
		return "faster"
	case load <= 0.6:
		return "veryfast"
	case load <= 1:
		return "superfast"
	}
	return "ultrafast"
}
