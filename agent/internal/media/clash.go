package media

import (
	"net"
	"strings"

	"nodo/agent/internal/addr"
)

// Clash says whether two inputs cannot be open at once because both wait at the same place: a UDP port of this computer,
// or an RTMP key. Multicast groups, receivers of a card and everything that calls out can be read twice.
func Clash(a, b addr.Address) bool {
	if a.Scheme == "rtmp" && b.Scheme == "rtmp" {
		return rtmpWaits(a) && rtmpWaits(b) && strings.TrimPrefix(a.Rest, "@") == strings.TrimPrefix(b.Rest, "@")
	}
	ha, pa := udpPlace(a)
	hb, pb := udpPlace(b)
	if pa == "" || pa != pb {
		return false
	}
	if ha.IsMulticast() && hb.IsMulticast() {
		return false // they share it
	}
	return ha.IsUnspecified() || hb.IsUnspecified() || ha.Equal(hb)
}

// udpPlace is where an input waits for UDP; the port is empty when it does not.
func udpPlace(a addr.Address) (net.IP, string) {
	where := ""
	switch a.Scheme {
	case "udp", "rtp":
		u, err := addr.ParseUDP(a)
		if err != nil {
			return nil, ""
		}
		where = (&net.UDPAddr{IP: u.IP, Port: u.Port}).String()
	case "srt", "srtla":
		s, err := parseSRT(a)
		if err != nil || !s.listen && a.Scheme == "srt" {
			return nil, ""
		}
		where = s.host
	default:
		return nil, ""
	}
	host, port, err := net.SplitHostPort(where)
	if err != nil {
		return nil, ""
	}
	ip := net.ParseIP(host)
	if ip == nil {
		ip = net.IPv4zero // every address, or a name that may be any of them
	}
	return ip, port
}
