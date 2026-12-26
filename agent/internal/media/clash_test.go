package media

import (
	"testing"

	"nodo/agent/internal/addr"
)

func TestWhichInputsCannotBeOpenAtOnce(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"udp://239.1.1.1:1234", "udp://239.1.1.2:1234", false},
		{"udp://eth0@239.1.1.1:1234", "udp://eth1@239.1.1.1:1234", false},
		{"udp://239.1.1.1:1234", "udp://@:1234", true},
		{"udp://127.0.0.1:1234", "rtp://127.0.0.1:1234#pnr=2", true},
		{"udp://127.0.0.1:1234", "udp://10.0.0.1:1234", false},
		{"udp://@:1234", "udp://@:1235", false},
		{"srt://:9000", "srtla://:9000", true},
		{"srt://10.0.0.1:9000?mode=listener", "udp://@:9000", true},
		{"srt://tv.example:9000?streamid=a", "srt://tv.example:9000?streamid=b", false},
		{"rtmp://:1945/live/keykey1", "rtmp://:1945/live/keykey2", false},
		{"rtmp://:1945/live/keykey1", "rtmp://:1945/live/keykey1#pnr=1", true},
		{"rtmp://tv.example/live/keykey1", "rtmp://tv.example/live/keykey1", false},
		{"http://tv.example:8080/a", "http://tv.example:8080/b", false},
		{"dvb://a", "dvb://a#pnr=2", false},
	} {
		a, err := addr.Parse(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := addr.Parse(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if Clash(a, b) != tc.want || Clash(b, a) != tc.want {
			t.Errorf("%s and %s: want %v", tc.a, tc.b, tc.want)
		}
	}
}
