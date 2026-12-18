// Package host reads what the agent can learn about the machine it runs on, straight from /proc and
// /sys (no external tools): CPU and memory, network interfaces and UDP loss counters, GPUs, DVB cards
// and the kernel settings that matter for transport streams. Paths are relative to a root directory so
// tests can build a fake machine.
package host

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"time"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CPU describes the processor.
type CPU struct {
	Model string `json:"model"`
	Cores int    `json:"cores"`
}

// Memory in kilobytes, as /proc/meminfo reports it.
type Memory struct {
	TotalKB     int64 `json:"totalKB"`
	AvailableKB int64 `json:"availableKB"`
}

// Interface is a network interface with its cumulative counters.
type Interface struct {
	Name      string `json:"name"`
	Up        bool   `json:"up"`
	SpeedMbps int    `json:"speedMbps"` // 0 when unknown
	// Addrs are the IP addresses of the interface (IPv4 first), as CIDR; MAC is its hardware address.
	Addrs []string `json:"addrs"`
	MAC   string   `json:"mac,omitempty"`
	// Virtual interfaces (loopback, bridges, veth, tunnels) have no physical device behind them.
	Virtual   bool   `json:"virtual"`
	RxBytes   uint64 `json:"rxBytes"`
	TxBytes   uint64 `json:"txBytes"`
	RxErrors  uint64 `json:"rxErrors"`
	RxDropped uint64 `json:"rxDropped"`
	TxErrors  uint64 `json:"txErrors"`
	TxDropped uint64 `json:"txDropped"`
	// Fine receive counters from /sys/class/net/<name>/statistics. They tell a bad cable or switch port (CRC,
	// frame) from a queue that overflowed because the CPU did not keep up (FIFO, missed). RxDropped alone, with
	// none of these, is usually frames nobody wanted (multicast or broadcast without a subscriber, unknown
	// protocols): harmless for video.
	RxCRCErrors    uint64 `json:"rxCrcErrors"`
	RxFrameErrors  uint64 `json:"rxFrameErrors"`
	RxFIFOErrors   uint64 `json:"rxFifoErrors"`
	RxMissedErrors uint64 `json:"rxMissedErrors"`
}

// UDP counters from /proc/net/snmp. RcvbufErrors counts datagrams dropped because the socket buffer was
// full: the classic cause of broken multicast video.
type UDP struct {
	InDatagrams  uint64 `json:"inDatagrams"`
	InErrors     uint64 `json:"inErrors"`
	RcvbufErrors uint64 `json:"rcvbufErrors"`
	// SndbufErrors counts datagrams the host could not send because the socket's send buffer was full.
	SndbufErrors uint64 `json:"sndbufErrors"`
}

// GPU found on the PCI bus.
type GPU struct {
	Vendor string `json:"vendor"` // nvidia, intel, amd, other
	Device string `json:"device"` // PCI id
	// Render is the render node (/dev/dri/renderD*) video encoders use, empty when there is none.
	Render string `json:"render,omitempty"`
}

// DVBAdapter is a /dev/dvb/adapterN with its frontends.
type DVBAdapter struct {
	Index     int    `json:"index"`
	Frontends int    `json:"frontends"`
	Vendor    string `json:"vendor,omitempty"` // tbs, digital-devices, other
	Device    string `json:"device,omitempty"`
	Address   string `json:"address,omitempty"` // PCI address of the card behind it
	Driver    string `json:"driver,omitempty"`  // kernel module, for example tbsecp3
}

// PCICard is a multimedia PCI device that looks like a DVB card, whether or not it has a driver.
type PCICard struct {
	Address string `json:"address,omitempty"` // PCI address, for example 0000:04:00.0
	Vendor  string `json:"vendor"`
	Device  string `json:"device"`
	// Driver is the kernel module bound to the card. It also comes from the DVB adapters the card registered, so a
	// card that works is never reported as missing its driver.
	Driver string `json:"driver,omitempty"`
}

