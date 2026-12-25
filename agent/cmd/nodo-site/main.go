// Command nodo-site is the Site edition of the agent: the core (services with failover, stabilizer, UDP/RTP/SRT
// inputs and outputs, HTTP play, MediaMTX management, accounts and panel) and the restream to video platforms. It has no satellite receivers and no
// descrambling, so its binary carries no GPL-derived code. Its releases are nodo-agent-site_<version>_linux_<arch>.tar.gz
// and the binary inside is still called nodo-agent.
package main

import (
	"nodo/agent/internal/app"

	_ "nodo/agent/modules/restream" // a channel to several video platforms at once
)

// version is overridden at build time: go build -ldflags "-X main.version=1.2.3".
var version = "0.1.0-dev"

func main() { app.Main(app.Edition{Name: "site", Version: version}) }
