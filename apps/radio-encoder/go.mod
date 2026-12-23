module nodo/radioenc

go 1.25.0

require (
	github.com/datarhei/gosrt v0.10.0
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	golang.org/x/sys v0.47.0
)

require (
	github.com/benburkert/openpgp v0.0.0-20160410205803-c2471f86866c // indirect
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
)

// The agent's copy of gosrt (see agent/third_party/gosrt/NODO.md).
replace github.com/datarhei/gosrt => ../../agent/third_party/gosrt
