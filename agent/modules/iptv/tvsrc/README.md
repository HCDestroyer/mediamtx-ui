# Nodo TV web app sources

`../tv/tv.js` is generated from the pieces in this directory. Edit the pieces, never `tv.js`, then run from the
repo root:

```sh
node scripts/build-tv-js.mjs          # writes agent/modules/iptv/tv/tv.js
node scripts/build-tv-js.mjs --check  # fails when tv.js is out of date
```

The generator concatenates every `*.js` file here in file-name order, as is: `00-head.js` opens the IIFE
(`(function () { "use strict";`) and `90-remote.js` closes it (`})();`), so the pieces share one scope and are not
valid scripts on their own. Keep each piece under 800 lines; split one at a top-level section (`// ---- ... ----`)
when it grows, numbering the new file so the order stays right.

`tv.js` is generated and committed because it is served by the agent (`//go:embed tv`) and packaged by
`tv-apps/build.sh` as one file to old TV browsers (Chrome 68 on LG webOS 5), which run it with no build step. A Go
test (`tvsrc_test.go`) fails when `tv.js` and the pieces differ.

| Piece | Holds |
| --- | --- |
| `00-head.js` | header, IIFE opening, shims for older TV browsers (focus ring, flex gap) |
| `10-state-api.js` | storage keys, constants, app state, the device API, start, Encendido and Login |
| `20-servers-lineup.js` | «Otro servidor» (Xtream), servers typed by address, the lineup |
| `30-account-messages.js` | the account (Pago, reminder), the operator's messages, live events |
| `40-playing-network.js` | playing, network test and report, the Prueba de red screen |
| `50-signout-screens.js` | the account from Ajustes and signing out, subtitles, screens, Abriendo / recuperando |
| `60-overlay-strip.js` | the overlay over the picture, guide data, prefs, picture format and volume, favourites, Canales |
| `70-settings-guide.js` | Ajustes, Opciones, Guía, reminders of programmes |
| `80-kids.js` | Niños, kids channels, the family's PIN, bedtime, screen time |
| `85-radio.js` | Radio: the operator's stations, played through Nodo while the picture rests |
| `90-remote.js` | remote control and keyboard, controls locked, key handlers, IIFE closing |
