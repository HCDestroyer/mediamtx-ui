# Nodo Enlace

Sends a live stream by every network of a computer at once (cable, Wi-Fi, a phone or modem by USB, a satellite dish) to a
reception of Nodo («Recibir», kind «Varios enlaces»). It sits beside the program that streams: it takes that program's SRT
on `127.0.0.1:9710` and spreads the packets over the links with the SRTLA protocol. The operator's guide, in Spanish:
[docs/nodo-retransmision-guia.md](../../docs/nodo-retransmision-guia.md).

| Part | What it does |
|---|---|
| `../../agent/uplink` | The engine: finds the networks, measures each one, spreads, sends again what is lost. The agent's `srtla://` output uses it too |
| `link/` | Settings, the state for the page, the remote control of OBS (obs-websocket 5) and the page's API |
| `web/dist` | The page, built from `src/enlace` with `npm run build:enlace` |
| `main.go` | `nodo-enlace` opens the window (Windows); `serve` gives the page to this computer's browser; `run -to srtla://…` works without a page; `networks` lists what it sees |

```bash
npm run build:enlace                 # the page, after changing src/enlace
bash apps/enlace/build.sh 0.1.0      # dist/: the Windows installer and the Linux programs
```

Tests: `go test ./...` here, and `go test ./uplink ./internal/media` in `agent/`. The page: `e2e/enlace.e2e.cjs`.
