// Command nodo-service is the «Servicio» edition of the agent: the Nodo service that keeps the catalog of other
// servers for Nodo TV's «Otro servidor», the licenses of the Nodo that use it and their use, and signs its answers
// (modules/nodosvc). It carries no IPTV, signals or descrambling, and runs without MediaMTX. It is the operator's
// own and is not given to clients.
package main

import (
	"nodo/agent/internal/app"

	_ "nodo/agent/modules/landing" // the public website at the root: plans, requests, orders and their payments
	_ "nodo/agent/modules/nodosvc" // catalog, licenses and the signed relay API
)

// version is overridden at build time: go build -ldflags "-X main.version=1.2.3".
var version = "0.1.0-dev"

func main() { app.Main(app.Edition{Name: "service", Version: version, NoMediaMTX: true}) }
