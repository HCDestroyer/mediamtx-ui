package host

import (
	"fmt"
	"strings"
	"testing"
)

// A server with many interfaces, as /proc/net/dev prints them: big counters touch the colon.
func TestEveryInterfaceIsListed(t *testing.T) {
	root := t.TempDir()
	names := []string{"eno1", "eno2", "eno3", "eno4", "enp69s0f0", "enp69s0f1", "enp70s0f0", "enp70s0f1", "idrac", "lo"}
	var dev strings.Builder
	dev.WriteString("Inter-|   Receive |  Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n")
	for i, n := range names {
		fmt.Fprintf(&dev, "%7s:%d 5530830442 0 179664 0 0 0 0 %d 23761461205 0 0 0 0 0 0\n", n, 5260448984370+i, 30853636331000+i)
		put(t, root, "sys/class/net/"+n+"/operstate", map[bool]string{true: "up\n", false: "down\n"}[i%3 == 0])
		if n != "lo" {
			put(t, root, "sys/class/net/"+n+"/device/vendor", "0x14e4")
		}
	}
	put(t, root, "proc/net/dev", dev.String())
	got := readInterfaces(root)
	if len(got) != len(names) {
		t.Fatalf("listed %d of %d interfaces: %+v", len(got), len(names), got)
	}
	physical := 0
	for _, i := range got {
		if !i.Virtual {
			physical++
		}
	}
	if physical != 9 {
		t.Fatalf("physical = %d, want 9", physical)
	}
}
