module nodo/agent

go 1.24.0

toolchain go1.24.7

require (
	github.com/datarhei/gosrt v0.10.0
	github.com/google/pprof v0.0.0-20250208200701-d0013a598941
	golang.org/x/image v0.24.0
	gopkg.in/yaml.v3 v3.0.1
	modernc.org/sqlite v1.34.5
)

require (
	github.com/benburkert/openpgp v0.0.0-20160410205803-c2471f86866c // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/ncruces/go-strftime v0.1.9 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.41.0 // indirect
	golang.org/x/text v0.22.0 // indirect
	modernc.org/libc v1.55.3 // indirect
	modernc.org/mathutil v1.6.0 // indirect
	modernc.org/memory v1.8.0 // indirect
)

// Local copy of gosrt v0.10.0 with the ACK/NAK scan resuming after the last acknowledged packet instead of
// walking the whole receive list every 10 ms, and no allocations in the sender tick. See third_party/gosrt/NODO.md.
replace github.com/datarhei/gosrt => ./third_party/gosrt
