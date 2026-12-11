package host

import (
	"fmt"
	"os"
	"path/filepath"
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

// A TBS 6909x registers eight adapters on one PCI device. Even if the card's own "driver" link cannot be read, the
// adapters prove the driver works, so the card must not be reported without one.
func TestCardWithAdaptersHasADriver(t *testing.T) {
	root := t.TempDir()
	pci := "sys/devices/pci0000:00/0000:00:1c.0/0000:04:00.0"
	put(t, root, pci+"/class", "0x048000\n")
	put(t, root, pci+"/vendor", "0x544d\n")
	put(t, root, pci+"/device", "0x6178\n")
	put(t, root, "sys/bus/pci/drivers/tbsecp3/.keep", "")
	if err := os.Symlink(filepath.Join(root, "sys/bus/pci/drivers/tbsecp3"), filepath.Join(root, pci, "driver")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sys/bus/pci/devices"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, pci), filepath.Join(root, "sys/bus/pci/devices/0000:04:00.0")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		put(t, root, fmt.Sprintf("dev/dvb/adapter%d/frontend0", i), "")
		dir := filepath.Join(root, "sys/class/dvb", fmt.Sprintf("dvb%d.frontend0", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, pci), filepath.Join(dir, "device")); err != nil {
			t.Fatal(err)
		}
	}
	_, cards := readPCI(root)
	adapters := readDVB(root)
	if len(adapters) != 8 || adapters[0].Address != "0000:04:00.0" {
		t.Fatalf("adapters: %+v", adapters)
	}
	cards[0].Driver = "" // as if the link on the card could not be read
	linkDrivers(cards, adapters)
	if len(cards) != 1 || cards[0].Driver == "" {
		t.Fatalf("the card must take its driver from its adapters: %+v", cards)
	}
	if adapters[0].Driver != "tbsecp3" {
		t.Fatalf("adapter driver = %q", adapters[0].Driver)
	}
}
