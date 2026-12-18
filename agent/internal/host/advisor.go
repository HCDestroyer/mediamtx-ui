package host

import "strings"

// Finding is one observation with a stable id; the panel owns the wording (why it matters and what to do),
// so the agent only says what it saw and with which numbers.
type Finding struct {
	ID     string         `json:"id"`
	Level  string         `json:"level"` // ok, info, warn
	Params map[string]any `json:"params,omitempty"`
}

const (
	minRmem        = 8 << 20 // 8 MiB: enough for several HD multicast streams
	minBacklog     = 5000    // the default 1000 overflows when one core takes hundreds of Mbps
	lowMemoryRatio = 0.10
)

func has(list []string, names ...string) bool {
	for _, l := range list {
		for _, n := range names {
			if l == n {
				return true
			}
		}
	}
	return false
}

// Advise turns a view into recommendations. It is a pure function so every rule is testable.
func Advise(v View, tools []ToolPresence, encoders []string) []Finding {
	found := map[string]bool{}
	for _, t := range tools {
		found[t.ID] = t.Found
	}
	var out []Finding
	add := func(id, level string, params map[string]any) {
		out = append(out, Finding{ID: id, Level: level, Params: params})
	}

	if !found["ffmpeg"] {
		add("ffmpeg-missing", "warn", nil)
	}
	if v.Memory.TotalKB > 0 && float64(v.Memory.AvailableKB)/float64(v.Memory.TotalKB) < lowMemoryRatio {
		add("mem-low", "warn", map[string]any{"availableMB": v.Memory.AvailableKB / 1024, "totalMB": v.Memory.TotalKB / 1024})
	}

	if v.CPUUsage >= 85 {
		add("cpu-high", "warn", map[string]any{"usage": int(v.CPUUsage)})
	}
	if v.CPU.Cores > 0 && v.Load[0] > 1.5*float64(v.CPU.Cores) {
		add("load-high", "warn", map[string]any{"load": v.Load[0], "cores": v.CPU.Cores})
	}
	for _, d := range v.Disks {
		if d.TotalMB == 0 {
			continue
		}
		if d.FreeMB < 2048 || float64(d.FreeMB)/float64(d.TotalMB) < 0.08 {
			add("disk-low", "warn", map[string]any{"path": d.Path, "freeMB": d.FreeMB, "totalMB": d.TotalMB})
		}
	}

	// Network.
	physicalUp := 0
	for _, r := range v.Rates {
		if r.Virtual || !r.Up {
			continue
		}
		physicalUp++
		netLoss(r, add)
		if r.SpeedMbps > 0 {
			use := float64(max(r.RxBps, r.TxBps)) / (float64(r.SpeedMbps) * 1e6) // rates are already bits per second
			if use >= 0.8 {
				add("net-saturated", "warn", map[string]any{"interface": r.Name, "percent": int(use * 100), "speedMbps": r.SpeedMbps})
			}
		}
		if r.SpeedMbps > 0 && r.SpeedMbps < 1000 {
			add("nic-slow", "info", map[string]any{"interface": r.Name, "speedMbps": r.SpeedMbps})
		}
	}
	switch {
	case v.RecentUDPDrops > 0:
		add("net-rmem-low", "warn", map[string]any{"drops": v.RecentUDPDrops, "rmemMax": v.Tuning.RmemMax})
	case v.Tuning.RmemMax > 0 && v.Tuning.RmemMax < minRmem:
		add("net-rmem-low", "info", map[string]any{"rmemMax": v.Tuning.RmemMax})
	}
	if v.Tuning.Backlog > 0 && v.Tuning.Backlog < minBacklog {
		add("net-backlog", "info", map[string]any{"backlog": v.Tuning.Backlog})
	}
	if v.RecentUDPSendDrops > 0 {
		add("net-send-drops", "warn", map[string]any{"drops": v.RecentUDPSendDrops})
	}
	if v.Tuning.RpFilter == 1 && physicalUp >= 2 {
		add("net-rpfilter", "info", map[string]any{"interfaces": physicalUp})
	}
	if n := uncoveredExits(v); n > 0 {
		add("net-multi-exit", "info", map[string]any{"exits": exitIfaces(v), "uncovered": n})
	}
	if v.Tuning.Governor != "" && v.Tuning.Governor != "performance" {
		add("cpu-governor", "info", map[string]any{"governor": v.Tuning.Governor})
	}

	// GPUs and hardware encoding.
	if len(v.GPUs) == 0 {
		add("gpu-none", "info", nil)
	}
	for _, g := range v.GPUs {
		var want []string
		switch g.Vendor {
		case "nvidia":
			want = []string{"h264_nvenc"}
		case "intel":
			want = []string{"h264_qsv", "h264_vaapi"}
		case "amd":
			want = []string{"h264_vaapi", "h264_amf"}
		default:
			continue
		}
		if has(encoders, want...) {
			add("gpu-ready", "ok", map[string]any{"vendor": g.Vendor, "encoder": firstOf(encoders, want)})
		} else {
			add("gpu-encoder-missing", "warn", map[string]any{"vendor": g.Vendor, "needs": want[0]})
		}
	}

	// DVB.
	for _, c := range v.PCICards {
		if c.Driver == "" && len(v.DVB) == 0 {
			add("dvb-driver-missing", "warn", map[string]any{"vendor": c.Vendor, "device": c.Device})
		}
	}
	if len(v.DVB) > 0 {
		// Nodo reads the cards itself through the Linux DVB API: no TSDuck or dvblast needed.
		add("dvb-ready", "ok", map[string]any{"adapters": len(v.DVB)})
	}
	return out
}

