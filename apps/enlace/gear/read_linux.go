package gear

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func machine() (cpu string, memoryMB int) {
	info, _ := os.ReadFile("/proc/cpuinfo")
	for _, line := range strings.Split(string(info), "\n") {
		k, v, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(k) {
		case "model name", "Model":
			if cpu == "" {
				cpu = strings.TrimSpace(v)
			}
		}
	}
	if cpu == "" { // the small boards say it here
		b, _ := os.ReadFile("/proc/device-tree/model")
		cpu = strings.TrimRight(string(b), "\x00\n ")
	}
	mem, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(mem), "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "MemTotal:" {
			kb, _ := strconv.Atoi(f[1])
			memoryMB = kb / 1024
		}
	}
	return cpu, memoryMB
}

// cards: the system knows the makers; the name is only in a list of its own that may not be there.
func cards() []GPU {
	var out []GPU
	found, _ := filepath.Glob("/sys/class/drm/card[0-9]*/device/vendor")
	for _, f := range found {
		if strings.Contains(filepath.Base(filepath.Dir(filepath.Dir(f))), "-") {
			continue // an output of a card, not a card
		}
		b, _ := os.ReadFile(f)
		v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(string(b)), "0x"), 16, 32)
		if err != nil {
			continue
		}
		m := maker(uint32(v))
		name := map[string]string{NVIDIA: "NVIDIA", AMD: "AMD Radeon", Intel: "Intel"}[m]
		if m == NVIDIA {
			for _, p := range glob("/proc/driver/nvidia/gpus/*/information") {
				if _, rest, ok := strings.Cut(p, "Model:"); ok {
					name, _, _ = strings.Cut(strings.TrimSpace(rest), "\n")
				}
			}
		}
		out = append(out, GPU{Name: name, Maker: m})
	}
	return out
}

func glob(pattern string) (out []string) {
	files, _ := filepath.Glob(pattern)
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			out = append(out, string(b))
		}
	}
	return out
}
