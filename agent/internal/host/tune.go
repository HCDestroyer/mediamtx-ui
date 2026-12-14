package host

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Tunings the panel can apply with one click, by the id of the finding they answer. Each writes kernel settings the
// agent (root) may change; the choice is remembered in the data directory and applied again when the agent starts,
// because the governor and the sysctls go back to their defaults on reboot.
var tunings = map[string][]setting{
	"cpu-governor": {{glob: "sys/devices/system/cpu/cpu*/cpufreq/scaling_governor", value: "performance"}},
	// Loose (2), not off: still drops spoofed traffic, but accepts multicast arriving on another card than the route back.
	"net-rpfilter": {
		{glob: "proc/sys/net/ipv4/conf/all/rp_filter", value: "2"},
		{glob: "proc/sys/net/ipv4/conf/default/rp_filter", value: "2"},
		{glob: "proc/sys/net/ipv4/conf/*/rp_filter", value: "2"},
	},
	"net-rmem-low": {
		{glob: "proc/sys/net/core/rmem_max", value: "26214400", atLeast: true},
		{glob: "proc/sys/net/core/rmem_default", value: "4194304", atLeast: true},
	},
	"net-send-drops": {
		{glob: "proc/sys/net/core/wmem_max", value: "16777216", atLeast: true},
		{glob: "proc/sys/net/core/wmem_default", value: "8388608", atLeast: true},
	},
}

type setting struct {
	glob    string // relative to the root
	value   string
	atLeast bool // a number that is only raised, never lowered
}

// Tunable reports whether the finding has a one-click fix.
func Tunable(id string) bool { _, ok := tunings[id]; return ok }

// TunableIDs lists the findings that have a one-click fix, sorted.
func TunableIDs() []string {
	ids := make([]string, 0, len(tunings))
	for id := range tunings {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

const tuningFile = "tuning.json"

// Tune applies the fix of a finding under root and remembers it in dataDir. It reports how many settings changed.
func Tune(root, dataDir, id string) (int, error) {
	list, ok := tunings[id]
	if !ok {
		return 0, fmt.Errorf("%q has no automatic fix", id)
	}
	n, err := apply(root, list)
	if err != nil {
		return n, err
	}
	saved := loadTuned(dataDir)
	for _, s := range saved {
		if s == id {
			return n, nil
		}
	}
	saved = append(saved, id)
	sort.Strings(saved)
	b, _ := json.Marshal(saved)
	if err := os.WriteFile(filepath.Join(dataDir, tuningFile), b, 0o600); err != nil {
		return n, fmt.Errorf("applied, but cannot remember it for the next start: %w", err)
	}
	return n, nil
}

// Reapply applies again every fix chosen before, at start. Errors are returned per id and do not stop the others.
func Reapply(root, dataDir string) map[string]error {
	errs := map[string]error{}
	for _, id := range loadTuned(dataDir) {
		if list, ok := tunings[id]; ok {
			if _, err := apply(root, list); err != nil {
				errs[id] = err
			}
		}
	}
	return errs
}

func loadTuned(dataDir string) []string {
	var ids []string
	if b, err := os.ReadFile(filepath.Join(dataDir, tuningFile)); err == nil {
		_ = json.Unmarshal(b, &ids)
	}
	return ids
}

func apply(root string, list []setting) (int, error) {
	changed, found := 0, 0
	for _, s := range list {
		paths, _ := filepath.Glob(filepath.Join(root, s.glob))
		for _, p := range paths {
			found++
			b, _ := os.ReadFile(p)
			cur := strings.TrimSpace(string(b))
			if cur == s.value {
				continue
			}
			if s.atLeast {
				var have, want int64
				if _, err := fmt.Sscan(cur, &have); err == nil {
					fmt.Sscan(s.value, &want)
					if have >= want {
						continue
					}
				}
			}
			if err := os.WriteFile(p, []byte(s.value+"\n"), 0o644); err != nil {
				return changed, fmt.Errorf("cannot write %s: %w", strings.TrimPrefix(p, root), err)
			}
			changed++
		}
	}
	if found == 0 {
		return 0, fmt.Errorf("this system does not offer that setting")
	}
	return changed, nil
}
