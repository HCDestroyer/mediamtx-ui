# Nodo Radio for Android

The remote control of **Nodo Radio Cabina** (`apps/radio-encoder`): from a phone on the booth's network, put the
station on the air, drive the music, fire carts, change events, and speak on the air with the phone's microphone. It
also opens a booth in the cloud, by its https address.

The app is small on purpose: it finds the booth, proves both sides know each other, and opens the booth's own page in a
WebView. What a phone may do is decided by the booth (`booth/remote_phone.go`), not here.

## Pairing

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

## Build

```bash
bash apps/radio-android/build.sh                  # debug APK in dist/, and the unit tests
bash apps/radio-android/build.sh assembleRelease  # needs NODO_KEYSTORE*, see build.sh
```

Android 7 or newer, with Android System WebView 111 or newer (it updates from the store).

## Third-party code

Jetpack Compose and Kotlin coroutines, ZXing and `zxing-android-embedded`: all Apache 2.0.
