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

// sysfs has each receive counter alone; /proc/net/dev folds missed into drops and CRC into frame errors.
func TestFineCountersComeFromSysfs(t *testing.T) {
	root := t.TempDir()
	put(t, root, "proc/net/dev", "h\nh\n  eno1: 100 10 7 50 2 3 0 0 100 10 0 0 0 0 0 0\n  eno2: 100 10 7 50 2 3 0 0 100 10 0 0 0 0 0 0\n")
	stats := map[string]string{"rx_dropped": "40", "rx_crc_errors": "5", "rx_frame_errors": "1", "rx_fifo_errors": "2", "rx_missed_errors": "10"}
	for k, v := range stats {
		put(t, root, "sys/class/net/eno1/statistics/"+k, v+"\n")
	}
	got := readInterfaces(root)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	e1, e2 := got[0], got[1]
	if e1.RxDropped != 40 || e1.RxCRCErrors != 5 || e1.RxFrameErrors != 1 || e1.RxFIFOErrors != 2 || e1.RxMissedErrors != 10 || e1.RxErrors != 7 {
		t.Fatalf("eno1 from sysfs: %+v", e1)
	}
	// Without sysfs: the /proc columns, and no CRC or missed breakdown.
	if e2.RxDropped != 50 || e2.RxFIFOErrors != 2 || e2.RxFrameErrors != 3 || e2.RxCRCErrors != 0 || e2.RxMissedErrors != 0 {
		t.Fatalf("eno2 from /proc: %+v", e2)
	}
}

func TestRecentLossSplitsErrorsFromDrops(t *testing.T) {
	then := Interface{RxErrors: 100, RxDropped: 1000, RxCRCErrors: 50, RxMissedErrors: 7, TxErrors: 1, TxDropped: 1}
	cases := []struct {
		name                       string
		now                        Interface
		errors, drops, crc, missed uint64
	}{
		// The production case: ~30 multicast frames a minute nobody subscribed to, nothing else.
		{"only drops", Interface{RxErrors: 100, RxDropped: 1030, RxCRCErrors: 50, RxMissedErrors: 7, TxErrors: 1, TxDropped: 1}, 0, 30, 0, 0},
		// rx_errors already includes the CRC errors: they are not counted twice.
		{"crc inside rx_errors", Interface{RxErrors: 104, RxDropped: 1000, RxCRCErrors: 54, RxMissedErrors: 7, TxErrors: 1, TxDropped: 1}, 4, 0, 4, 0},
		// Missed is outside rx_errors with most drivers; a driver that only reports rx_errors still counts.
		{"missed and bare rx_errors", Interface{RxErrors: 103, RxDropped: 1000, RxCRCErrors: 50, RxMissedErrors: 9, TxErrors: 3, TxDropped: 1}, 3 + 2, 0, 0, 2},
	}
	for _, c := range cases {
		var r InterfaceRate
		r.recentLoss(c.now, then)
		if r.RecentErrors != c.errors || r.RecentDrops != c.drops || r.RecentCRC != c.crc || r.RecentMissed != c.missed {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}
