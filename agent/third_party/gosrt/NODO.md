# Local changes to gosrt v0.10.0

Everything else is upstream (Apache-2.0, see LICENSE). Changes, all in `congestion/live`:

- `receive.go`: `periodicACK` and `periodicNAK` started from the front of the packet list on every tick (10 ms) and
  skipped everything already acknowledged, so their cost grew with latency x bit rate x connections. They now resume
  after `ackCursor`, the last element covered by the last ACK. Elements only leave the list from the front, so a
  removed cursor simply means "start from the front".
- `receive.go`, `send.go`: the per-tick removal lists are reused (no allocation every 10 ms per connection).
- `send.go`: the loss-list scan in `Tick` stops at the first packet that is not old enough (the list is in sending
  order) instead of walking all of it.
- `listen.go`, `listen_batch_linux.go`: optional batched sending, **off by default**; `GOSRT_BATCH=1` turns it on. The
  listener queues marshaled packets and one goroutine writes the whole queue with a single `sendmmsg` (Linux
  amd64/arm64): about 3 datagrams per call at 480 Mbit/s. It falls back to one write per packet when `sendmmsg` is
  unusable. Measured: no CPU difference on a 4-core VM, and none on the production headend either (1222% with it,
  1248% without, 24 threads, kernel 4.15), so it is not worth the extra goroutine hop by default.

## Late packets are inserted from the back of the receive list

`receiver.Push` put a packet that arrived below the highest sequence seen (a retransmission filling a gap) into
place by scanning the list from the front. The list holds the whole latency window, and the gap is about one
round trip behind the newest packet, so each retransmission walked about a thousand elements. A production CPU
profile at a receiving site showed `Push` plus `pkt.Header` at 42 % of the process. `insertLate` now searches from
the back and gives the same list, duplicate handling and counters as the forward scan
(`congestion/live/insertlate_test.go`, which also covers the sequence wrap-around). With 20 % loss and
`latency=2000` the load test went from 1.24 to 0.96 cores.

## Reordering no longer multiplies retransmissions

A site behind a PPTP tunnel showed 1 Gbit/s on the tunnel for 310 Mbit/s of channels: every input reported about
75 % "loss" and 75 % retransmissions. The path reorders packets. Upstream, the receiver NAKs a gap the moment a
higher sequence number arrives, repeats every gap on every periodic NAK (every (RTT+4·RTTVar)/2, so about twice per
round trip), and the sender retransmits on every NAK. A packet that is only late was therefore sent 2-4 times.

- `send.go`: a packet is retransmitted at most once per RTT (`SetRTT`, fed from each full ACK in `handleACK`;
  `PacketHeader.RetransmitTime` is local and never on the wire). Repeats are counted in
  `SendStats.PktRetransSuppressed`. This alone fixes an updated sender talking to an old receiver.
- `receive.go`: gaps are tracked (`gaps`, by first missing sequence number). A gap is reported again only after
  2 × NAK interval (one RTT + 4·RTTVar), not on every periodic NAK. When a packet that was never retransmitted fills a
  gap, the path reordered it: the receiver learns a reorder tolerance (how long that gap waited, +25 %, at least one
  tick, at most `ReceiveConfig.ReorderMax` = latency/4) and stops sending immediate NAKs; `periodicNAK` reports a gap
  only once it is older than the tolerance. The tolerance decays (1/128 per periodic NAK) and at 0 the immediate NAK is
  back, so a path that does not reorder behaves as upstream.
- Tests: `reorder_test.go` (1000 pkt/s with every 4th packet 3 or 15 ms late: under 30 NAK'd sequence numbers in 5 s
  where upstream NAK'd all 1250; real losses on that path are still NAK'd, at most once per 40 ms). Reordering beyond
  latency/4 is still NAK'd: raise `latency` on such a link. Two assertions of upstream `TestRecvACK` changed from
  "every gap on every periodic NAK" to "once per round trip". The load test is unchanged (20 % loss, 40 × 4 Mbit/s:
  0.67 cores before and after).

A late packet is not a lost one either: `Push` adds a gap to `PktLoss`, and `insertLate` takes back each packet that
fills it without being a retransmission. A stream by two links at once, where nothing was lost, showed 98 % "loss". Upstream also
counted the packet after the gap as missing, so a single lost packet was two.
Test: `TestRecvLatePacketsAreNotLost`.

## Retransmissions are capped at OverheadBW of the input