// netLoss reports the errors of one interface by their likely cause, so the panel can say what to check:
//   - net-errors-crc (warn): CRC or frame errors, frames that arrived damaged: cable, connector, switch port, duplex.
//   - net-errors-queue (warn): FIFO or missed, the card's receive queue overflowed: short rings or a busy CPU.
//   - net-errors (warn): anything else, transmit errors or receive errors the driver does not break down.
//   - net-drops-benign (info): only plain drops, frames nobody wanted (multicast or broadcast without a
//     subscriber). They do not touch the video, so they never raise a warning.
func netLoss(r InterfaceRate, add func(id, level string, params map[string]any)) {
	cable := r.RecentCRC + r.RecentFrame
	queue := r.RecentFIFO + r.RecentMissed
	if cable > 0 {
		add("net-errors-crc", "warn", map[string]any{"interface": r.Name, "count": cable, "crc": r.RecentCRC, "frame": r.RecentFrame})
	}
	if queue > 0 {
		add("net-errors-queue", "warn", map[string]any{"interface": r.Name, "count": queue, "fifo": r.RecentFIFO, "missed": r.RecentMissed})
	}
	if other := sub(r.RecentErrors, cable+queue); other > 0 {
		add("net-errors", "warn", map[string]any{"interface": r.Name, "count": other, "tx": r.RecentTx})
	}
	if r.RecentErrors == 0 && r.RecentDrops > 0 {
		add("net-drops-benign", "info", map[string]any{"interface": r.Name, "count": r.RecentDrops})
	}
}

func firstOf(have, want []string) string {
	for _, w := range want {
		if has(have, w) {
			return w
		}
	}
	return ""
}

func exitIfaces(v View) int {
	seen := map[string]bool{}
	for _, d := range v.Exits.Defaults {
		seen[d.Iface] = true
	}
	return len(seen)
}

// uncoveredExits counts the interfaces with a default route of their own whose addresses no source rule covers, when
// there are two or more such interfaces: replies to a request that came in through one of them leave by the main route.
func uncoveredExits(v View) int {
	if exitIfaces(v) < 2 || !v.Exits.RulesKnown {
		return 0
	}
	covered := map[string]bool{}
	for _, r := range v.Exits.Rules {
		covered[strings.SplitN(r.From, "/", 2)[0]] = true
	}
	n := 0
	seen := map[string]bool{}
	for _, d := range v.Exits.Defaults {
		if seen[d.Iface] {
			continue
		}
		seen[d.Iface] = true
		for _, i := range v.Interfaces {
			if i.Name != d.Iface {
				continue
			}
			for _, a := range i.Addrs {
				ip := strings.SplitN(a, "/", 2)[0]
				if strings.Contains(ip, ".") && !covered[ip] {
					n++
					break
				}
			}
		}
	}
	return n
}
