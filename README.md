# Nodo

Control panel for one or more [MediaMTX](https://mediamtx.org) servers, plus an agent (one binary with the panel
built in) that runs stable transport-stream services, manages the MediaMTX configuration and versions, and reports on the
machine. One React codebase builds the web panel and the Android APK (Capacitor).

The project was first called "MediaMTX Panel"; the repository name still reflects that.

Target MediaMTX version: **v1.21.4** (the panel reads `GET /v3/info` and adapts
route and field names to older servers).

## Quick start (Linux server)

One line installs the agent (the panel is inside it), downloads MediaMTX, creates an `admin` account and starts the service:

```bash
curl -fsSL https://raw.githubusercontent.com/HCDestroyer/mediamtx-ui/main/scripts/get.sh | sudo bash
```

On a terminal it asks which edition to install: **Full** (everything, the default), **TV** (IPTV for hotels and FTTH:
subscribers, Xtream/M3U, multicast plan, udpxy gateway), **Site** (the core alone) or **Radio** (Nodo Radio: stations,
booths and listeners, without TV; [guide in Spanish](docs/nodo-radio-guia.md)). Full, TV and Site also
send channels to video platforms ([guide in Spanish](docs/nodo-retransmision-guia.md)). Without a terminal, or to skip the
question, set it: `curl -fsSL …/get.sh | sudo NODO_EDITION=tv bash`.

It downloads the latest release for your machine (amd64 or arm64), **checks its SHA-256 and installs nothing if it does not match**,
and prints the address, the username and a random password (shown once). Then:

1. Open `http://<server>:9980`.
2. Choose **Conectar este equipo** and sign in with that account. MediaMTX is reached *through the agent*: one address and one
   login, and MediaMTX's own API stays on `127.0.0.1`.
3. Create services (stabilized MPEG-TS with failover), channels, play lists, and manage MediaMTX versions from the panel.

| | |
| --- | --- |
| Upgrade | run the same command again; it keeps your accounts, services and configuration |
| Pick a version / port / name | `... \| sudo NODO_VERSION=v0.1.1 bash -s -- 9980 nodo` |
| Forgot the password | `sudo nodo-agent passwd admin` |
| Go back to the database copy an update took | `sudo nodo-agent restore-db` (lists them; stop the service first) |
| Restart | `sudo nodo-agent restart` (or `sudo systemctl restart nodo`) |
| Status and logs | `systemctl status nodo` and `journalctl -u nodo -f` |
| Every command | `nodo-agent help` |
| Uninstall | `sudo nodo-agent uninstall` (add `-purge` to delete your data too) |

You can also download a release tarball and run its `install.sh`. See [agent/README.md](agent/README.md) for every option.

## Status

| Phase | Scope | State |
| --- | --- | --- |
| 1 | Scaffold, responsive layout, theme, server store, endpoint resolver | done |
| 2 | Dashboard, channel list and detail, copy URLs, demo mode, panel login | done |
| 3 | Path editor, transcode wizard, native `forward` multistream, delete, YAML export | done |
| 4a | Host agent (Go): stable services, PID/language mapping, backup inputs | done |
| 4b | Panel screen "Servicios" (list, editor, manual switch) with demo agent | done |
| 4c | Agent: `mediamtx.yml` editing with validation, binaries, hardware, network | |
| 5 | Connections + kick, WHEP/HLS preview | done |
| 6 | Android APK (Capacitor 7): native HTTP, biometric unlock, share sheet | code done, APK not built yet (see Android) |

## Develop

```bash
npm install
npm run dev          # http://localhost:5173
npm run typecheck
npm test
npm run build        # outputs dist/
npm run preview      # serve dist/ on :4173, needed by the browser tests
npm run e2e          # browser tests in demo mode; needs Playwright and `npm run preview` running (see e2e/README.md)
```

