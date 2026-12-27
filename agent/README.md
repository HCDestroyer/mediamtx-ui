# nodo-agent

Runs transport-stream **services** on a host, in the spirit of an Astra stream: one or more
inputs with automatic backup, a stabilizer that keeps the structure of the output fixed, and
outputs. The Nodo panel drives it through an HTTP API.

Only the Go standard library is used. FFmpeg is optional and acts purely as a protocol adapter
(`-c copy`), so it costs almost no CPU.

## What a service does

```
inputs ──► [active input] ──► stabilizer ──► outputs
 backup        │                 │
 failover      └─ PSI/PIDs       └─ fixed service id, PAT/PMT/SDT, PIDs and continuity counters
```

- **Stable structure.** Each output PID is fed by a *selector* (video; audio in `spa`; the second
  audio…), not by a PID number. When the source renumbers its streams or reorders its languages, or
  when the service fails over to another input, the output keeps the same service number, PIDs and
  tables, and its continuity counters stay unbroken. The PMT version only changes when the content
  of the output PMT changes.
- **Hot changes.** Editing the profile (PIDs, selectors, CBR) of a running service takes effect
  without restarting it.
- **Backup.** `active` mode watches every input; if the active one stays silent past its timeout the
  next one with data takes over, and the preferred one returns after it has been healthy for
  `returnDelaySec`. `manual` mode only switches on request. A switch marks a discontinuity on the clock.
- **Missing streams.** An output PID with no matching source stays listed in the PMT and sends no
  packets; the status says `missing` (or `fallback` when another stream of the same kind stands in).
- **CBR.** `cbrKbps` pads with null packets up to a constant bitrate.

## Addresses

`type://address#options`, options separated by `&`.

| Input | Notes |
| --- | --- |
| `udp://[iface@]group:port#pnr=100` | Multicast or unicast; `pnr` selects a program of an MPTS |
| `rtp://…` | RTP-wrapped MPEG-TS |
| `http://host/stream.ts` | MPEG-TS over HTTP (an `.m3u8` goes through FFmpeg) |
| `mediamtx://<path>` | A MediaMTX path, read over RTSP: **MediaMTX pulls any protocol** (SRT, HLS, RTMP, WebRTC…) |
| `srt://host:port#latency=200&passphrase=…` | **Native SRT** (no FFmpeg). Caller when there is a host, listener for `srt://@:port`; see below |
| `rtsp://`, `rtmp://` | Read through FFmpeg |
| `file:///path.ts#rate=4000` | Looped file at a constant rate, read from disk as it plays; the panel converts an uploaded video and writes this address (see "Videos in a loop") |

| Output | Notes |
| --- | --- |
| `udp://[iface@]group:port#ttl=32&pkt=7` | Multicast TTL and packets per datagram |
| `udp://…#delay=400` / `#no_sync` | The UDP output is paced by the stream's own clock (PCR) and delayed by `delay` ms (default 400, 50-5000), so a bursty source leaves at an even rate, like Astra's `sync`. `no_sync` sends packets as they arrive. A stream with no PCR is never held back |
| `udp://…#pace=0` / `#pace=1` | `pace=0` is the same as `no_sync`; `pace=1` is the default |
| `udp://…#rate=8000` | Paces at a fixed rate in kbps instead of following the PCR, e.g. the `cbrKbps` of the service. Without `rate`, a stream that has no PCR is paced at the rate it has been arriving at (after one second of measuring). The lag this can add is bounded (300 ms on top of `delay`), and a backlog that passes `delay` + 0.5 s is let out at once, so a wrong rate or a slow source clock never grows a queue or stalls the output |
| `udp://…#dscp=46` / `#tos=184` | Sets the IP type of service (DSCP 0-63, or the whole byte 0-255) of everything the output sends, so the network can prioritise it. Use one of the two |
| `srt://…#delay=400` / `#no_sync` | Same pacing for the native SRT output (listener or caller): a bursty source is smoothed before SRT sends it, so the receiver does not drop packets in the bursts. Default 400 ms, on top of the SRT `latency` |
| `rtp://…` | RTP payload type 33 |
| `mediamtx://<path>` | Publishes into MediaMTX **over SRT** (FFmpeg cannot publish AAC from MPEG-TS over RTSP), which then serves RTSP, RTMP, SRT, HLS and WebRTC and can forward to other servers |
| `srt://host:port#latency=200&passphrase=…` | **Native SRT**. As a listener (`srt://@:port`) it serves any number of receivers, each with its own copy |
| `rtmp://`, `rtmps://`, `rtsp://` | Published through FFmpeg |
| `file:///path.ts` | Diagnostics |

SRT options (after `#`, or FFmpeg-style `?query`): `mode` (`caller`/`listener`; default by host), `latency` in ms
(default 120; about 4× the round-trip time), `passphrase` (10–79 characters, enables AES), `pbkeylen` (16/24/32),
`streamid` (sent by a caller; a listener only accepts senders that present it), `timeout` in ms, and
`engine=ffmpeg` to keep the old FFmpeg path for one address. A wrong passphrase or an unencrypted peer is refused.

`mediamtx://` uses `-mediamtx-rtsp` (default `rtsp://127.0.0.1:8554`, for reading) and `-mediamtx-srt-port` (default 8890, for publishing), plus `-mediamtx-user` and `NODO_MEDIAMTX_PASS` when MediaMTX asks
for credentials. Credentials appear in the FFmpeg command line, so use a MediaMTX user that can only
publish and read.

