module nodo/enlace

go 1.26.0

toolchain go1.27.5

require (
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	golang.org/x/net v0.65.0
	nodo/agent v0.0.0
)

require (
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	golang.org/x/sys v0.51.0
)

replace nodo/agent => ../../agent

replace github.com/datarhei/gosrt => ../../agent/third_party/gosrt
