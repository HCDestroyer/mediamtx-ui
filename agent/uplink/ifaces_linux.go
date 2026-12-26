package uplink

import (
	"os"
	"strings"
)

// details reads what the kernel tells of each interface.
func details() func(*Iface) {
	out := map[string]bool{}
	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		for _, l := range strings.Split(string(b), "\n")[1:] {
			if f := strings.Fields(l); len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
				out[f[0]] = true
			}
		}
	}
	return func(i *Iface) {
		i.Gateway = out[i.ID]
		dir := "/sys/class/net/" + i.ID
		switch _, err := os.Stat(dir + "/wireless"); {
		case err == nil, strings.HasPrefix(i.ID, "wl"):
			i.Kind = KindWifi
		case strings.HasPrefix(i.ID, "ww"), strings.HasPrefix(i.ID, "ppp"), strings.HasPrefix(i.ID, "usb"):
			i.Kind = KindMobile
		case strings.HasPrefix(i.ID, "e"):
			i.Kind = KindCable
		}
	}
}