## One binary, its own web server

Like Astra, the agent is a single file that serves the Nodo panel and the API on the same port, so
there is nothing else to host and no CORS or mixed-content issues between panel and agent.

The built panel is committed in `internal/web/dist`, so a plain `go build ./cmd/nodo-agent` already
produces the full installable (no Node needed). From a release tarball:

```bash
tar xzf nodo-agent_<version>_linux_amd64.tar.gz && cd nodo-agent_*/
sudo ./install.sh                 # installs /usr/bin/nodo-agent, registers service "nodo" on port 9980, starts it
```

or by hand:

```bash
sudo cp nodo-agent /usr/bin/nodo-agent
sudo nodo-agent init              # systemd service "nodo", port 9980, data in /etc/nodo/nodo
sudo systemctl enable --now nodo
sudo cat /etc/nodo/nodo/token     # API token, only needed for the first account
```

**Accounts.** The panel logs in with a username and password validated by the agent (PBKDF2-HMAC-SHA256,
sessions signed with a secret in the data directory, 12 h, kept across restarts; repeated failures from
one address are slowed down). There is no default `admin`/`admin`: the first account is created either from the panel
("Crear usuario" in the server form, which needs the API token) or on the host with
`sudo nodo-agent passwd <user>`, which also resets a forgotten password and takes effect without a restart.
The API token keeps working for scripts and cannot change a user's password.

Accounts, roles, two-factor data and ended sessions live in a small SQLite database, `nodo.db` (mode 0600, WAL,
pure Go driver, so the binary stays static), in the data directory; the signing secret stays in the `secret` file.
The first start after upgrading imports `users.json` and `revoked.json` once. Both files are left untouched as a
stale backup (so `nodo-agent rollback` still finds its accounts) and are never read again: accounts created or
changed afterwards exist only in `nodo.db`. Back up `nodo.db` (with its `-wal` file, or stop the agent first)
together with `secret`.

Maintainers: after changing `src/`, run `scripts/build-agent.sh` (rebuilds the panel into `dist/`, then the
binary; `--panel-only` skips the binary) and commit `agent/internal/web/dist`. `scripts/release.sh [version]`
writes the Linux amd64/arm64 tarballs and `SHA256SUMS` to `release/`. A test fails if the embedded panel is
missing or incomplete.

Open `http://<server>:9980`, add this server and fill in "Agente (opcional)" with `<server>:9980` and the
token. `nodo-agent init 9981 nodo2` adds a second, independent instance; `init -print` shows the unit
without installing it. To update: `sudo nodo-agent update` (checks the SHA-256, replaces the binary, saves the old binary as `nodo-agent.prev` and the state files in `<data>/backups/` (last 3 kept; the SQLite databases, `nodo.db` and `iptv.db`, are saved as consistent snapshots of any size, any other file over 8 MiB is left out), restarts the service and, if it does not stay running for ~30 s, goes back to the previous version by itself; `-check` only reports; `sudo nodo-agent rollback` undoes an update by hand) or re-run the installer. The checksum list comes from the same release, so it finds a damaged download but trusts the
server. `-base <url>` updates from your own mirror (same layout as the GitHub project); it must be https, or an address of
this machine: for a mirror over plain http add `-insecure-base`, knowing that whoever is on that network can replace the update.

**The unit of an existing node.** Updates and the installer never rewrite `/etc/systemd/system/<name>.service`, so a node
keeps the unit it was installed with. Newer units are more confined: `/usr`, `/boot` and `/etc` are read-only for the
agent, MediaMTX, FFmpeg and MediaMTX's hooks, except `/etc/nodo`. To move a node to the new unit:

```bash
systemctl cat nodo                                # see the port and flags in use, and any change of your own
sudo cp /etc/systemd/system/nodo.service /root/nodo.service.before
nodo-agent init -print 9980 nodo                  # what would be written: add the same -listen, -mediamtx-conf and -mediamtx-bin
sudo nodo-agent init 9980 nodo                    # with those same flags; accounts, services and token stay
sudo systemctl daemon-reload && sudo systemctl restart nodo   # cuts the node's outputs for a moment
```

To go back, copy the saved file over it, `daemon-reload` and restart. If MediaMTX records (or a hook writes) under `/etc` or
`/usr`, allow that directory with `sudo systemctl edit nodo`: `[Service]` and `ReadWritePaths=/etc/your-directory`.

**Database copies.** When an update changes the schema of the IPTV database (`iptv.db`), the agent first writes a
consistent copy next to it, `iptv.db.bak-v<N>` (mode 0600, `N` is the schema version it was taken at; the newest three
are kept). Each migration runs in one transaction, so a failed one leaves the database as it was. To go back to a copy:
`sudo nodo-agent restore-db` lists them, then `sudo systemctl stop nodo`, `sudo nodo-agent restore-db iptv.db.bak-v20` and
`sudo systemctl start nodo`. The database it replaces is kept as `iptv.db.before-restore`, and on the next start the
agent migrates the copy forward again (taking a new copy first). `restore-db` refuses while the service runs (`-force`
overrides) and refuses anything that is not a SQLite file.

To back up: `tar -Pzcf nodo-backup.tar.gz /usr/bin/nodo-agent /etc/nodo`.

## Run by hand

```bash
go build -o nodo-agent ./cmd/nodo-agent
./nodo-agent -listen 127.0.0.1:9980 -data /var/lib/nodo \
  -mediamtx-rtsp rtsp://127.0.0.1:8554 -mediamtx-user agent
```

