# Nodo Radio for Android

One app with two modes:

- **Remote control** of **Nodo Radio Cabina** (`apps/radio-encoder`): from a phone on the booth's network, or from any other through the
  tunnel, put the
  station on the air, drive the music, fire carts, change events, and speak on the air with the phone's microphone. It
  also opens a booth in the cloud, by its https address.
- **A booth of its own**: the phone sends its microphone, its music and its carts straight to a station of Nodo Radio, or
  to any Icecast server, without a computer.

## Remote control

The app finds the booth, proves both sides know each other, and opens the booth's own page in a WebView. What a phone may
do is decided by the booth (`booth/remote_phone.go`), not here.

### Pairing

1. On the computer: *Ajustes → Control remoto desde el celular → Vincular un celular*. It shows a QR and a code of 12
   letters that lasts five minutes and serves one phone.
2. The app reads the QR (or the phone's own camera opens the app with it, or someone types the address and the code) and
   asks before pairing.
3. The booth serves HTTPS with a certificate it made itself. Each side sends an HMAC of the certificate's fingerprint and
   both nonces, keyed by the code: someone in the middle shows another certificate and the proofs do not match. The
   booth proves itself first.
4. The phone keeps the fingerprint and a token of its own. From then on it takes that certificate and no other. The
   booth keeps only the token's hash, and any phone can be taken out from the computer.

If the router gives the computer another address, the app asks the network over UDP (`nodo-cabina?`) and checks the
certificate of who answers before sending anything.

`CoreTest.kt` and `TestPairProof` (Go) share a test vector: change the proof in both.

## A booth of its own (`mobile/`)

- `Station.kt`: an input of a station, from the panel's QR (`nodocabina://emisora?v=1&u=&m=&k=&n=`) or typed.
- `Cabin.kt`: the booth. There is one in the app; a thread makes the sound in blocks of 20 ms, paced by the microphone
  while it is open and by the clock otherwise. `AirService.kt` keeps it alive with the screen off.
- `Dsp.kt`: mixer with ducking, voice levelling, limiter and resampler, without anything of Android, so the tests hear it.
- `Sounds.kt`, `Deck.kt`: the phone's files, decoded a little ahead by Android's codecs; the music list and the carts.
- `Encoders.kt`, `Packing.kt`: MP3 (LAME), Opus (libopus) and AAC (Android's), with ADTS or Ogg around them.
- `Sender.kt`: the Icecast source. It reconnects by itself, moves at once when the phone changes network, and throws away
  what is late: this is live.
- `RadioApi.kt`: `/nodo/check` tells how the station sounds (the phone sends the same codec, bitrate and rate, or some
  players would stop) and whether this phone is the one on the air; titles go by `/admin/metadata`.
- `Heard.kt`: what the person hears. The return stops while the phone itself is on the air, and nothing sounds in the
  speaker while the microphone is open.
- `Recorder.kt`: keeps what goes out in `Music/Nodo Radio` (Android 10 or newer).

## The tunnel (`tunnel/`)

The phone joins a Nodo server's WireGuard tunnel with the join code any site gets (`nodo-wg1:…`; the panel's QR has it in
`nodocabina://tunel?c=`).

- `JoinCode.kt` reads the code and decides what goes through the tunnel, by the same rules as the booth
  (`apps/radio-encoder/wg/link.go`). `Tunnel.kt` registers a key made on the phone and keeps the tunnel up only while
  something holds it. Android's VPN is limited to this app.
- A station can go through it (*Ajustes → Ir por el túnel*): then its server is the one inside the tunnel.
- A booth in the same tunnel is reached from any network. Sites do not see each other: the server passes the phone on
  with HTTP CONNECT, only to a booth's remote control (`agent/internal/tunnel/relay.go`). TLS with the booth's pinned
  certificate goes end to end, so the server sees nothing of it. The phone learns the booth's address in the tunnel from
  `/api/session`, the first time they meet on the same network.

## Build

```bash
bash apps/radio-android/build.sh                  # debug APK in dist/, and the unit tests
python3 apps/radio-android/e2e/leaving.py APK NODO_RADIO NODO_RADIO_ENCODER   # on a running emulator: several booths, and leaving every screen
bash apps/radio-android/build.sh assembleRelease  # needs NODO_KEYSTORE*, see build.sh
bash apps/radio-android/codecs/build.sh           # only to change the MP3 and Opus libraries, which are committed
```

Android 7 or newer; the remote control needs Android System WebView 111 or newer (it updates from the store).

## Third-party code

The app shows the notices in *Versión · Licencias* (`app/src/main/assets/licencias.txt`): a new library goes there too.

Jetpack Compose, Media3 and Kotlin coroutines, ZXing and `zxing-android-embedded`: all Apache 2.0. WireGuard's tunnel
library (`com.wireguard.android:tunnel`, Apache 2.0) with wireguard-go (MIT); its package also brings `libwg.so` and
`libwg-quick.so`, which are GPL and only serve rooted phones: `build.gradle.kts` leaves them out, and they must stay out. LAME (LGPL 2 or later)
and Opus (BSD), each in a library of its own: see `codecs/BUILD-INFO.txt` and the licences next to it. LAME's library can
be replaced by another build of it with `codecs/build.sh`.
