// Command nodo-agent is the Full edition of the agent: every module. It is the build the installer and the updates
// use by default.
//
// Editions differ only in the modules their main package imports; everything else lives in internal/app.
package main

import (
	"nodo/agent/internal/app"

	_ "nodo/agent/modules/descramble" // card servers and DVB-CSA descrambling (carries GPL-derived code)
	_ "nodo/agent/modules/dvb"        // satellite receivers
	_ "nodo/agent/modules/gateway"    // multicast to HTTP, udpxy addresses
	_ "nodo/agent/modules/iptv"       // subscriber IPTV server: lines, bouquets, Xtream API
	_ "nodo/agent/modules/multicast"  // multicast plan: a group per channel, exports
	_ "nodo/agent/modules/restream"   // a channel to several video platforms at once
)

// version is overridden at build time: go build -ldflags "-X main.version=1.2.3".
var version = "0.1.0-dev"

func main() { app.Main(app.Edition{Name: "full", Version: version}) }