The API token is created on first run in `<data>/token` (mode 0600) or taken from `NODO_TOKEN`.
It is never logged. Keep the API on localhost or behind a firewall/VPN; add `-tls-cert`/`-tls-key`
when it crosses a network.

## Additional MediaMTX configuration

MediaMTX reads one file and has no include directive, so the agent keeps your `mediamtx.yml` untouched and
owns a second, additional file (`<data>/mediamtx/overlay.yml`). It merges both into a third, generated file
(`<data>/mediamtx/mediamtx.yml`) and MediaMTX is started with that one: `mediamtx <data>/mediamtx/mediamtx.yml`
(MediaMTX reloads it by itself when it changes).

```bash
sudo nodo-agent init -mediamtx-conf /etc/mediamtx/mediamtx.yml -mediamtx-bin /usr/local/bin/mediamtx
```

- The overlay only holds what you add or change. Mappings merge key by key (one field of a path defined in your
  file can be overridden), lists and scalars replace, `null` removes a parameter or a whole path.
- Scalars and comments are copied as written (`yes` stays `yes`).
- A candidate is checked before anything changes: valid YAML, well-formed path names and, with `-mediamtx-bin`,
  `mediamtx --validate-conf`. If it fails, the API answers 422 with MediaMTX's message and the running
  file is not touched. One step of undo is kept; regenerating (start-up, after editing your file) never erases it.
- Channels created, edited or deleted from the panel are also written to the additional file (`PUT/PATCH/DELETE /api/v1/mediamtx/paths/<name>`), so they survive a MediaMTX restart. The live change goes first through MediaMTX's own API; a path that only exists in the additional file is dropped on delete, one defined in your file gets a `null` that removes it from the generated file.
- Verified against a real MediaMTX: its `--validate-conf` messages are what the API returns on 422, and a change of the generated file is
  picked up by MediaMTX's hot reload. Writes are spaced and coalesced because MediaMTX drops file changes that arrive within a second
  of its previous reload and restarts (closing the publisher of) any path whose settings differ from what is running.

## HTTP play (like Astra's "HTTP Play")

Any running service can be watched by its id with no output configured: `http://<agent>:<port>/play/<id>` streams its
stabilized MPEG-TS (`video/mp2t`), and `/play/playlist.m3u` lists the running, non-hidden services. A service may have
zero outputs and be seen only this way; `noPlay: true` hides one.

- **Off by default.** While disabled the `/play/` routes do not exist (404).
- **Access by address.** Ordered `allow`/`deny` rules over single IPs, CIDR ranges and named pools (`hotel: 192.168.10.0/24, 10.1.1.5`),
  IPv4 and IPv6; the first match wins, and `default` decides when nothing matches (so it can be an allow list or a block list).
  The address is the TCP peer: `X-Forwarded-For` is not trusted.
- **Access by user (optional).** `requireAuth` needs a token, sent as `?token=`, `Authorization: Bearer` or as the password of HTTP
  Basic (players that only know `user:pass@host`). Each user has a random token, which is what goes in their playlist; the password of a panel
  account never appears in a link. Tokens are stored in `play.json` (mode 0600).
- **Limits.** `maxViewers` (default 200); a viewer that falls about two seconds behind is disconnected instead of slowing the others.
- API: `GET/PUT /api/v1/play/config` (422 with the reason when invalid; nothing changes), `GET /api/v1/play/clients`.
- A viewer that joins mid-stream receives video from the next keyframe on, as with any MPEG-TS over HTTP.

## Host, network and hardware

`GET /api/v1/host` reports, from `/proc` and `/sys` only (no external tools): CPU and memory, per-interface rates and
errors over the last minute, UDP receive-buffer overflows (the usual cause of broken multicast), GPUs, DVB adapters and
TBS / Digital Devices cards (with or without driver), and kernel settings that matter for transport streams. An advisor
turns that into findings with a stable id, a level (`warn`, `info`, `ok`) and the numbers it saw; the panel writes the
explanation (why it matters and what to do). Rules: missing FFmpeg, low memory, small UDP buffer or packets lost,
interface errors, slow links, strict `rp_filter` with several NICs, CPU governor, GPU without a matching FFmpeg encoder,
DVB card without driver, DVB adapters without TSDuck/dvblast.

## Binaries and the MediaMTX process

The agent can install MediaMTX itself and, optionally, run it (needs `-mediamtx-conf`, so there is a generated file to run with):

- **Install.** `POST /api/v1/binaries/mediamtx/install {"version":"latest"|"v1.21.4"}` downloads the official
  `mediamtx_<tag>_linux_<amd64|arm64|armv7>.tar.gz`, checks its SHA-256 against the release's `checksums.sha256`,
  extracts only the `mediamtx` binary, and runs `mediamtx --version` to make sure it works here and is the version asked for.
  Nothing is installed if any step fails. The checksum list comes from the same release, so it detects corruption and
  partial downloads but trusts the server; `-mediamtx-release-url` points the agent at your own mirror (same layout as the GitHub project: `/releases/latest`, `/releases/download/<tag>/...`) if that is not enough or the host is offline.
- **Versions side by side** in `<data>/bin/mediamtx/versions/<tag>/`, selected through an atomically replaced `current` link.
  Switching back is one call; the version in use cannot be deleted.
