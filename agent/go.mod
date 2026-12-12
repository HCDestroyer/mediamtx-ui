module nodo/agent

go 1.24.0

toolchain go1.24.7

require (
	github.com/datarhei/gosrt v0.10.0
	github.com/google/pprof v0.0.0-20250208200701-d0013a598941
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/benburkert/openpgp v0.0.0-20160410205803-c2471f86866c // indirect
	golang.org/x/sys v0.41.0 // indirect
)

// Local copy of gosrt v0.10.0 with the ACK/NAK scan resuming after the last acknowledged packet instead of
// walking the whole receive list every 10 ms, and no allocations in the sender tick. See third_party/gosrt/NODO.md.
replace github.com/datarhei/gosrt => ./third_party/gosrt
