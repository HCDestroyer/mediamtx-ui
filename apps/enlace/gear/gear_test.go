package gear

import (
	"fmt"
	"testing"
)

func say(p Plan) string {
	return fmt.Sprintf("%dx%d@%g %d %s/%s %s", p.Width, p.Height, p.Rate.Per(), p.Video, p.Encoder.ID, p.Preset, p.By)
}

func TestFromTheSmallestComputerToTheBiggest(t *testing.T) {
	card := func(m, n string) []GPU { return []GPU{{Name: n, Maker: m}} }
	mini := Gear{CPU: "Intel Celeron N4020", Threads: 2}
	old := Gear{CPU: "Intel Core i5-3470", Threads: 4, GPUs: card(Intel, "Intel HD Graphics")}
	desk := Gear{CPU: "Intel Core i7-8700K", Threads: 12, GPUs: card(NVIDIA, "NVIDIA GeForce GTX 1650")}
	top := Gear{CPU: "AMD Ryzen 9 9950X", Threads: 32, GPUs: card(NVIDIA, "NVIDIA GeForce RTX 5090")}
	amd := Gear{CPU: "AMD Ryzen 7 7840U", Threads: 16, GPUs: card(AMD, "AMD Radeon 780M")}
	pal := Rate{25, 1}
	for _, c := range []struct {
		name string
		g    Gear
		hevc bool
		n    Need
		want string
	}{
		{"mini, good links", mini, false, Need{Mbps: 50}, "640x360@30 800 x264/superfast computer"},
		{"mini, mobile data", mini, false, Need{Mbps: 1}, "640x360@30 550 x264/superfast computer"},
		{"old office computer", old, false, Need{Mbps: 20}, "1920x1080@30 6000 qsv/balanced computer"},
		{"desk, not measured", desk, false, Need{}, "1920x1080@30 5550 nvenc/p5 links"},
		{"desk, fibre", desk, false, Need{Mbps: 100}, "1920x1080@60 8000 nvenc/p5 "},
		{"desk, sports by mobile data", desk, false, Need{Want: WantMotion, Mbps: 6}, "1280x720@60 3800 nvenc/p5 links"},
		{"desk, 25 pictures", desk, false, Need{Mbps: 9, Rate: pal}, "1920x1080@25 5800 nvenc/p5 links"},
		{"desk, all it gives", desk, false, Need{Want: WantMost, Mbps: 100, Width: 3840, Height: 2160}, "3840x2160@30 30000 nvenc/p4 computer"},
		{"top, all it gives", top, false, Need{Want: WantMost, Mbps: 100, Width: 3840, Height: 2160}, "3840x2160@60 45000 nvenc/p4 "},
		{"top, H.265 and few links", top, true, Need{Mbps: 4}, "1920x1080@30 2500 nvenc_hevc/p6 links"},
		{"top, canvas of 720", top, false, Need{Want: WantMost, Mbps: 100, Width: 1280, Height: 720}, "1280x720@60 6000 nvenc/p6 canvas"},
		{"portrait", amd, false, Need{Mbps: 100, Width: 1080, Height: 1920}, "1080x1920@60 8000 amd/quality "},
		{"wide", amd, false, Need{Mbps: 5, Width: 2560, Height: 1080}, "1706x720@30 3150 amd/quality links"},
		{"saves", top, false, Need{Want: WantSave, Mbps: 100}, "1280x720@30 2000 nvenc/p6 "},
		{"nothing left", desk, false, Need{Mbps: 0.2}, "640x360@30 300 nvenc/p5 links"},
	} {
		if got := say(Make(c.g.Encoders(c.hevc)[0], c.n)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// Whatever the computer, the links and the wish, the plan is a possible one and never goes over them.
func TestNoPlanIsOverWhatThereIs(t *testing.T) {
	names := map[string][]string{NVIDIA: {"GeForce GT 710", "GeForce GTX 750", "GeForce GTX 1060", "GeForce RTX 4070"}, AMD: {"Radeon", "Radeon RX 580", "Radeon RX 7800"}, Intel: {"HD Graphics", "UHD Graphics 630", "Iris Xe", "Arc A750"}}
	gs := []Gear{}
	for _, th := range []int{1, 2, 4, 8, 12, 16, 32, 64} {
		gs = append(gs, Gear{Threads: th})
		for m, list := range names {
			for _, n := range list {
				gs = append(gs, Gear{Threads: th, GPUs: []GPU{{Name: n, Maker: m}}})
			}
		}
	}
	for _, g := range gs {
		for _, hevc := range []bool{false, true} {
			es := g.Encoders(hevc)
			if es[len(es)-1].ID != encX264 {
				t.Fatal("the processor is not the last one")
			}
			for _, e := range es {
				for _, w := range Wants {
					for _, mbps := range []float64{0, 0.3, 1, 2, 3, 5, 8, 12, 25, 60, 200} {
						for _, c := range [][2]int{{0, 0}, {640, 480}, {1280, 720}, {1920, 1080}, {1080, 1920}, {3840, 2160}} {
							p := Make(e, Need{Want: w, Mbps: mbps, Width: c[0], Height: c[1]})
							if p.Width < 2 || p.Width%2+p.Height%2 != 0 || p.Rate.Per() < 25 || p.Preset == "" || p.Video < leastVideo {
								t.Fatalf("%+v %v %v %v: %+v", e, w, mbps, c, p)
							}
							if mbps >= 1 && float64(p.Video+p.Audio) > mbps*1000*0.75 {
								t.Fatalf("more than the links give: %v Mbit/s, %+v", mbps, p)
							}
							if c[0] > 0 && (p.Width > c[0] || p.Height > c[1]) {
								t.Fatalf("over the canvas %v: %+v", c, p)
							}
						}
					}
				}
			}
		}
	}
}

func TestReadsThisComputer(t *testing.T) {
	g := Read()
	t.Logf("%+v", g)
	if g.Threads < 1 {
		t.Fail()
	}
	if got := tidy("Intel(R) Core(TM) i7-8700K CPU @ 3.70GHz"); got != "Intel Core i7-8700K" {
		t.Error(got)
	}
}