The browser tests in `e2e/` use [Playwright](https://playwright.dev), which is not a
dependency of the project: install it (`npm i -D playwright && npx playwright install chromium`)
before running them.

A stand-in for the Control API is included so the panel can be tried without a
server:

```bash
node scripts/mock-mediamtx.mjs --port 9997 --user panel --pass secret
```

Then add a server in the panel with endpoint `127.0.0.1:9997`. Or use the **demo server**
(button on the empty Channels screen): it runs on an in-memory simulator and needs no network.

## Conventions

- All code, identifiers, comments and commits are in English. The UI is in
  Spanish and every string lives in `src/i18n/es.ts`.
- UI uses HeroUI v3 components only (`@heroui/react`, `@heroui/styles`), Tailwind v4.
- Network access goes through `src/core/http.ts` so the Android build can swap in
  a native transport without touching the rest of the app.
- Initial bundle budget: under 250 KB gzip. Secondary screens are lazy-loaded.

## Layout

```
src/core/        types, HTTP transport, endpoint resolver, server import/export
src/store/       zustand stores: servers, preferences, connection state
src/components/  app shell, sidebar, bottom tabs, header, shared widgets
src/pages/       one file per screen (lazy-loaded except Channels)
src/i18n/        UI strings
scripts/         development helpers
```

## Changing a server's configuration

- Everything goes through the Control API (`/v3/config/paths/*`): create, edit, delete,
  the transcode wizard and the multistream destinations. Changes are live but **not**
  written to `mediamtx.yml`; the panel shows a banner and **Export YAML** produces the
  `paths:` section (only values that differ from the defaults; credentials masked on
  screen, real in the copy/download).
- Hook names depend on the server: v1.21 uses `runOnOnline`/`runOnOnlineRestart` and
  deprecates `runOnReady`. The panel reads `/v3/config/path-defaults/get` and uses the
  right pair.
- The transcode wizard sets that hook on the origin and creates `<origin>_<height>` as a
  publisher path. FFmpeg must exist on the MediaMTX host; the audio map is optional
  (`0:a:0?`) so channels without audio still work.
- Multistream uses MediaMTX's native `forward` list (stream copy, no re-encode).
  Stream keys are written as `rtmps://host/app#KEY` and shown masked.
- Verified against a real MediaMTX v1.21.4 (see "Tested against a real MediaMTX" below). The demo server is writable
  too, so every flow can be tried without a server.

## Security

- Panel login: username and password, created on first run (or later in Settings). The
  password is not stored. An argon2id key derived from it encrypts the server
  credentials in `localStorage` (AES-GCM), so they are not readable at rest.
- The key lives in memory only: a reload or the idle timeout (5/15/30 min) locks the
  panel again. Failed attempts back off 1 s, 2 s, 4 s … up to 30 s.
- A forgotten password cannot be recovered. "Forgot my password" deletes the saved
  servers and the account.
- It is a per-device protection, not a multi-user login: the panel has no server of
  its own. The back-off is client-side, so what really slows an offline attack on a
  copied `localStorage` is the argon2id cost.
- The crypto is pure JavaScript (`@noble/*`) on purpose: WebCrypto does not exist on
  plain `http` pages, which is how the panel is usually served inside a LAN. It loads
  on demand, outside the initial bundle.

## Notes

- Changes made through the Control API are applied live but are **not** written to
  `mediamtx.yml`; the panel will say so and offer a YAML export (phase 3).
- A page served over HTTPS cannot call an `http://` API (mixed content). Serve the
  panel over HTTP inside the LAN/VPN, or put the API behind an HTTPS proxy. The APK
  is not affected.
- Without panel protection, server credentials are stored in `localStorage` in clear text.

## Services (agent)

A server can have an optional `nodo-agent` (see `agent/README.md`). Set its URL and token in the server form
("Agente (opcional)") and use "Probar agente" to check them. The **Servicios** screen then lists the
agent's services, shows the output ↔ input PID map, and lets you start/stop, switch input, edit and delete.
The agent credentials (username and password, or the API token) are secrets: they are encrypted with the vault and only exported when "include passwords" is on.
The demo server brings a simulated agent, so the whole screen works offline.

## Android

The panel is wrapped with Capacitor 7 (`android/`, `capacitor.config.json`). Inside the app:

- **Native HTTP.** `core/nativeTransport.ts` sends API and agent requests through `CapacitorHttp`, so CORS and the
  https/http mixed-content rule do not apply to LAN or VPN servers. `fetch` and XHR are *not* patched globally, so the
  WebRTC/HLS preview behaves as in a browser (MediaMTX allows any origin by default; the WebView allows mixed content).
- **Cleartext HTTP** is enabled in the manifest because a LAN MediaMTX or agent normally has no certificate.
- **Biometric unlock.** After confirming the panel password, it is stored in the Android Keystore
  (`capacitor-secure-storage-plugin`) and released only after the system fingerprint/face prompt
  (`@aparajita/capacitor-biometric-auth`). The password remains the master secret; changing it refreshes the stored copy,
  turning protection off or "forgot password" erases it.
- **Share sheet** for exporting servers (the JSON goes to the share dialog instead of a download).

Build (needs JDK 17+ and the Android SDK with platform 35 and build-tools 35.0.0; accepting its licenses is up to you):

```bash
npm run android:debug     # builds the panel, syncs it and runs ./gradlew assembleDebug
# -> android/app/build/outputs/apk/debug/app-debug.apk
```

`.github/workflows/android.yml` builds the same APK in CI (the setup action accepts the SDK licenses on the runner), and
`.github/workflows/agent.yml` tests the agent and attaches the release tarballs on tags.
Not verified on a device or emulator: the native paths are covered by unit tests with fake plugins only.
`capacitor.config.json` is JSON because the Capacitor CLI cannot load a `.ts` config under TypeScript 7.

## Releases

Pushing a tag `v*` runs `.github/workflows/release.yml`: it tests the agent, builds the Linux amd64/arm64 tarballs (with
`SHA256SUMS`) and attaches them to a **draft** release for you to review and publish. The agent tarballs include
`install.sh`. The panel's debug APK is built too, but it stays as an artifact of the run (`nodo-debug-apk`) and never goes
to the release: it is debuggable, so anyone with USB debugging on the phone reads the credentials it keeps, and its key
changes every time. Before publishing, attach the signed one, built on the computer that has the key (`NODO_KEYSTORE`,
`NODO_KEYSTORE_PASS`, `NODO_KEY_ALIAS` and `NODO_KEY_PASS`, as in `apps/android`); `appCode` must grow in every version:

```bash
npm run android:sync
cd android && ./gradlew assembleRelease -PappVersion=0.14.0 -PappCode=1400
# -> android/app/build/outputs/apk/release/app-release.apk, attached as nodo-panel-0.14.0.apk
```

## Tested against a real MediaMTX

`scripts/real-e2e.sh` downloads the official MediaMTX v1.21.4 through the agent's own manager (SHA-256 verified), runs it
supervised, publishes a test stream with FFmpeg and drives the panel with Playwright (~25 s). It checks, with real traffic:
connect through the gateway; live channel list with bitrates and tracks; dynamic channels; a real reader and the connections
screen with **kick** (the reader's FFmpeg exits); creating a channel that pulls from another one; the WebRTC (WHEP) preview;
the transcode wizard (the hook really runs FFmpeg inside MediaMTX and `humo_480` comes out at 480p); multistream
destinations; that channels, hook and destinations **survive a MediaMTX restart**; deletion; and a stabilized MPEG-TS service
publishing into MediaMTX. What testing against the real thing taught (all fixed):

- **MediaMTX ignores a file change that arrives less than a second after its previous reload**, and never retries it, and every
  reload restarts each path whose settings differ from what is running (closing its publisher). The agent therefore writes
  the generated file only after changes stop (1.5 s quiet, 8 s at most) so just the final state, which already matches what runs
  live, is loaded.
- **Giving a dynamic channel its configuration (editing it, or the transcode wizard) closes the publisher's connection**; it must
  reconnect. The panel now says so plainly.
- **FFmpeg cannot publish AAC taken from MPEG-TS over RTSP** (`AAC with no global headers`, even with `aac_adtstoasc`). Services
  publish into MediaMTX over SRT instead, which carries the transport stream as is. A direct `rtsp://` output of a service has
  the same FFmpeg limitation; use SRT or RTMP.
- In `mediamtx.yml`, `name:` with nothing after the colon is a path with default settings (`all_others:`); only an explicit
  `null` removes something in the additional file. A fresh install seeds `all_others` so any path name can be published.