- **Run it.** `POST /api/v1/mediamtx/process/{start|stop|restart}` runs `current/mediamtx <data>/mediamtx/mediamtx.yml`
  as a child of the agent in its own process group, restarts it with backoff if it dies, keeps its last 500 output lines
  (`GET /api/v1/mediamtx/process`), and remembers whether it should be running. Switching versions restarts it on the new one.
  Configuration changes need no restart: MediaMTX reloads the file itself.
- **Trade-off.** MediaMTX is a child of the agent, so restarting the agent restarts MediaMTX. If you prefer to keep
  your own systemd unit for MediaMTX, simply never press start: the manager and the additional file work without it.
- `GET /api/v1/binaries` also reports FFmpeg, TSDuck (`tsp`) and dvblast: found, path and version.
- Verified against the real GitHub release and MediaMTX v1.21.4 (`scripts/real-e2e.sh`); the unit tests use a stand-in release server.
  `latest` follows GitHub's `/releases/latest` redirect, which some proxies block (403): give an explicit version then.

## API

All `/api/v1` routes except `auth/status`, `auth/login` and `auth/setup` need `Authorization: Bearer <session or API token>`.

| Route | |
| --- | --- |
| `GET /api/v1/auth/status` | public: `{agent, accounts, setup}` |
| `POST /api/v1/auth/setup` · `login` · `password` | first account (API token), login, change password |
| `GET/PUT /api/v1/mediamtx/config` | state of the files / validate and apply `{overlay}` (422 + reason when invalid) |
| `PUT/PATCH/DELETE /api/v1/mediamtx/paths/<name>` | keep one path in the additional file (`{conf}`) |
| `POST /api/v1/mediamtx/validate` · `undo` | check a candidate without saving / back one step |
| `GET /api/v1/binaries` · `/binaries/mediamtx/latest` | versions, tools found / newest release |
| `POST /api/v1/binaries/mediamtx/install` · `use` · `DELETE /binaries/mediamtx/<tag>` | install, select, remove a version |
| `GET /api/v1/mediamtx/process` · `POST /mediamtx/process/{start,stop,restart}` | run MediaMTX from the agent |
| `GET/PUT /api/v1/play/config` · `GET /play/clients` | HTTP play access config / connected viewers |
| `GET /play/<id>` · `/play/playlist.m3u` | watch a service / M3U playlist (public routes, gated by the play rules) |
| `GET /api/v1/host` | resources, network, hardware and recommendations |
| `GET /api/v1/info` | version, FFmpeg found |
| `GET /api/v1/services` | every service with its status |
| `POST /api/v1/services` | create (the id is derived from the name when omitted) |
| `GET/PUT/DELETE /api/v1/services/{id}` | read, replace, delete |
| `POST /api/v1/services/{id}/enable` · `/disable` | start / stop |
| `POST /api/v1/services/{id}/switch` | `{"input": 1}` (0-based) |
| `POST /api/v1/services/{id}/release` | after a manual `switch`, hand the service back to the backup policy |
| `GET/PUT /api/v1/slate` | waiting screen: the agent-wide default, the uploaded pictures and whether FFmpeg can build it / save the default (admin) |
| `POST /api/v1/slate/images` · `GET`/`DELETE /slate/images/{id}` | upload a PNG/JPEG as `{"data": "<base64>"}` or take a converted video with `{"video": "<id>"}`, read it back as `{contentType, data}`, delete it |
| `GET/POST /api/v1/videos` · `DELETE /videos/{id}` | videos in a loop: the list `{videos, available, error, maxBytes, freeMB}` / announce one with `{name, quality, size, maxSec}` / delete it (409 while a service plays it) |
| `PUT /api/v1/videos/{id}/data?offset=N` · `GET /videos/{id}/poster` | the raw bytes of the next piece, at most 16 MB (409 when it does not follow the last one: read `received` and go on from there) / its picture as `{contentType, data}` |
| `GET /api/v1/config/export?secrets=1\|0` | the whole node as one JSON file (admin); secrets included unless `secrets=0` |
| `POST /api/v1/config/import?mode=merge\|replace&dryRun=1&confirm=1` | apply (or check) such a file (admin) |

```json
{
  "name": "Deportes HD", "enabled": true,
  "inputs": [{"url": "udp://eth0@239.255.1.1:1234#pnr=100", "timeoutSec": 5}, {"url": "mediamtx://respaldo"}],
  "backup": {"mode": "active", "returnDelaySec": 30},
  "profile": {"serviceId": 100, "pmtPid": 4096, "name": "Deportes HD", "provider": "Nodo", "cbrKbps": 4000,
    "streams": [
      {"pid": 256, "kind": "video"},
      {"pid": 257, "kind": "audio", "lang": "spa", "fallbackAny": true},
      {"pid": 258, "kind": "audio", "lang": "eng", "outLang": "eng"}]},
  "outputs": [{"url": "udp://239.255.10.1:1234#ttl=32"}, {"url": "mediamtx://deportes"}]
}
```

Services are saved in `<data>/services.json`, written atomically.

### Auditing connections

Each SRT input and output reports its live peers in `link.conns` of `GET /api/v1/services` (remote address, connect time, rate, RTT, loss). HTTP Play viewers are listed by `GET /api/v1/play/clients`. The panel's Connections page merges both under "Conexiones de los canales". Refused SRT attempts (address, reason, count; last hour, at most 32 entries per link) are in `link.rejected`. The SRT stream id is never exposed, because it may carry credentials.

### SRT link health: recent windows and diagnosis