// Tuning holds kernel settings that affect transport streams. -1 means unknown.
type Tuning struct {
	RmemMax   int64  `json:"rmemMax"`
	RpFilter  int    `json:"rpFilter"`
	IGMPv     int    `json:"igmpVersion"`
	Governor  string `json:"governor"`
	OpenFiles int64  `json:"openFiles"`
	IPForward int    `json:"ipForward"`
	// Backlog is net.core.netdev_max_backlog: packets a core may queue before the kernel drops them.
	Backlog int64 `json:"netdevBacklog"`
}

// Snapshot is everything static plus the cumulative counters; rates come from comparing two snapshots.
type Snapshot struct {
	CPU        CPU          `json:"cpu"`
	Memory     Memory       `json:"memory"`
	UptimeSec  int64        `json:"uptimeSec"`
	Load       [3]float64   `json:"load"`
	CPUBusy    uint64       `json:"-"`
	CPUTotal   uint64       `json:"-"`
	Interfaces []Interface  `json:"interfaces"`
	UDP        UDP          `json:"udp"`
	GPUs       []GPU        `json:"gpus"`
	DVB        []DVBAdapter `json:"dvb"`
	PCICards   []PCICard    `json:"pciCards"`
	Tuning     Tuning       `json:"tuning"`
	// Exits are the default routes of the main table and the source rules already in place: with two routers,
	// what decides whether a reply goes back the way its request came.
	Exits Exits `json:"exits"`
}

// Route is a default IPv4 route of the main table: through which interface and router, and its metric.
type Route struct {
	Iface   string `json:"iface"`
	Gateway string `json:"gateway"`
	Metric  int    `json:"metric"`
}

// SourceRule is an "ip rule from <addr> table <t>": traffic from that address looks up its own table.
type SourceRule struct {
	From  string `json:"from"`
	Table string `json:"table"`
}

// Exits are the ways out of the machine. With more than one router, a reply leaves by the main default route
// unless a source rule sends it back through the router its request came from.
type Exits struct {
	Defaults []Route      `json:"defaults"`
	Rules    []SourceRule `json:"rules"`
	// RulesKnown is false when the rules could not be read (no ip command): the panel then does not claim none exist.
	RulesKnown bool `json:"rulesKnown"`
}

// Read takes a snapshot of the machine rooted at root ("/" in production).
func Read(root string) Snapshot {
	s := Snapshot{}
	s.CPU, s.CPUBusy, s.CPUTotal = readCPU(root)
	s.Memory = readMemory(root)
	s.UptimeSec = int64(firstFloat(readFile(root, "proc/uptime")))
	s.Load = readLoad(root)
	s.Interfaces = readInterfaces(root)
	s.UDP = readUDP(root)
	s.GPUs, s.PCICards = readPCI(root)
	s.DVB = readDVB(root)
	linkDrivers(s.PCICards, s.DVB)
	s.Tuning = readTuning(root)
	s.Exits.Defaults = readDefaultRoutes(root)
	if root == "/" { // rules come from the running system, not from a test tree
		s.Exits.Rules, s.Exits.RulesKnown = readSourceRules()
	}
	if s.Exits.Rules == nil {
		s.Exits.Rules = []SourceRule{}
	}
	// Empty lists are sent as [] rather than null.
	if s.Interfaces == nil {
		s.Interfaces = []Interface{}
	}
	if s.GPUs == nil {
		s.GPUs = []GPU{}
	}
	if s.PCICards == nil {
		s.PCICards = []PCICard{}
	}
	if s.DVB == nil {
		s.DVB = []DVBAdapter{}
	}
	return s
}

func readFile(root, rel string) string {
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return ""
	}
	return string(data)
}

func trim(s string) string { return strings.TrimSpace(s) }

