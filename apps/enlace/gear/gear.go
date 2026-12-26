// Package gear knows the computer Nodo Enlace runs on and what stream it can make: from a small one, whose processor
// has to do everything, to one whose graphics card encodes 4K.
package gear

import (
	"runtime"
	"strings"
)

// Makers of graphics cards.
const (
	NVIDIA = "nvidia"
	AMD    = "amd"
	Intel  = "intel"
)

// GPU is a graphics card.
type GPU struct {
	Name  string `json:"name"`
	Maker string `json:"maker"`
	// MemoryMB is its own memory: one inside the processor has little or none.
	MemoryMB int `json:"memoryMB"`
}

// Gear is what matters of a computer to make a stream.
type Gear struct {
	CPU      string `json:"cpu"`
	Threads  int    `json:"threads"`
	MemoryMB int    `json:"memoryMB"`
	GPUs     []GPU  `json:"gpus"`
}

// Read looks at this computer.
func Read() Gear {
	g := Gear{Threads: runtime.NumCPU(), GPUs: []GPU{}}
	g.CPU, g.MemoryMB = machine()
	g.CPU = tidy(g.CPU)
	seen := map[string]bool{}
	for _, x := range cards() {
		if x.Name = tidy(x.Name); x.Maker != "" && !seen[x.Name] {
			seen[x.Name] = true
			g.GPUs = append(g.GPUs, x)
		}
	}
	return g
}

// tidy takes the trademarks and the clock out of a name.
func tidy(s string) string {
	s, _, _ = strings.Cut(s, " @ ")
	for _, x := range []string{"(R)", "(TM)", "(tm)", "(r)", " CPU", " Processor"} {
		s = strings.ReplaceAll(s, x, "")
	}
	return strings.Join(strings.Fields(s), " ")
}

func maker(vendor uint32) string {
	switch vendor {
	case 0x10de:
		return NVIDIA
	case 0x1002, 0x1022:
		return AMD
	case 0x8086:
		return Intel
	}
	return ""
}

func has(name string, words ...string) bool {
	name = strings.ToLower(name)
	for _, w := range words {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

// strength is how many threads of a usual desktop the processor is worth: the small ones of tablets, mini computers and
// boards do about half with each.
func (g Gear) strength() int {
	n := max(1, g.Threads)
	if has(g.CPU, "celeron", "pentium", "atom", "intel n", " n4", " n5", " n9", " n1", "cortex", "raspberry", "bcm2") {
		n = max(1, n/2)
	}
	return n
}
