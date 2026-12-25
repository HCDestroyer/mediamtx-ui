// Command nodo-tv is the TV edition of the agent: the core plus what a hotel or FTTH site needs to serve TV, the
// multicast plan, the multicast to HTTP gateway and the subscriber IPTV server (Xtream, M3U, XMLTV). Nodo Radio comes
// with it turned off: it opens no port until the administrator turns it on. It carries no
// satellite receivers and no descrambling, so no GPL-derived code. Its releases are
// nodo-agent-tv_<version>_linux_<arch>.tar.gz and the binary inside is still called nodo-agent.
package main

import (
	"nodo/agent/internal/app"

	_ "nodo/agent/modules/gateway"   // multicast to HTTP, udpxy addresses
	_ "nodo/agent/modules/iptv"      // subscriber IPTV server: lines, bouquets, Xtream API
	_ "nodo/agent/modules/multicast" // multicast plan: a group per channel, exports
	_ "nodo/agent/modules/radio"     // Nodo Radio, turned off until the administrator turns it on
	_ "nodo/agent/modules/restream"  // a channel to several video platforms at once
)

// version is overridden at build time: go build -ldflags "-X main.version=1.2.3".
var version = "0.1.0-dev"

func main() { app.Main(app.Edition{Name: "tv", Version: version}) }