// firstField returns the first whitespace-separated word, or "" for empty input.
func firstField(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

func firstFloat(s string) float64 {
	f, _ := strconv.ParseFloat(firstField(s), 64)
	return f
}

func readCPU(root string) (cpu CPU, busy, total uint64) {
	for _, line := range strings.Split(readFile(root, "proc/cpuinfo"), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch trim(key) {
		case "model name":
			if cpu.Model == "" {
				cpu.Model = trim(val)
			}
		case "processor":
			cpu.Cores++
		}
	}
	for _, line := range strings.Split(readFile(root, "proc/stat"), "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var v []uint64
		for _, x := range f[1:] {
			n, _ := strconv.ParseUint(x, 10, 64)
			v = append(v, n)
		}
		for _, n := range v {
			total += n
		}
		idle := v[3]
		if len(v) > 4 {
			idle += v[4] // iowait counts as idle
		}
		busy = total - idle
		break
	}
	return
}

func readMemory(root string) Memory {
	var m Memory
	for _, line := range strings.Split(readFile(root, "proc/meminfo"), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(firstField(val), 10, 64)
		switch key {
		case "MemTotal":
			m.TotalKB = n
		case "MemAvailable":
			m.AvailableKB = n
		}
	}
	return m
}

func readLoad(root string) (l [3]float64) {
	f := strings.Fields(readFile(root, "proc/loadavg"))
	for i := 0; i < 3 && i < len(f); i++ {
		l[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return
}

func readInterfaces(root string) []Interface {
	var out []Interface
	sc := bufio.NewScanner(strings.NewReader(readFile(root, "proc/net/dev")))
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue // header lines have no colon
		}
		name = trim(name)
		f := strings.Fields(rest)
		if len(f) < 16 {
			continue
		}
		num := func(i int) uint64 { n, _ := strconv.ParseUint(f[i], 10, 64); return n }
		ifc := Interface{
			Name: name, RxBytes: num(0), RxErrors: num(2), RxDropped: num(3), TxBytes: num(8), TxErrors: num(10), TxDropped: num(11),
		}
		base := "sys/class/net/" + name
		// /proc/net/dev folds rx_missed_errors into its drop column and CRC into its frame column; sysfs has each
		// counter alone. Without sysfs (old kernels, tests) the /proc columns are the best there is.
		stat := func(counter string, fallback uint64) uint64 {
			if n, err := strconv.ParseUint(trim(readFile(root, base+"/statistics/"+counter)), 10, 64); err == nil {
				return n
			}
			return fallback
		}
		ifc.RxDropped = stat("rx_dropped", ifc.RxDropped)
		ifc.RxFIFOErrors = stat("rx_fifo_errors", num(4))
		ifc.RxFrameErrors = stat("rx_frame_errors", num(5))
		ifc.RxCRCErrors = stat("rx_crc_errors", 0)
		ifc.RxMissedErrors = stat("rx_missed_errors", 0)
		state := trim(readFile(root, base+"/operstate"))
		ifc.Up = state == "up" || (state == "unknown" && name != "lo")
		if n, err := strconv.Atoi(trim(readFile(root, base+"/speed"))); err == nil && n > 0 {
			ifc.SpeedMbps = n
		}
		_, err := os.Stat(filepath.Join(root, base, "device"))
		ifc.Virtual = err != nil
		ifc.MAC = trim(readFile(root, base+"/address"))
		ifc.Addrs = []string{}
		if root == "/" { // addresses come from the running system, not from a test tree
			ifc.Addrs = addresses(name)
		}
		out = append(out, ifc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func readUDP(root string) UDP {
	var heads, vals []string
	for _, line := range strings.Split(readFile(root, "proc/net/snmp"), "\n") {
		if strings.HasPrefix(line, "Udp:") {
			if heads == nil {
				heads = strings.Fields(line)[1:]
			} else {
				vals = strings.Fields(line)[1:]
			}
		}
	}
	var u UDP
	for i, h := range heads {
		if i >= len(vals) {
			break
		}
		n, _ := strconv.ParseUint(vals[i], 10, 64)
		switch h {
		case "InDatagrams":
			u.InDatagrams = n
		case "InErrors":
			u.InErrors = n
		case "RcvbufErrors":
			u.RcvbufErrors = n
		case "SndbufErrors":
			u.SndbufErrors = n
		}
	}
	return u
}

func vendorName(id string) string {
	switch strings.ToLower(id) {
	case "0x10de":
		return "nvidia"
	case "0x8086":
		return "intel"
	case "0x1002", "0x1022":
		return "amd"
	case "0x544d":
		return "tbs"
	case "0xdd01":
		return "digital-devices"
	}
	return "other"
}

// readPCI finds GPUs (class 0x03) and multimedia cards (class 0x04) by their PCI ids.
func readPCI(root string) (gpus []GPU, cards []PCICard) {
	dir := filepath.Join(root, "sys/bus/pci/devices")
	entries, _ := os.ReadDir(dir)
	renders := renderNodes(root)
	nextRender := 0
	for _, e := range entries {
		base := "sys/bus/pci/devices/" + e.Name()
		class := trim(readFile(root, base+"/class"))
		vendor, device := trim(readFile(root, base+"/vendor")), trim(readFile(root, base+"/device"))
		switch {
		case strings.HasPrefix(class, "0x03"):
			g := GPU{Vendor: vendorName(vendor), Device: strings.TrimPrefix(vendor, "0x") + ":" + strings.TrimPrefix(device, "0x")}
			if nextRender < len(renders) {
				g.Render = renders[nextRender]
				nextRender++
			}
			gpus = append(gpus, g)
		case strings.HasPrefix(class, "0x04"):
			v := vendorName(vendor)
			if v == "tbs" || v == "digital-devices" || strings.HasPrefix(class, "0x0480") {
				c := PCICard{Address: e.Name(), Vendor: v, Device: strings.TrimPrefix(vendor, "0x") + ":" + strings.TrimPrefix(device, "0x")}
				if target, err := os.Readlink(filepath.Join(root, base, "driver")); err == nil {
					c.Driver = filepath.Base(target)
				}
				cards = append(cards, c)
			}
		}
	}
	return
}

func renderNodes(root string) []string {
	matches, _ := filepath.Glob(filepath.Join(root, "dev/dri/renderD*"))
	sort.Strings(matches)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, "/dev/dri/"+filepath.Base(m))
	}
	return out
}

func readDVB(root string) []DVBAdapter {
	entries, _ := os.ReadDir(filepath.Join(root, "dev/dvb"))
	var out []DVBAdapter
	for _, e := range entries {
		idx, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "adapter"))
		if err != nil || !strings.HasPrefix(e.Name(), "adapter") {
			continue
		}
		a := DVBAdapter{Index: idx}
		fronts, _ := filepath.Glob(filepath.Join(root, "dev/dvb", e.Name(), "frontend*"))
		a.Frontends = len(fronts)
		dev := "sys/class/dvb/dvb" + strconv.Itoa(idx) + ".frontend0/device"
		if v := trim(readFile(root, dev+"/vendor")); v != "" {
			a.Vendor = vendorName(v)
			a.Device = strings.TrimPrefix(v, "0x") + ":" + strings.TrimPrefix(trim(readFile(root, dev+"/device")), "0x")
		}
		// The PCI device behind the adapter and the module that drives it.
		if real, err := filepath.EvalSymlinks(filepath.Join(root, dev)); err == nil {
			a.Address = filepath.Base(real)
			if target, err := os.Readlink(filepath.Join(real, "driver")); err == nil {
				a.Driver = filepath.Base(target)
			}
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// linkDrivers gives a card the driver of the DVB adapters it registered: that is proof the driver works, even when
// the card's own "driver" link could not be read.
func linkDrivers(cards []PCICard, adapters []DVBAdapter) {
	for i := range cards {
		if cards[i].Driver != "" {
			continue
		}
		for _, a := range adapters {
			if a.Address != "" && a.Address == cards[i].Address {
				cards[i].Driver = a.Driver
				if cards[i].Driver == "" {
					cards[i].Driver = "dvb"
				}
				break
			}
		}
	}
}

func intOr(s string, def int64) int64 {
	n, err := strconv.ParseInt(trim(s), 10, 64)
	if err != nil {
		return def
	}
	return n
}

func readTuning(root string) Tuning {
	t := Tuning{
		RmemMax:   intOr(readFile(root, "proc/sys/net/core/rmem_max"), -1),
		RpFilter:  int(intOr(readFile(root, "proc/sys/net/ipv4/conf/all/rp_filter"), -1)),
		IGMPv:     int(intOr(readFile(root, "proc/sys/net/ipv4/conf/all/force_igmp_version"), -1)),
		IPForward: int(intOr(readFile(root, "proc/sys/net/ipv4/ip_forward"), -1)),
		Governor:  trim(readFile(root, "sys/devices/system/cpu/cpu0/cpufreq/scaling_governor")),
		OpenFiles: -1,
		Backlog:   intOr(readFile(root, "proc/sys/net/core/netdev_max_backlog"), -1),
	}
	for _, line := range strings.Split(readFile(root, "proc/self/limits"), "\n") {
		if strings.HasPrefix(line, "Max open files") {
			if f := strings.Fields(line); len(f) >= 4 {
				t.OpenFiles = intOr(f[3], -1)
			}
		}
	}
	return t
}

// addresses lists the IPs of an interface, IPv4 before IPv6, without link-local noise when a routable one exists.
func addresses(name string) []string {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return []string{}
	}
	addrs, _ := ifi.Addrs()
	var v4, v6 []string
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if n.IP.To4() != nil {
			v4 = append(v4, n.String())
		} else {
			v6 = append(v6, n.String())
		}
	}
	return append(v4, v6...)
}

// readDefaultRoutes lists the IPv4 default routes of the main table from /proc/net/route (addresses are hex in host
// order, little-endian on the machines Nodo runs on), lowest metric first.
func readDefaultRoutes(root string) []Route {
	out := []Route{}
	sc := bufio.NewScanner(strings.NewReader(readFile(root, "proc/net/route")))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[0] == "Iface" || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		flags, _ := strconv.ParseUint(f[3], 16, 16)
		if flags&0x1 == 0 { // RTF_UP
			continue
		}
		gw := ""
		if b, err := hex.DecodeString(f[2]); err == nil && len(b) == 4 && flags&0x2 != 0 { // RTF_GATEWAY
			var ip [4]byte
			binary.BigEndian.PutUint32(ip[:], binary.LittleEndian.Uint32(b))
			gw = net.IP(ip[:]).String()
		}
		metric, _ := strconv.Atoi(f[6])
		out = append(out, Route{Iface: f[0], Gateway: gw, Metric: metric})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Metric < out[j].Metric })
	return out
}

// readSourceRules reads the policy rules that pick a table by source address ("ip -j rule").
func readSourceRules() ([]SourceRule, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ip", "-j", "-4", "rule", "show").Output()
	if err != nil {
		return nil, false
	}
	return parseSourceRules(raw), true
}

func parseSourceRules(raw []byte) []SourceRule {
	var rules []struct {
		Src    string `json:"src"`
		SrcLen int    `json:"srclen"`
		Table  string `json:"table"`
	}
	if json.Unmarshal(raw, &rules) != nil {
		return nil
	}
	out := []SourceRule{}
	for _, r := range rules {
		if r.Src == "" || r.Src == "all" || r.Table == "" || r.Table == "main" || r.Table == "local" || r.Table == "default" {
			continue
		}
		from := r.Src
		if r.SrcLen > 0 && r.SrcLen < 32 {
			from += "/" + strconv.Itoa(r.SrcLen)
		}
		out = append(out, SourceRule{From: from, Table: r.Table})
	}
	return out
}
