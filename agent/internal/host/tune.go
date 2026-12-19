package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	// Queues of the network cards: a larger kernel backlog, RPS on cards with one receive queue (the protocol work
	// of all the card's traffic otherwise lands on the single core of its interrupt) and the receive ring at its
	// maximum (see nicQueues).
	"net-backlog": {
		{glob: "proc/sys/net/core/netdev_max_backlog", value: "10000", atLeast: true},
		{glob: "proc/sys/net/core/netdev_budget", value: "600", atLeast: true},
		{glob: "proc/sys/net/core/rps_sock_flow_entries", value: "4096", atLeast: true},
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

// TunableOn lists, sorted, the fixes this system lets the agent apply: every setting of the fix exists and can be
// opened for writing. A container (LXC) has most of net.core read-only, an agent without root has all of it: there the
// panel shows how to do it by hand instead of a button that can only fail.
func TunableOn(root string) []string {
	ids := []string{}
	for _, id := range TunableIDs() {
		if writable(root, tunings[id]) {
			ids = append(ids, id)
		}
	}
	return ids
}

func writable(root string, list []setting) bool {
	found := 0
	for _, s := range list {
		paths, _ := filepath.Glob(filepath.Join(root, s.glob))
		for _, p := range paths {
			f, err := os.OpenFile(p, os.O_WRONLY, 0) // opening writes nothing
			if err != nil {
				return false
			}
			f.Close()
			found++
		}
	}
	return found > 0
}

// ErrReadOnly marks a setting the kernel does not let this system change.
var ErrReadOnly = errors.New("the kernel does not let this system change it: in a container (LXC) it is set on the host")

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
	if id == "net-backlog" {
		n += nicQueues(root)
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
			if id == "net-backlog" {
				nicQueues(root)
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
				if errors.Is(err, fs.ErrPermission) || errors.Is(err, os.ErrNotExist) || isReadOnlyFS(err) {
					return changed, fmt.Errorf("%s: %w", strings.TrimPrefix(p, root), ErrReadOnly)
				}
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

// nicQueues spreads the receive work of every physical card that has a single receive queue over all cores (RPS) and
// raises each card's receive and send rings to their maximum with ethtool, when it is installed. It reports how many
// changes it made. Raising a ring resets the card for a few seconds on some drivers, so it is done only when the ring
// is below its maximum, which after the first time is never.
func nicQueues(root string) int {
	changed := 0
	all := fmt.Sprintf("%x", (uint64(1)<<min(runtime.NumCPU(), 63))-1)
	cards, _ := filepath.Glob(filepath.Join(root, "sys/class/net/*/device"))
	for _, dev := range cards {
		dir := filepath.Dir(dev)
		name := filepath.Base(dir)
		queues, _ := filepath.Glob(filepath.Join(dir, "queues/rx-*"))
		if len(queues) == 1 {
			p := filepath.Join(queues[0], "rps_cpus")
			if b, err := os.ReadFile(p); err == nil && strings.Trim(strings.TrimSpace(string(b)), "0,") == "" {
				if os.WriteFile(p, []byte(all+"\n"), 0o644) == nil {
					changed++
				}
				_ = os.WriteFile(filepath.Join(queues[0], "rps_flow_cnt"), []byte("2048\n"), 0o644)
			}
		}
		if root == "/" {
			changed += raiseRing(name)
		}
	}
	return changed
}

// raiseRing sets the card's rings to the maximum ethtool reports, if they are below it.
func raiseRing(name string) int {
	out, err := exec.Command("ethtool", "-g", name).Output()
	if err != nil {
		return 0
	}
	var max, cur [2]int // rx, tx
	section := -1
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "Pre-set maximums"):
			section = 0
		case strings.HasPrefix(line, "Current hardware settings"):
			section = 1
		}
		f := strings.Fields(line)
		if len(f) != 2 || section < 0 {
			continue
		}
		var n int
		if _, err := fmt.Sscan(f[1], &n); err != nil {
			continue
		}
		target := &max
		if section == 1 {
			target = &cur
		}
		switch f[0] {
		case "RX:":
			target[0] = n
		case "TX:":
			target[1] = n
		}
	}
	if max[0] == 0 || (cur[0] >= max[0] && cur[1] >= max[1]) {
		return 0
	}
	if exec.Command("ethtool", "-G", name, "rx", fmt.Sprint(max[0]), "tx", fmt.Sprint(max[1])).Run() != nil {
		return 0
	}
	return 1
}
