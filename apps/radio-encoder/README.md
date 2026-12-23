# Nodo Radio Encoder

El codificador de cabina de Nodo Radio. Toma el sonido de la cabina y lo manda a Nodo Radio, o a cualquier servidor
Icecast o SRT. Por ahora es el motor con línea de comandos; la ventana de Windows (WebView2 + HeroUI) y la cabina en
la nube se montan encima del mismo motor.

- **Entrada**: una entrada de la tarjeta de sonido (micrófono, línea, consola USB) o **lo que suena** por una salida
  (*loopback* de WASAPI): se toma lo que reproduce ZaraRadio, RadioBOSS o cualquier programa sin cables ni «Mezcla
  estéreo». Go sin código C, WASAPI en modo compartido, hilo de captura en la clase «Pro Audio» de Windows. Con una
  salida en silencio (nada sonando) sigue mandando silencio, así la emisora no se cae. También un tono de prueba.
- **Salidas**: varias a la vez, cada una con su códec (Opus, AAC, MP3), tasa de bits y destino: Icecast (PUT, y SOURCE
  para servidores viejos; TLS con `icecasts://` o `https://`) o SRT (MPEG-TS con AAC o MP3, como lo lee Nodo Radio).
  Cada salida tiene su propio FFmpeg (programa aparte, LGPL); si una se atrasa no frena a las demás.
- **Reconexión**: cada salida se reconecta sola (1 s, 2 s, 4 s… hasta 30 s) y arranca de nuevo en el directo, con
  las cabeceras del formato. Sin cola: mandar audio viejo al volver agregaría retardo para siempre.
- **«Ahora suena»**: a mano, o leyendo el archivo de texto donde el programa de emisión escribe el tema (ZaraRadio,
  RadioBOSS, SAM…), en UTF-8 o en la página de códigos de Windows.
- **Medidores**: pico y RMS por canal en dBFS, y aviso de saturación.

## Ventana y cabina en la nube

Sin argumentos, en Windows, abre su ventana (necesita WebView2, que Windows 11 ya trae): Al aire, Audio, Salidas y
Red. Los ajustes quedan en `%APPDATA%\NodoRadio\cabina.json`.

La misma interfaz en un servidor, para manejarla desde el navegador:

```
nodo-radio-encoder password -settings cabina.json      # pide la clave por la entrada estándar
nodo-radio-encoder serve -listen 127.0.0.1:8095 -settings cabina.json
```

Si escucha fuera de 127.0.0.1, ponle HTTPS delante (un proxy). La interfaz se compila desde la raíz del repositorio
con `npm run build:booth` y queda en `web/dist`.

## Uso

```bash
nodo-radio-encoder devices
nodo-radio-encoder run -in loopback -out "icecast://source:<clave>@radio.example:8000/live" -codec mp3 -kbps 128 \
  -name "Mi Radio" -title-file "C:\ZaraRadio\tema.txt"
nodo-radio-encoder run -in tone -out "srt://radio.example:9000?streamid=live:<clave>" -codec aac -kbps 96
nodo-radio-encoder run -config cabina.json
```

`-in` acepta `default` (la grabación predeterminada), `loopback` (lo que suena por la salida predeterminada), `tone` o
el id de un dispositivo de `devices`. FFmpeg se busca junto al programa y si no en el PATH (`-ffmpeg` para otro).

`cabina.json`:

```json
{
  "input": "loopback",
  "station": {"name": "Mi Radio", "genre": "Variada"},
  "outputs": [
    {"id": "nodo", "url": "srt://radio.example:9000?streamid=live:<clave>", "codec": "aac", "kbps": 128},
    {"id": "otro", "url": "icecast://source:<clave>@otro.example:8000/radio", "codec": "mp3", "kbps": 128}
  ]
}
```

### Con ZaraRadio

ZaraRadio no transmite: reproduce por una salida de sonido. Conviene darle una salida solo para él (una segunda
tarjeta o un cable virtual), porque el *loopback* toma todo lo que suena por esa salida, también los sonidos de
Windows; la pre-escucha va a otra. Después: `-in out:<id de esa salida>` y `-title-file` con el archivo donde
ZaraRadio escribe el tema.

## Probar

`go test ./...` (con FFmpeg en el PATH para las pruebas de las salidas; en Windows también prueba la captura).
