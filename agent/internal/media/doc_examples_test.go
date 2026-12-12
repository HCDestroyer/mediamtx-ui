package media

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"nodo/agent/internal/addr"
)

// The panel's help (src/core/addressHelp.ts) lists examples for every address type. Each one must be accepted by the
// agent as an input and/or output, so the documentation cannot drift from the code.
func TestPanelHelpExamplesAreAccepted(t *testing.T) {
	raw, err := os.ReadFile("../../../src/core/addressHelp.ts")
	if err != nil {
		t.Skipf("panel sources not available: %v", err)
	}
	blocks := regexp.MustCompile(`where: "(input|output|both)"[\s\S]*?examples: \[([^\]]*)\]`).FindAllStringSubmatch(string(raw), -1)
	if len(blocks) < 6 {
		t.Fatalf("found only %d documented address types", len(blocks))
	}
	quoted := regexp.MustCompile(`"([^"]+)"`)
	count := 0
	for _, b := range blocks {
		for _, m := range quoted.FindAllStringSubmatch(b[2], -1) {
			count++
			// Interface names in the examples are those of a real headend; the test machine only has lo.
			example := strings.NewReplacer("enp1s0@", "lo@", "enp2s0@", "lo@").Replace(m[1])
			a, err := addr.Parse(example)
			if err != nil {
				t.Errorf("%s: %v", m[1], err)
				continue
			}
			cfg := Config{MediaMTXRTSP: "rtsp://127.0.0.1:8554", DVB: nil}
			if b[1] == "input" || b[1] == "both" {
				// dvb:// needs a configured receiver; the rest must build.
				if _, err := NewInput(a, cfg); err != nil && !strings.HasPrefix(m[1], "dvb://") {
					t.Errorf("input %s: %v", m[1], err)
				}
			}
			if b[1] == "output" || b[1] == "both" {
				if _, err := NewOutput(a, cfg); err != nil {
					t.Errorf("output %s: %v", m[1], err)
				}
			}
		}
	}
	if count < 20 {
		t.Fatalf("only %d examples checked", count)
	}
}