`lost`, `retransmitted` and `dropped` are totals since the connection began, so a link that was clean for hours hides a problem that started five minutes ago, and a bad spell keeps showing long after it ended. `lossPct` (in `link` and in each `link.conns[]`) is therefore the share over the **last 60 seconds** (it was the total until 0.5.37; only in the first second of a connection is it still the total). Every second the agent samples each SRT peer (one goroutine per input/output, stopped with its last connection; a 5-minute ring of per-second deltas, about 13 KB per peer) and reports the recent picture next to the totals. New fields (all optional, the old ones are unchanged):

- `win10`, `win60` (in `link` and in each `link.conns[]`): `{lossPct, retransPct, droppedPkts, droppedPct, pkts}` over the last 10 and 60 seconds.
- Per peer: `latencyMs` (negotiated delivery delay of that direction), `bufferMs`, `flight`, `capacityMbps`, `rttJitterMs`, `history` (up to 60 buckets of 5 s, oldest first: `{lossPct, dropped, mbps, rttMs}`) and `findings`.
- `link.latencyMs` is the lowest latency among the peers and `link.findings` the worst finding per code.
- `findings[]` is `{code, severity: info|warn|bad, params}`. Codes: `latency-low`, `bandwidth-tight`, `drops-continuous`, `loss-burst`, `rtt-unstable`, `healthy`. The panel translates the code; `params` carry the numbers.

What the counters mean:

- **lost**: packets the receiver noticed missing. It asks for them again (NAK). Some loss on a long path is normal.
- **retransmitted**: packets sent again because of those requests. This is the ARQ working.
- **dropped**: packets SRT gave up on because they could not arrive within the latency. This is the real damage: the stream has a hole and downstream equipment reports continuity errors. A link with loss but no drops is healthy; drops are what to fix. On a receiver it counts only packets that never arrived: until 0.5.37 it also counted copies of packets that had arrived (the retransmission of a packet that was only late), so a path that reorders showed drops equal to its retransmissions while nothing was missing.

Rule of thumb: configure a latency of at least **4 times the RTT** (more on lossy paths). Each retransmission needs about one RTT, so with less than 4 RTT a lost packet gets too few attempts and turns into a drop. `latency-low` fires below that. The other rules: `bandwidth-tight` above 80 % of the estimated link capacity (bad above 95 %), `drops-continuous` when drops appear in 3 or more of the last 12 five-second buckets, `loss-burst` for loss of 1 % or more in a bucket with no drops (recovered), `rtt-unstable` when the one-minute RTT deviation exceeds max(10 ms, half the RTT).

## Backup, migration and replication (whole-node JSON)

`GET /api/v1/config/export` (panel: Ajustes → "Configuración del agente" → Exportar) writes everything the node keeps as one
`nodo-config` document: services, HTTP Play (pools, rules, users), satellite receivers, card servers and accounts.
`POST /api/v1/config/import` (panel: Importar) loads it into the same node or another one, so a node can be backed up,
moved or replicated and the copy accepts the same logins. Both are administrator only.

- **With secrets (default, `secrets=1`)** the file is a complete copy: password *hashes* of the accounts (never the
  passwords) with their roles, two-factor secrets and recovery-code hashes, softcam passwords and DES keys, SRT
  passphrases and tokens/cookies/headers inside addresses, and the Play user tokens. The document says
  `"containsSecrets": true`. Treat it like a key: whoever has it can log in as your users. Every export is written to
  the history (who and whether it carried secrets, never the values).
- **Without secrets (`secrets=0`)** nothing secret is in the file: address secrets become `***` (the same text
  `media.Redact` shows in logs), card servers have no password, Play users have no token, accounts have only name, role
  and state. When such a file is imported the node keeps the secrets it already has (merge or replace); what it does not
  have stays empty and is reported as a warning: services whose addresses lost credentials are imported disabled (or
  skipped if they cannot be valid without them), card servers without a password are skipped, new Play users get a new
  token and new accounts get a password nobody knows until you set one (`nodo-agent passwd`, or reset it from Users).
- The signing secret of the sessions and the API token are **never** exported; sessions are not copied.
- `mode=merge` (default) adds and updates by id/name and never deletes. `mode=replace` makes the node equal to the file
  for the sections the file has (services missing from the file are stopped and removed) and needs `confirm=1`. Your own
  account is never changed or removed by an import and a file that would leave no enabled administrator is refused.
- The whole file is validated first with the same validators the normal API uses; with any error nothing is written
  (`dryRun=1` shows the report and never writes). The report has `created/updated/skipped/removed/warnings/errors` per
  section. Receivers are created before the services that read them; services are saved in one step and started or
  restarted according to their `enabled` flag.

## Preview in the panel

`POST /api/v1/services/{id}/preview` starts a preview of a running service and answers `{"playlist": …}` once the
first segment exists (about 2 s); `GET /api/v1/services/{id}/preview/index.m3u8` and its `segN.ts` files serve it,
`DELETE` ends it. The browser cannot play MPEG-2 or AC-3/MP2, so FFmpeg turns one subscription of the service into
360p H.264/AAC HLS (about 0.5 core) in `<data>/preview`, only while somebody is watching: it stops 20 s after the last
request for a file (the panel stops it at once when its window closes) and after 30 minutes at most. At most 3
previews run at the same time; the answer is 429 beyond that, 409 when the service is stopped, 501 without FFmpeg.
The routes need the same credentials as the rest of the API.

## Test

```bash
go test -race ./...
```

