# Local changes to gosrt v0.10.0

Everything else is upstream (Apache-2.0, see LICENSE). Changes, all in `congestion/live`:

- `receive.go`: `periodicACK` and `periodicNAK` started from the front of the packet list on every tick (10 ms) and
  skipped everything already acknowledged, so their cost grew with latency x bit rate x connections. They now resume
  after `ackCursor`, the last element covered by the last ACK. Elements only leave the list from the front, so a
  removed cursor simply means "start from the front".
- `receive.go`, `send.go`: the per-tick removal lists are reused (no allocation every 10 ms per connection).
- `send.go`: the loss-list scan in `Tick` stops at the first packet that is not old enough (the list is in sending
  order) instead of walking all of it.
- `listen.go`, `listen_batch_linux.go`: the listener queues marshaled packets and one goroutine writes the whole queue
  with a single `sendmmsg` (Linux amd64/arm64). A quiet listener still sends each packet at once; under load the
  batches grow by themselves (about 3 datagrams per call at 480 Mbit/s over 40 channels). It falls back to one write
  per packet when `sendmmsg` is unusable, and `GOSRT_NO_BATCH=1` turns it off. Measured on a 4-core VM it saves no
  CPU (the work is inside the kernel, not in the call); it is kept for hardware where system calls are expensive.
