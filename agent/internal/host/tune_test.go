package host

import (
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