Live mode has no congestion control: upstream answered every NAK at once, at any rate. When the loss comes from a
bottleneck on the sending side (here a WireGuard peer whose serial send worker was pinned to a CPU already busy with
the NIC's interrupts), retransmissions add to the load that causes the loss, more is lost and more is asked for again.
A production headend sent 980 Mbit/s to one site, 67 % of it retransmissions, for 330 Mbit/s of channels, and the
storm came back by itself when the channels were restarted: it held at 40 channels and returned at 60.

- `send.go`: like libsrt's LiveCC (`SRTO_OHEADBW`, default 25), retransmissions may add at most `OverheadBW` percent
  of the measured input rate (`rate.estimatedInputBW`, updated every second). The budget is refilled on every `Tick`
  and holds one second of that rate, a quarter of a second of input by default, so a short outage is still repaired
  at once. A retransmission that does not fit waits in `wanted` and leaves on a later tick, as the budget refills, the
  oldest first (its time runs out first); it is counted in `SendStats.PktRetransCapped`. It used to wait for the next NAK,
  newest first: after 0.6 s without network the rest did not arrive within a delay of 1 s. No limit before the first input estimate or with `OverheadBW` 0 (tests).
- Tests: `retranscap_test.go`. With every packet NAK'd on every tick (1 MB/s input) the sender resent over 5 MB/s
  without the cap and 200-260 KB/s with it; a 200 ms outage is still resent in one NAK.

## A receiver's drops are the packets that never arrived

Upstream counted in `ReceiveStats.PktDrop` every packet the receiver threw away: copies of packets already in the
buffer, already acknowledged or already delivered. On a path that reorders, the receiver NAKs a packet that is only
late, the original arrives, then the retransmission does too, and that copy was a "drop". Production sites showed
drops equal to their retransmissions (about 0.03 %) with not one hole in the stream. Meanwhile the packets the
receiver really gave up on (periodicACK moving past a hole once the packets after it are due) were not counted at all.

- `receive.go`: copies count in the new `ReceiveStats.PktDuplicate`; `PktDrop` counts the missing packets of each
  hole that `periodicACK` moves past, once (a retransmission arriving afterwards is a copy). `PktBelated` is unchanged.
- Tests: `TestRecvDropOnlyWhatNeverArrived`. Upstream `TestRecvDropTooLate`, `TestRecvDropAlreadyACK` and
  `TestRecvDropAlreadyRecvNoACK` now expect `PktDuplicate` 1 and `PktDrop` 0; `insertlate_test.go` compares
  `PktDuplicate`.

## Fewer goroutines per connection

A CPU profile of a production headend (100 SRT outputs, ~12 cores busy) spent about 30 % in the Go scheduler and
another ~15 % in idle threads looking for work: every connection had a ticker goroutine (woken 100 times a second),
a goroutine that only moved written packets from a channel into `snd.Push`, and a goroutine that only moved received
packets from a channel into `handlePacket`.

- `tickhub.go`: the 10 ms tick of all connections runs on one goroutine per GOMAXPROCS (at most 32), each ticking
  its share of connections in turn. Shards start at different phases so their sends do not line up, stop when they
  have no connection, and drop a connection whose context ended even if nobody removed it.
- `connection.go`: `Write` calls `snd.Push` directly (it has its own lock); `push` handles the packet in the goroutine
  that read it from the socket. Each connection still sees its packets in order from one goroutine, and nothing in
  `handlePacket` blocks (read-queue deliveries drop when full, `close` runs its waiting part in a goroutine).
- Nodo's SRT output (`internal/media/srt.go`) does the same on its side: pacing, fan-out to the receivers and the
  hand-off to SRT run in the output's goroutine; there is no longer a queue and a goroutine per receiver.
- Load test (one process, sender and receiver sides, 100 outputs x 2 receivers x 4 Mbit/s on a 4-core VM): 2.07 to
  1.85 cores and about 15 % fewer context switches. The scheduler share is larger with more cores, so production
  should gain more; not measured there yet.

## Answer from the address the caller dialed

A listener on 0.0.0.0 or `::` answered from whatever source address the kernel picked by route. On a host with more
than one address that can differ from the one the caller dialed: a site reaching the headend's LAN address through
a WireGuard tunnel got answers from the headend's tunnel address, its connected socket dropped them, and the
handshake timed out ("server didn't respond").

- `srcaddr_linux.go`: the listener turns on `IP_PKTINFO` (IPv4 socket) or `IPV6_RECVPKTINFO` (dual stack, which also
  covers IPv4 peers), learns per peer the local address it sent to, and sends back with that address as source. The
  map is bounded (4096 peers, then starts over) and an address that fails to send is forgotten.
- Only for listeners bound to every address, on Linux, and not with `GOSRT_BATCH` (sendmmsg keeps the old behavior).
  Callers use connected sockets and were never affected.
- Test: `srcaddr_linux_test.go` listens on every address and dials 127.0.0.2 (the route back to 127.0.0.1 has source
  127.0.0.1). Without the change it fails with the same timeout.

## Larger receive buffer

SRT sockets used the kernel default receive buffer (net.core.rmem_default, about 208 KB) and a host with ~100
connections counted UDP receive-buffer drops, each one a NAK and a retransmission. `rcvbuf_linux.go` asks every
listener and caller socket for 4 MB with `SO_RCVBUFFORCE` (ignores net.core.rmem_max; needs root) and falls back to
`SO_RCVBUF`. It is a limit, not memory taken up front. Test: `rcvbuf_linux_test.go` (as root).

## A dial that fails leaves nothing behind

A headend whose sources were refusing the connection grew from 2.3 to 12.5 GB in a week, at about 2.7 failed dials
per second. Every rejected `Dial` left goroutines blocked for good: the connection timer was only stopped on success
and then wrote to `connChan`, which nobody read any more; the socket's reader wrote its last error to `doneChan` the
same way; and a handshake answered twice blocked the reader of a live connection.

- `dial.go`: `respond` gives `Dial` one answer and drops the rest without blocking, the timer is always stopped, both
  channels have room for their one value, and a handshake that arrives after the answer is ignored. A connection made
  just as `Dial` gave up is closed.
- Tests: `internal/media/srt_leak_test.go` (rejected, unanswered and ended connections, and a listener opened again).

## The handshake is repeated until it is answered

`Dial` sent each handshake packet once. One that was lost, or that arrived while the listener was opening its port again,
cost the whole connection timeout (3 s) and then the wait before the next try: a sender that connected again after a change
of its video was off the air for up to 18 s. Where the system told that nobody listened, the reader ended and no later
answer was heard either.

- `dial.go`: the last handshake sent goes out again every 250 ms until `Dial` has its answer, as libsrt does. The answer to
  a repeated induction is ignored, and the listener already ignores a repeated conclusion.
- Tests: `dial_repeat_test.go`.
