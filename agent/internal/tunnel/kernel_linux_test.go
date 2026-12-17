//go:build linux

package tunnel

import (
	"net/netip"
	"testing"

	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// Applying a change touches only what changed: kept peers are updated in place (their session and endpoint
// survive), only peers that are gone are removed, and the device is never told to replace all its peers.
func TestPeerChangesKeepOtherSites(t *testing.T) {
	k := func() wgtypes.Key { x, _ := wgtypes.GeneratePrivateKey(); return x.PublicKey() }
	pacu, chmOld, chmNew := k(), k(), k()
	want := []PeerConfig{
		{PublicKey: pacu, AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.239.255.2/32")}},
		{PublicKey: chmNew, AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.239.255.3/32")}},
	}
	got, err := peerChanges([]wgtypes.Key{pacu, chmOld}, want)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[wgtypes.Key]wgtypes.PeerConfig{}
	for _, p := range got {
		seen[p.PublicKey] = p
	}
	if p := seen[pacu]; p.Remove || !p.ReplaceAllowedIPs || len(p.AllowedIPs) != 1 {
		t.Fatalf("the unchanged site must be updated in place: %+v", p)
	}
	if !seen[chmOld].Remove {
		t.Fatal("the old key of the rotated site must be removed")
	}
	if p, ok := seen[chmNew]; !ok || p.Remove {
		t.Fatal("the new key must be added")
	}
	if len(got) != 3 {
		t.Fatalf("%d changes", len(got))
	}
}