Several tests generate real transport streams with FFmpeg (skipped when it is missing): two sources
with different PIDs and language order, failing and returning, while a downstream analyzer checks
that the output structure and continuity never change.

## Importing from Astra

`POST /api/v1/services/import/astra?dryRun=1&enable=0` takes an Astra JSON export (the `make_stream` list) and converts
every single-program stream: inputs and outputs keep their `udp://…#options` address, `set_pnr`/`pnr`, the provider and
service name, the `map` PIDs, `cbr` (Mbit/s, moved to the profile) and the backup type and return delay. MPTS streams,
addresses this agent cannot run (DVB, for example) and options with no equivalent are reported per stream, and a
service whose id exists is skipped, never overwritten. `dryRun=1` only reports. Imported services are created
**stopped** unless `enable=1` (and the stream is enabled in Astra), because two senders on one multicast address
corrupt each other. The panel has the same flow under *Servicios → Importar de Astra*.

## Not done yet

Several roles/users with different permissions, a change-password screen in the panel (the API route exists), passive backup mode, DVB input (TBS cards), SDT/NIT for multi-service output, a slate (screensaver)
for missing streams, SRT without FFmpeg.

## Softcam (descrambling)

Services marked "Descifrar con softcam" read the CA descriptors of their program, send every new ECM to the card
servers configured in the panel (Softcam page, admin only) over **newcamd** and remove the DVB-CSA scrambling with the
control words that come back. Several servers can be listed: they are tried in order. The password and the 14-byte DES
key are stored only in `<data>/softcam.json` (mode 0600) and the API never returns them. Until the first control word
arrives, scrambled packets are dropped instead of being forwarded.

`internal/csa` is a Go port of libdvbcsa (GPL-2.0-or-later) and is checked against its output; keep that in mind when
distributing binaries.

