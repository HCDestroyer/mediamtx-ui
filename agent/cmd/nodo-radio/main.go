// Command nodo-radio is the «Radio» edition of the agent: Nodo Radio, stations that studios and booths broadcast to
// (Icecast and SHOUTcast sources) and that listeners, TuneIn and directories play (modules/radio). It carries no TV,
// signals or descrambling and runs without MediaMTX. Its releases are nodo-agent-radio_<version>_linux_<arch>.tar.gz
// and the binary inside is still called nodo-agent.
package main

import (
	"nodo/agent/internal/app"

	_ "nodo/agent/modules/radio" // stations: Icecast/SHOUTcast ingest, Icecast output, inputs by priority, waiting audio
)

// version is overridden at build time: go build -ldflags "-X main.version=1.2.3".
var version = "0.1.0-dev"

func main() { app.Main(app.Edition{Name: "radio", Version: version, NoMediaMTX: true}) }
