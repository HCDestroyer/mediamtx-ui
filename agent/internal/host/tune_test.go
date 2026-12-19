package host

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func value(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestTuneAppliesRemembersAndReapplies(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	put(t, root, "sys/devices/system/cpu/cpu0/cpufreq/scaling_governor", "powersave\n")
	put(t, root, "sys/devices/system/cpu/cpu1/cpufreq/scaling_governor", "powersave\n")
	n, err := Tune(root, data, "cpu-governor")
	if err != nil || n != 2 {
		t.Fatalf("changed %d, %v", n, err)
	}
	if value(t, root, "sys/devices/system/cpu/cpu1/cpufreq/scaling_governor") != "performance" {
		t.Fatal("governor not set")
	}
	// A reboot puts the default back; the agent applies the choice again at start.
	put(t, root, "sys/devices/system/cpu/cpu0/cpufreq/scaling_governor", "powersave\n")
	if errs := Reapply(root, data); len(errs) != 0 {
		t.Fatal(errs)
	}
	if value(t, root, "sys/devices/system/cpu/cpu0/cpufreq/scaling_governor") != "performance" {
		t.Fatal("not reapplied")
	}
}

func TestTuneOnlyRaisesBuffers(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	put(t, root, "proc/sys/net/core/wmem_max", "212992\n")
	put(t, root, "proc/sys/net/core/wmem_default", "33554432\n") // already larger: left alone
	if _, err := Tune(root, data, "net-send-drops"); err != nil {
		t.Fatal(err)
	}
	if value(t, root, "proc/sys/net/core/wmem_max") != "16777216" || value(t, root, "proc/sys/net/core/wmem_default") != "33554432" {
		t.Fatal("buffers must only be raised")
	}
}

func TestTuneRefusesWhatItDoesNotKnowOrCannotFind(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	if _, err := Tune(root, data, "gpu-none"); err == nil {
		t.Fatal("no automatic fix for that")
	}
	if _, err := Tune(root, data, "cpu-governor"); err == nil {
		t.Fatal("a system without the setting must say so")
	}
	if len(loadTuned(data)) != 0 {
		t.Fatal("a failed fix must not be remembered")
	}
}

func TestNetBacklogSpreadsSingleQueueCards(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	put(t, root, "proc/sys/net/core/netdev_max_backlog", "1000\n")
	put(t, root, "proc/sys/net/core/netdev_budget", "300\n")
	put(t, root, "proc/sys/net/core/rps_sock_flow_entries", "0\n")
	put(t, root, "sys/class/net/eno1/device/vendor", "0x8086\n")
	put(t, root, "sys/class/net/eno1/queues/rx-0/rps_cpus", "00\n")
	put(t, root, "sys/class/net/eno1/queues/rx-0/rps_flow_cnt", "0\n")
	put(t, root, "sys/class/net/multi/device/vendor", "0x8086\n") // several queues: the card spreads by itself
	put(t, root, "sys/class/net/multi/queues/rx-0/rps_cpus", "00\n")
	put(t, root, "sys/class/net/multi/queues/rx-1/rps_cpus", "00\n")
	if _, err := Tune(root, data, "net-backlog"); err != nil {
		t.Fatal(err)
	}
	if value(t, root, "proc/sys/net/core/netdev_max_backlog") != "10000" {
		t.Fatal("backlog")
	}
	if v := value(t, root, "sys/class/net/eno1/queues/rx-0/rps_cpus"); v == "00" {
		t.Fatal("RPS not enabled on the single-queue card")
	}
	if value(t, root, "sys/class/net/multi/queues/rx-0/rps_cpus") != "00" {
		t.Fatal("a multi-queue card must be left alone")
	}
}

func TestSmallBacklogIsAHint(t *testing.T) {
	v := healthy()
	v.Tuning.Backlog = 1000
	if ids(Advise(v, allTools, nil))["net-backlog"] != "info" {
		t.Fatal("backlog 1000 must be suggested")
	}
}

func TestReadOnlySettingsAreNotOfferedAndSaySo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes read-only files")
	}
	root, data := t.TempDir(), t.TempDir()
	put(t, root, "proc/sys/net/core/rmem_max", "4194304\n")
	put(t, root, "proc/sys/net/core/rmem_default", "212992\n")
	put(t, root, "proc/sys/net/core/wmem_max", "212992\n")
	put(t, root, "proc/sys/net/core/wmem_default", "212992\n")
	// As in a container: net.core.rmem_* belong to the host.
	for _, f := range []string{"rmem_max", "rmem_default"} {
		if err := os.Chmod(filepath.Join(root, "proc/sys/net/core", f), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join(TunableOn(root), ",")
	if got != "net-send-drops" {
		t.Fatalf("offered %q", got)
	}
	if _, err := Tune(root, data, "net-rmem-low"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("want ErrReadOnly, got %v", err)
	}
}
