# Browser tests

Playwright scripts that drive the panel in Chromium. Each one prints `PASS`/`FAIL` lines and exits non-zero on a
failure. Playwright is not a dependency of the project: `npm i -D playwright && npx playwright install chromium`
(or point Playwright at an installed Chrome).

`node e2e/run.cjs [files…]` runs them one after the other with one line per test.

## Demo mode (no server needed)

Built panel served by `npm run build && npm run preview` (port 4173). The tests start the sample data from Rutas.

```bash
node e2e/run.cjs        # dashboard, auth, services, write, connections, play, preview, binaries, config, system,
                        # astra, audit, nodeconfig, restream, satellite, slate, softcam, switching, users
```

`NODO_URL` changes the address (default `http://127.0.0.1:4173/`).

## Against a real agent

Build the agent with the panel embedded (`scripts/build-agent.sh`). Each test expects a **fresh** agent: empty data
directory, test token. The token and password below are test values; never use them on a real server.

| Test | Agent | Run |
| --- | --- | --- |
| `embedded` | `NODO_TOKEN=tok123 nodo-agent -listen 127.0.0.1:9984 -data DIR -mediamtx-rtsp '' -mediamtx-api ''` | `NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/embedded.e2e.cjs` |
| `iptv` | same, then `node e2e/seed-services.mjs` | `NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/iptv.e2e.cjs` |
| `reseller` | same, without the seed | `NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/reseller.e2e.cjs` |
| `multicast` | same, then `node e2e/seed-services.mjs` | `NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/multicast.e2e.cjs` |
| `connections-agent` | started by the test | `NODO_AGENT_BIN=/path/to/nodo-agent node e2e/connections-agent.e2e.cjs` |
| `connect` | `node scripts/mock-mediamtx.mjs --user panel --pass secret`, `nodo-agent passwd -data DIR admin`, then `NODO_MEDIAMTX_API_USER=panel NODO_MEDIAMTX_API_PASS=secret NODO_TOKEN=tok nodo-agent -listen 127.0.0.1:9980 -data DIR` | `NODO_URL=http://127.0.0.1:9980/ NODO_ADMIN_PASSWORD=... node e2e/connect.e2e.cjs` |
| `radio` | started by the test (empty data, demo mode; radio port 18000): `go build -o nodo-radio ./cmd/nodo-radio`. With FFmpeg on the PATH it also checks the recordings, the public page, HLS and the waiting audios | `NODO_RADIO_BIN=/path/to/nodo-radio node e2e/radio.e2e.cjs` |
| `radio-connect` | the same program, started by the test: several booths and stations in «Cómo conectar», one just made too. `SHOTS=DIR` keeps pictures of the screens | `NODO_RADIO_BIN=/path/to/nodo-radio node e2e/radio-connect.e2e.cjs` |
| `tv-lock` | any agent with the TV web open (no subscriber needed) | `NODO_TV_URL=http://127.0.0.1:9985/tv/ node e2e/tv-lock.e2e.cjs` |
| `tv-radio` | a fresh TV agent and a short MPEG-TS file it can read: `NODO_TOKEN=tok123 nodo-tv -listen 127.0.0.1:9986 -data DIR`. Radio port 18010 and SRT 10890. Needs FFmpeg on the PATH | `NODO_URL=http://127.0.0.1:9986/ NODO_AGENT_TOKEN=tok123 NODO_TS=/tmp/channel.ts node e2e/tv-radio.e2e.cjs` |
| `booth` | Nodo Radio Cabina as its cloud booth, against a `radio` agent; both started by the test (ports 9988, 9989 and 18100). Build the booth in `apps/radio-encoder`: `go build -o nodo-radio-encoder .`. Needs FFmpeg on the PATH | `NODO_RADIO_BIN=/path/to/nodo-radio NODO_BOOTH_BIN=/path/to/nodo-radio-encoder node e2e/booth.e2e.cjs` |
| `real` | real MediaMTX and an FFmpeg stream: `scripts/real-e2e.sh` does it all | (run by the script) |

The listeners the iptv and multicast tests turn on (9985, 9986) bind to `127.0.0.1` on the agent's machine. With
the agent in WSL and the browser on Windows they are reached through WSL's localhost forwarding, which the tests wait
for. Multicast reception is checked only when the tests run on Linux.

## Helpers

`e2e/lib.cjs`: `section(page, name)` opens a part of a page the way the panel shows it at the current width (a tab
on phones and tablets, the sidebar's submenu on a desktop) and waits for it to draw; `reachable(url)` waits for a
listener the panel just started.
