package iptv

import (
	"encoding/binary"
	"net/http"
	"net/netip"
	"sort"

	"nodo/agent/internal/httpx"
)

// The network is what really keeps a subscriber to its package: anyone on the IPTV VLAN can join any group, so the
// OLT (or the switch) must let each ONT join only its package's groups, with an IGMP profile per package. This file
// gives the operator those groups, as the channel list and as compact ranges, ready to type into the OLT. It stays
// away from any vendor's commands: those are checked against the real equipment, not guessed here.

// PackageGroup is one channel of a package and the group it is sent to.
type PackageGroup struct {
	Channel  string `json:"channel"` // service id
	Name     string `json:"name"`
	StreamID int64  `json:"streamId,omitempty"`
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	RTP      bool   `json:"rtp,omitempty"`
}

// PackageGroups is what an IGMP profile for a package needs.
type PackageGroups struct {
	Package string         `json:"package"`
	Groups  []PackageGroup `json:"groups"`
	// Ranges are the groups' addresses merged where they follow each other: 239.10.0.1-239.10.0.20.
	Ranges []string `json:"ranges"`
	// Missing are channels of the package without a multicast group: an ONT cannot get them by multicast.
	Missing []string `json:"missing"`
	// MaxGroups is the most groups an ONT of this package may join at once: the package's screens. The OLT enforces
	// it for multicast, which Nodo sends once per group and the network copies, so Nodo alone cannot count it.
	MaxGroups int `json:"maxGroups"`
	// Exceptions are subscribers of the package with their own number of screens: their ONT needs that maximum.
	Exceptions []ScreensException `json:"exceptions"`
}

// ScreensException is a subscriber whose screens differ from its package's.
type ScreensException struct {
	Username string `json:"username"`
	Name     string `json:"name,omitempty"`
	Screens  int    `json:"screens"`
}

// screensExceptions lists the subscribers of a package whose own screens differ from the package's.
func (s *Store) screensExceptions(p Package, screens int) ([]ScreensException, error) {
	rows, err := s.db.Query(`SELECT username, name, screens FROM subscribers WHERE package_id = ? AND screens > 0 AND screens != ? AND kind != ?
		ORDER BY username LIMIT 500`, p.ID, screens, KindSite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScreensException{}
	for rows.Next() {
		var e ScreensException
		if err := rows.Scan(&e.Username, &e.Name, &e.Screens); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// packageChannels lists a package's channels in its bouquets' order, without repeats.
func (s *Store) packageChannels(p Package) ([]string, error) {
	all, err := s.Bouquets()
	if err != nil {
		return nil, err
	}
	byID := map[int64]Bouquet{}
	for _, b := range all {
		byID[b.ID] = b
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range dedup(p.Bouquets) {
		for _, svc := range byID[id].Channels {
			if !seen[svc] {
				seen[svc] = true
				out = append(out, svc)
			}
		}
	}
	return out, nil
}

func (m *Module) packageGroups(p Package) (PackageGroups, error) {
	out := PackageGroups{Package: p.Name, Groups: []PackageGroup{}, Ranges: []string{}, Missing: []string{}, MaxGroups: max(p.Screens, 1)}
	channels, err := m.store.packageChannels(p)
	if err != nil {
		return out, err
	}
	if out.Exceptions, err = m.store.screensExceptions(p, out.MaxGroups); err != nil {
		return out, err
	}
	names := map[string]string{}
	hidden := map[string]bool{}
	if m.streams != nil {
		for _, c := range m.streams.Channels() {
			names[c.ID], hidden[c.ID] = c.Name, c.Hidden
		}
	}
	metas, err := m.store.ChannelMetas(channels)
	if err != nil {
		return out, err
	}
	groups := m.groups()
	var ips []netip.Addr
	for _, svc := range channels {
		if hidden[svc] {
			continue // not in any lineup
		}
		name := names[svc]
		if name == "" {
			name = svc
		}
		g, ok := groups[svc]
		if !ok {
			out.Missing = append(out.Missing, name)
			continue
		}
		out.Groups = append(out.Groups, PackageGroup{Channel: svc, Name: name, StreamID: metas[svc].StreamID, IP: g.IP, Port: g.Port, RTP: g.RTP})
		if a, err := netip.ParseAddr(g.IP); err == nil && a.Is4() {
			ips = append(ips, a)
		}
	}
	out.Ranges = ipRanges(ips)
	return out, nil
}

// ipRanges sorts IPv4 addresses and merges the consecutive ones: [.1 .2 .3 .7] → ".1-.3", ".7".
func ipRanges(ips []netip.Addr) []string {
	nums := make([]uint32, 0, len(ips))
	seen := map[uint32]bool{}
	for _, a := range ips {
		b := a.As4()
		n := binary.BigEndian.Uint32(b[:])
		if !seen[n] {
			seen[n] = true
			nums = append(nums, n)
		}
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	addr := func(n uint32) string {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], n)
		return netip.AddrFrom4(b).String()
	}
	out := []string{}
	for i := 0; i < len(nums); {
		j := i
		for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
			j++
		}
		if i == j {
			out = append(out, addr(nums[i]))
		} else {
			out = append(out, addr(nums[i])+"-"+addr(nums[j]))
		}
		i = j + 1
	}
	return out
}

// groupsOf answers GET /api/v1/iptv/packages/{id}/groups.
func (m *Module) groupsOf(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := m.store.Package(id)
	if err != nil {
		fail(w, err)
		return
	}
	out, err := m.packageGroups(p)
	if err != nil {
		fail(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