Performance: the stream cipher is bit-sliced (64 packets at once, the same technique as libdvbcsa's `bs` code) and
the block cipher decrypts four blocks side by side. Measured with `go test -bench Decrypt ./internal/csa` on a 2.1 GHz
Xeon: about 365 Mbps per CPU core in batches of 64 packets (the scalar path is about 60 Mbps and is only used for
packets with an adaptation field). Small chunks (a UDP datagram carries 7 packets) batch less well, so expect roughly
150-250 Mbps per core in practice. Every service runs on its own goroutine, so scrambled services spread over the cores.

## Passthrough (no restructuring)

A service with `"passthrough": true` forwards the stream as it arrives: no PID mapping, no regenerated PAT/PMT, no
continuity counters, no constant bitrate, so it needs no profile and uses a fraction of the CPU. Use it for sources that
are already stable, such as the UDP output of another stabilizer (Astra) that goes to SRT or HTTP. Backup inputs still
work, but the switch is not seamless. In the panel: service editor, or the "Pasar tal cual" switch of the Astra import.


## User-Agent for HTTP/HLS sources

HTTP(S) and HLS inputs are sent a browser-like `User-Agent` because many CDNs refuse FFmpeg's own. Change it for every source with `-user-agent "Nodo/1.0"` (or `NODO_USER_AGENT`), or for one source with `#ua=` in its address, which wins.

## Continuity buffer

`bufferMs` on a service (the panel asks for seconds, 1 to 30) delays the stream by about that long and plays it back at the rate it has been arriving. A source that stalls for less than the buffer (an HLS playlist fetched again, a reconnect) never reaches the outputs; the buffer refills when data returns. Every input keeps its own buffer, so a backup is already full when a failover happens. If a stall is longer than the buffer it empties, the status counts an underrun, and the output goes back to what it did before (PSI, and null padding with a constant bitrate). The playback rate is the measured delivery rate (silent seconds excluded, so an outage does not slow it down afterwards) with at most 0.5 % of correction; PCR values are not rewritten. With `cbrKbps` set the output is padded to exactly that rate whatever the buffer does, which is what a modulator wants; tests check it stays within a few percent through a 1.5 s stall. Set the input timeout at or above the buffer length so a short stall does not cause a failover. It is off by default; it costs one extra copy of the stream per buffered input.

## Waiting screen (slate)

Off unless someone turns it on. When every input of a service has been down for a while the service plays a looping picture instead of going silent, and goes back to the real signal when an input is steady again. It is a hidden last input: the stabilizer maps its video and audio onto the service's own PIDs like any backup, so the outputs keep their structure and continuity counters (a test checks zero continuity errors across the switches). It never counts as a source: it is not in the inputs list, the connection views or the quality check.

- **Settings.** `slate` on a service: `mode` `"inherit"` (default; follow the agent-wide setting, which is off), `"on"` (its own `text`, `image`, `afterSec`) or `"off"`. The agent-wide default is `GET/PUT /api/v1/slate` (admin; panel: Ajustes → Pantalla de espera), saved in `<data>/slate.json`. `afterSec` is 3 to 300, default 10. The text is up to 60 characters, shown under the channel name (default "Sin señal"). Changing the slate of a running service, or the default, takes effect live: no restart.
- **When it enters.** Only when no real input has a stream at all (a degraded stream still counts: the least bad beats the picture), `afterSec` after the last one was declared down (so the total is the input timeout plus `afterSec`), and, with a continuity buffer, after the buffer has played out. At start-up, if nothing ever arrives, `afterSec` counts from the start. It never enters while an input delivers a program.
- **When it leaves.** When the best real input has been steady for the backup's return delay, limited to 3 to 10 s. It is a failback the service does by itself, also in manual backup mode: a manual `switch` can only choose real inputs.
- **Content.** Either a card (dark background, channel name and text, drawn with FFmpeg's `drawtext` and a font found on the host; without drawtext or a font it is a plain colour card, and the status says so) or an uploaded PNG/JPEG (checked by its bytes, at most 2 MB and 1920×1080, 16×16 minimum, scaled to 1280×720 with bars). The picture is not used for anything but the clip.
- **How it is built.** Once, off the streaming path, by `ffmpeg`: a 10 s 1280×720 25 fps H.264 (libx264 main, about 500 kbps, a keyframe per second) with silent MP2 audio (AAC when the build has no MP2), muxed as MPEG-TS and cached in `<data>/slates/<hash>.ts` (the hash covers name, text and picture; clips unused for two weeks are removed at start-up). Pictures are in `<data>/slates/<id>.png|jpg`, at most 24, and one used by a service or the default cannot be deleted. It needs `libx264`; FFmpeg 3.4 (Ubuntu 18.04) has it. If the clip cannot be built (no FFmpeg, no encoder) the service is unaffected and its status shows `slate.error`; a failure is not retried more than every 30 s. The clip loops at its own rate with the clock discontinuity flagged at the loop point.
- **Status and history.** `status.slate` is `{ready, active, since, reason, afterSec, note, error}` and is present only when the service has a slate; while it is on air `activeInput` is -1. Entering ("Pantalla de espera activa: …") and leaving ("Pantalla de espera terminada; …") are in the service events and the audit history.
- **Not covered.** Passthrough services cannot have one (their structure cannot change). The export/import bundle carries each service's own `slate` settings but not the agent-wide default nor the pictures; a service that names a picture the node does not have shows the plain card and says so.

## Videos in a loop

The input `file://` needs an MPEG-TS at a constant rate. The panel takes any common video (MP4, MOV, MKV, AVI, WMV, FLV, MPEG, TS…) and the agent makes one of it with `ffmpeg`: H.264 and AAC (MP2 when the build has no AAC), constant frame rate, a silent track when it has no sound.

- **Weight.** `quality` is `light` (480p, about 1.2 Mb/s in all), `normal` (720p, 2.4) or `high` (1080p, 5.3). They are maximums: a video is never enlarged, and one that was already lighter keeps about its own rate. `maxSec` keeps only the beginning.
- **Upload.** In pieces, up to 8 GB; a cut costs only the last piece. One that nobody continues for 2 hours is dropped. At most 60 videos, and 1 GB of the disk is always left free.
- **Conversion.** One at a time, with the lowest priority (`nice`). After a restart it starts again. The original is deleted when it ends. A failed one says why: `no-video`, `unreadable`, `no-space` or `interrupted`.
- **Files.** `<data>/videos/<id>.ts` and its picture. They are not part of the configuration export.

## Automatic constant bitrate

Modulators have no per-channel rate to set, so a service can ask the agent to choose it (`profile.cbrAuto`, the "Calcular la tasa constante automáticamente" switch; `cbrKbps` must be empty). The agent measures the payload rate each second, takes the peak of the last minute, and pads with null packets to 15 % above it, in steps of 50 kbps. The first 10 s with data are spent measuring (no padding). The rate goes up as soon as the stream needs it (at most every 5 s unless the stream is about to exceed it) and comes down only when the wanted rate has stayed below 85 % of the assigned one for 5 minutes, because every change is a change of rate for the device downstream. The assigned rate shows in the service status (`cbrKbps`) and is not stored: it is measured again after a restart.

## HLS and HTTP request options

Extra address options for `http(s)://…m3u8` inputs (read through FFmpeg), after `#`, separated by `&`:

| Option | Meaning |
| --- | --- |
| `variant=best` / `worst` / `720` / `<=720` | The agent reads the master playlist itself and hands FFmpeg the chosen rendition: highest or lowest bandwidth, or the best one not taller than that height (if all are taller, the smallest). |
| `referer=<url>` | Sends a `Referer` header. |
| `cookies=<a=b; c=d>` | Sends a `Cookie` header. |
| `headers=<Name: value\|Name: value>` | Sends more headers, separated by `\|`. `Host`, `Content-Length`, `Transfer-Encoding` and `Connection` cannot be set. |

Values can be percent-encoded (`%26` for `&`, `%7C` for `\|`, `%23` for `#`) and are decoded before use. Control characters (after decoding) are refused, so a value can never add a header line; each value is limited to 2048 characters. Headers go to the playlist and to every segment request.

`variant` never makes an input fail: if the master playlist cannot be fetched, is not a master, or the chosen rendition takes its audio from a separate playlist (`EXT-X-MEDIA` with a URI, which a plain media URL would lose), the original URL is used as it is. The master is read again every time the input starts, so a changing master is followed after each restart. The agent's own request uses the same User-Agent and headers, a 8 s timeout, a 1 MiB limit, and drops the custom headers when a redirect leaves the host.

`referer`, `cookies` and `headers` usually carry tokens, so their values are hidden (`***`) in the status, events, errors and logs, like `passphrase` and signed-URL tokens.

## Failover by quality

By default a backup input takes over only when the active one stops delivering data. A service with `qualityFailover` (the "Cambiar de entrada también por mala calidad" switch, off by default) also treats an input that keeps sending a broken stream as failed. Every input is judged continuously, the backups included, from its own packets:

| Problem | Threshold (constants in `service/quality.go`) |
|---|---|
| continuity errors | 30 in 10 s |
| no PCR on the PCR PID while data flows | 5 s |
| PCR jumps (backwards or more than 1 s forward, without the discontinuity flag) | 3 in 10 s |
| data flows but nothing on the video and audio PIDs | 5 s |

A degraded input counts as down for the backup policy, but the service only moves to an input that is clean: if every input is degraded it stays where it is (it never alternates between bad inputs), and if the active input is gone while all others are degraded it takes the least bad one. A degraded input is clean again after 10 s without any problem; with the "return to the main input" mode it then goes back after the usual delay. The history says why an input was marked (`Entrada 1: calidad degradada: 39 errores de continuidad en 10 s…`) and when it recovered, and the status of each input has `quality: {state, reason}`. A very short looping file (under about 30 s) restarts its clock on every loop and can be flagged on each pass.

## Several inputs: what an input lacks, PID map, event input

**PIDs never need to match.** The stabilizer rewrites every input PID to the output's, so a source
that numbers or orders its streams differently is fine. What matters is whether a stream is really
*absent* from an input (no audio in `spa`, no video).

- **What each input lacks.** Every input (not only the active one) reports `compat` in the status:
  `state` is `ok` (it carries every stream the output asks for), `missing` (some are absent; `missing`
  lists them and their output PIDs stay empty), `empty` (nothing can feed the output) or `unknown` (no
  program seen yet), plus `map` (which input PID feeds which output PID) and `fed`. The panel shows a
  "Faltan pistas" chip with the list ("Falta audio spa: el PID 257 saldría vacío").
- **A soft preference, never a veto.** Between inputs that are otherwise usable (up, with a program,
  clean), the one that lacks fewer streams is chosen, then an open event input, then the list order; an
  input that lacks streams is still used when it is all there is. In `active` mode the service also
  moves to a better-fitting input after the return delay. When the chosen input lacks streams the event
  log says which, without addresses.
- **Per-input PID map** (`inputs[].map`, off by default, "Avanzado" in the editor): for an input that
  lacks a stream the profile's selectors look for, point an output PID at a specific stream:
  `{"outPid":257,"inPid":2001}` or `{"outPid":258,"lang":"deu","index":0}` (`kind` defaults to the
  output stream's). One rule per output PID, validated against the profile, not used in passthrough.
  Streams with a rule are assigned first. A rule may also carry `outLang` (below); a rule with only
  `outLang` (`{"outPid":258,"outLang":"deu"}`) leaves the choice of stream to the profile.
- **Audio language of the output** (`profile.streams[].outLang`, `inputs[].map[].outLang`): the
  language the output PMT announces for that PID, whatever the source says. A 3-letter ISO 639-2 code
  in lowercase (`spa`, `eng`, `por`, `und`…), `"none"` to announce no language, or absent to follow the
  source. The agent rewrites only the ISO 639 descriptor (one entry, keeping the source's audio type)
  and keeps every other descriptor. Order: the active input's rule, then the profile, then the source;
  when nothing is chosen and the source names no language, the selector's `lang` is announced (for a
  stream with descriptors of its own too, such as AC-3). The status `mapping[]` reports `lang` (what
  the output announces) and `srcLang` (what the source gives, absent when it gives none), so the editor
  can show "the source says eng". Changing `outLang` in the profile applies without restarting the
  service and bumps the PMT version. **Passthrough services** do not rebuild the PMT, so they cannot
  change it: `outLang` in the profile is ignored there (the profile is not used at all) and a map rule
  is refused, as any map; the editor disables the option and says why. Rewriting the descriptor in the
  forwarded PMT would mean parsing, editing and re-signing every PMT section of a stream that is
  forwarded untouched on purpose, which goes against what passthrough is for.
- **Event ("en vivo") input** (`inputs[].live`, off by default): a transmission signal that bypasses
  the normal rules. `{"enabled":true,"from":"2026-05-01T20:00:00Z","to":"…","takeAfterSec":2,"holdSec":5}`.
  As soon as it is up, delivers a program and its flow has been clean for `takeAfterSec` (0-30,
  default 2; not the backup return delay), it takes the channel whatever its list position and
  whatever the backup mode (`active` or `manual`). It overrides every automatic rule (priority,
  failback delay, quality preference). An operator's manual choice still wins until **Soltar**
  (`POST /api/v1/services/{id}/release`, `pinned` in the status). `from`/`to` are optional: no window
  is always armed; outside it the input is never taken by itself and is no backup either. When the
  window closes or its flow drops it stays `holdSec` more seconds (0-3600, default 5) so a flaky link
  does not make the channel flap, then the normal order returns; a degraded stream leaves at once. What
  it lacks of the output is only reported, never a reason to wait. Its absence is not a fault: with no
  flow it shows "En espera de señal", writes no "sin datos" events (only "llegó señal" and "terminó la
  señal"), and does not count as a problem. A live input is always kept warm (it has to be detected the
  moment flow appears), so it is exempt from any future tepid/cold standby mode of other inputs.
- **Manual choice.** "Usar esta" holds until that input fails; `Soltar` hands the service back to the
  backup policy. Both travel in the configuration export/import (`map`, `live`).

## Monitoring

`GET /healthz` answers `ok` without credentials (for load balancers and systemd checks). `GET /metrics` serves the
services in the Prometheus text format (state, uptime, output kbit/s, viewers, per-input and per-output status, CC errors,
dropped batches, buffer fill and underruns); it needs the same credentials as the rest of the API (bearer token or HTTP Basic).
