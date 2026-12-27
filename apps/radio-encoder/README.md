# Nodo Radio Encoder

El codificador de cabina de Nodo Radio. Toma el sonido de la cabina y lo manda a Nodo Radio, o a cualquier servidor
Icecast o SRT. Instalado en Windows es «Nodo Radio Cabina», con su ventana (WebView2 + HeroUI); el mismo programa es
la cabina en la nube y la línea de comandos. Para usarla, está la
[guía para el operador](../../docs/nodo-radio-guia.md); aquí va cómo funciona por dentro.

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

Cerrar la ventana no saca la radio del aire: la cabina queda junto al reloj de Windows, con un menú para abrirla,
salir al aire o cortar, y cerrarla (pregunta antes si está al aire). En Ajustes se puede cambiar eso y elegir que se
abra con Windows. Mientras está al aire no deja que el equipo se suspenda. Si el programa falla, el informe queda en
`cabina-fallo.log`, junto a los ajustes.

Dos emisoras en la misma computadora: `nodo-radio-cabina.exe window -settings C:\Radio\segunda.json` abre otra
cabina, con su propia ventana y sus ajustes. Cada archivo de ajustes va en su propia carpeta, porque la biblioteca, la
cola y los eventos se guardan junto a él.

La misma interfaz en un servidor, para manejarla desde el navegador:

```
nodo-radio-encoder password -settings cabina.json      # pide la clave por la entrada estándar
nodo-radio-encoder serve -listen 127.0.0.1:8095 -settings cabina.json
```

## Control remoto

`booth/remote.go` abre, solo si se activa en Ajustes, un segundo servidor HTTPS para los celulares, aparte del de la
ventana (que sigue solo en 127.0.0.1). Su certificado lo hace la cabina; el celular lo reconoce al vincularse porque
los dos prueban, con la clave de la pantalla, que ven el mismo (HMAC de la huella y dos números al azar). Cada celular
tiene su propia ficha, de la que aquí solo queda el resumen, y se puede quitar. Lo que un celular puede pedir es una
lista cerrada (`booth/remote_phone.go`): nada de salidas, claves, túnel, copias ni versiones.

La voz del celular (`booth/voice.go`) entra sobre cualquier entrada, la automatización o la consola: PCM de 16 bits a
48 kHz en trozos de 100 ms por HTTPS, con 200 ms de colchón, y baja 12 dB lo demás. Si el celular se pierde, se cierra
a los 3 s. La app está en `apps/radio-android`. En un equipo sin ventana: `serve -remote`.

## Túnel WireGuard

En Red → Túnel WireGuard se pega el código de unión que da el servidor Nodo (Ajustes → Túneles → Agregar sitio, «Otro
Nodo o una cabina de Nodo Radio»). El túnel corre dentro de la cabina (`wg/`: wireguard-go sobre la red de gVisor):
no instala controladores, no pide permisos de administrador y no toca las rutas del equipo. Al unirse, la cabina se
registra con una clave hecha por ella, que reemplaza la del código (por eso un código sirve una sola vez), y la guarda
en sus ajustes. Una salida va por el túnel cuando su servidor es una dirección que el túnel lleva (la del servidor en
el túnel, p. ej. `10.255.0.1`); «Pasar las salidas al túnel» cambia la dirección de fuera por esa. No pasan por el
túnel la red del propio servidor visto desde fuera ni la red local del equipo. SRT entra al túnel por un relevo en
127.0.0.1, porque gosrt envía desde un socket UDP real.

Si escucha fuera de 127.0.0.1, ponle HTTPS delante (un proxy). La interfaz se compila desde la raíz del repositorio
con `npm run build:booth` y queda en `web/dist`.

## Automatización

La cabina pone la música sola (`playout/`), sin otro programa: en Biblioteca se eligen las carpetas con la música
(MP3, AAC/M4A, FLAC, Ogg Vorbis/Opus, WAV, AIFF) y en Audio la entrada «Automatización de la cabina». Su FFmpeg lee
las etiquetas y la duración de cada archivo, y mide cada tema antes de que le toque: el volumen integrado (ITU-R
BS.1770, con compuertas), dónde empieza y termina el sonido, y dónde entra el siguiente (donde el final ya bajó 12 dB,
como mucho 12 s antes). Cada tema se lleva a -16 LUFS (entre -12 y +6 dB, sin pasar de 1 dB bajo el máximo). Dos
platos: el siguiente se decodifica 5 s antes y entra en su punto mientras el actual se funde. El título sale a las
salidas cuando el tema empieza a sonar; un archivo que no se puede decodificar no llega a los oyentes, y tras tres
fallos seguidos la cabina espera unos segundos.

Modos: automático (cuando la cola baja de tres temas elige al azar, sin repetir lo reciente ni el mismo artista dos
veces seguidas) y asistido (solo la cola del operador, y se detiene al terminarla). La cola, el modo y lo que sonaba
quedan en `auto.json` junto a los ajustes, y la biblioteca en `library.json`: al reabrir sigue donde estaba.

La biblioteca se vuelve a leer sola cada 10 minutos: los temas nuevos entran y los borrados salen. Si una carpeta no
se puede leer (un disco desconectado, la red caída) o aparece vacía, sus temas y sus marcas se conservan; «Volver a
leer» sí los quita si la carpeta está vacía.

**Marcas a mano**: en Biblioteca, «Marcas» abre la forma de onda del tema con sus tres marcas (entrada, mezcla y
final), que se arrastran o se escriben, y un ajuste de volumen de ±12 dB sobre el medido, que nunca distorsiona. Mandan
sobre lo medido, que se conserva para volver a ello, y valen desde la próxima vez que suene el tema. Quedan en
`library.json`, y siguen ahí si solo cambian las etiquetas del archivo. La escucha previa suena en el navegador o la
ventana, con el volumen y el fundido del aire; si la entrada de la cabina es lo que suena en esa misma computadora
(loopback), también saldría al aire.

**Categorías y reloj de rotación** (`clocks.json`): cada subcarpeta de primer nivel de la biblioteca es una
categoría (Éxitos, Baladas, Identificaciones…), y también se crean en el programa (`playout/categories.go`): la que se
pone a mano a un tema gana a la de su carpeta y queda anotada en `library.json`, sin mover ningún archivo. Un reloj es una lista de categorías que el modo automático sigue en
orden y repite, para unas horas del día o para las que no tiene otro reloj; dentro de cada categoría elige al azar sin
repetir lo reciente. Una categoría vacía se salta. Sin relojes elige de toda la biblioteca.

**Cartuchera** (`carts.json`): hasta 8 páginas de 12 teclas con cortinas, jingles y efectos que suenan sobre la
música, medidos como los temas. Las teclas F1 a F12 tocan la página a la vista; tocar otra vez una tecla que suena la
funde en 0,2 s. Cada tecla puede bajar la música (a un cuarto, en 0,3 s; vuelve en 0,8 s) mientras suena.

**Micrófono**: una entrada de grabación (la de la consola, un micrófono USB) que entra sobre la automatización con la
música baja mientras está abierto. Se lleva a 48 kHz estéreo con su propio búfer de como mucho un cuarto de segundo,
para que la voz no se atrase aunque las dos tarjetas de sonido deriven. Al reabrir la cabina queda cerrado.

**Eventos** (`events.json`): a una hora (HH:MM), todos los días o algunos, la automatización toca un archivo, carga una
lista M3U/PLS en su orden, dice la hora (de una carpeta con archivos `1030.mp3` o `10.mp3`), arranca, para o cambia de
modo. Un archivo entra al terminar el tema al aire o lo corta con un fundido corto. Un minuto con la cabina cerrada no
se recupera.

**Registro de emisión** (`registro/AAAA-MM-DD.csv`): cada tema, cuña, cartucho y apertura del micrófono con su hora real, en
CSV con «;» para la hoja de cálculo; se descarga por día desde la página Automatización.

**Listas** (`lists.json`): programas guardados que se mandan a la cola enteros, después del tema actual o al final, a
mano o con un evento. Se arman desde la biblioteca o con archivos sueltos, se guardan desde la cola, y se importan y
descargan como M3U/PLS. Una lista que toca un evento no se puede borrar.

**Publicidad** (`ads.json`): las cuñas tienen anunciante y fechas de vigencia; las tandas las tocan a sus horas, todas o
unas cuantas por turnos, con cortina de entrada y salida, esperando el final del tema o cortándolo. Mientras suena una
cuña o una cortina, «lo que suena» vuelve al título de la emisora. Una cuña que se interrumpe al cerrar la cabina suena
otra vez entera al abrirla.

**Informe por anunciante**: sale del registro de emisión, no de lo programado. Cada cuña queda escrita al terminar, con
los segundos que sonó y su estado: `Completa`, `Cortada` (se saltó o se detuvo) o `Sin salida al aire` (ninguna salida
estaba conectada en algún momento de la cuña). Solo cuentan las completas. Se descarga en CSV por fechas y anunciante.

**Otra radio** (`playout/relay.go`, `playout/hls.go`): un tema puede ser la transmisión de otra emisora por unos minutos, a
mano o con un evento. La conexión la hace la cabina y le pasa el sonido a su FFmpeg, que no tiene red. Se abre 12 s antes de
su turno. Toma MP3, AAC y Ogg por HTTP o HTTPS, el `ICY 200 OK` de los SHOUTcast viejos, listas M3U y PLS, y HLS: TS, AAC, MP3 o
MP4 fragmentado, enteros o con AES-128, en vivo o grabados. De un HLS con varias calidades elige la de solo sonido. Si se corta
la vuelve a abrir; a los 5 s sin sonido sigue la cola. Un archivo o un HLS grabado termina en su final.
Trae además lo que la otra emisora dice que suena (`relaysong.go`): los títulos ICY de un MP3 o AAC y los `#EXTINF` de un HLS,
que cambian a la vez que su sonido. Salen como título propio y quedan en el registro. Si no dice nada, queda el nombre de la
emisora. No se leen los títulos dentro de un Ogg ni las etiquetas ID3 dentro de los segmentos HLS.
Con 0 minutos se queda **hasta que la quites** (`relaystay.go`): «Siguiente» y «Detener» la quitan. Un evento o una tanda entra
a su hora aunque no pida cortar, porque ella no tiene final, y después la emisora vuelve. Si se cae, suena un tema y se vuelve a
intentar, cuantas veces haga falta; una que nunca llegó a sonar no se reintenta. Las direcciones con nombre van en `relays.json`
(también en la copia de seguridad), y ese nombre es el que se ve y queda en el registro. Los eventos guardan la dirección, no el nombre.

**Suena ahora** (`Settings.TitleFixed`): automático, lo pone la automatización o el archivo de texto; manual, se queda lo que
escribió el operador, también al reiniciar la cabina.

**Micrófono** (`playout/mic.go`, `booth/ear.go`): nivel de la voz de −20 a +30 dB, cuánto baja la música debajo (0 a −40 dB),
silencio, y prueba: el dispositivo queda abierto y medido sin que nada salga al aire. Con «Escuchar mi voz» suena directo en
unos audífonos de esta computadora (Windows); si el monitor del aire ya lleva la voz, este se calla para que no se oiga
doble. Los niveles están en `mic.json`. No se aplican a la voz que entra por «Hablar al aire», que nivela el navegador.

**Identificación** (`playout/ident.go`): cada N temas, un archivo de una categoría suena sobre el comienzo del tema, que baja.
Con el micrófono abierto, o si al tema le quedan menos de 15 s, espera al siguiente.

## Sonido del aire

En Audio, «Sonido del aire» trabaja sobre cualquier entrada, antes de las salidas y del monitor (`process/`, en Go):

- **Nivelador** (apagado al instalar): lleva el volumen hacia -19, -16 o -14 LUFS (BS.1770). Sube a 1 dB por segundo,
  baja a 4 (a 15 si algo entra muy fuerte), entre -20 y +12 dB, y no se mueve en los silencios ni con un pasaje mucho
  más bajo que dure menos de 8 s. Es para ZaraRadio, la consola o una línea; la automatización ya iguala sus temas.
- **Limitador** (encendido): ningún pico pasa de -1 dBFS. Mira 5 ms adelante, que es el retardo que agrega.

En `cabina.json`: `"process": {"level": true, "target": -16, "noLimit": false}`; también vale para `run -config`.

## Monitor

En Audio, «Escuchar el aire» suena en los parlantes o audífonos de la computadora lo mismo que reciben las salidas
(WASAPI en modo compartido, con unos 40 ms de búfer). Con el micrófono abierto se calla, salvo que se marque lo
contrario (audífonos). En otros sistemas todavía no hay salida de sonido.

## Cortes de luz y archivos dañados

Cada archivo de ajustes se escribe entero y se asegura en disco antes de ocupar el lugar del anterior (`keep/`). Al
abrir, la cabina guarda junto a cada uno una copia del que leyó bien (`.bak`); si uno aparece dañado, la copia toma su
lugar y el dañado queda en `.bad`. La cola de la automatización guarda lo que sabe de sus archivos, así que volver al
aire no espera a un disco de red.

Un archivo que deja de contestar mientras suena se salta a los 5 segundos. Un evento cuyo disco no contesta no frena a
los demás: usa los archivos que respondan en 90 segundos.

## La cabina en la nube, por seguridad

Detrás de un proxy en la misma máquina, los intentos de clave se cuentan por la última dirección de `X-Forwarded-For`:
el proxy tiene que escribirla o agregarla, no pasar la del visitante tal cual. Las listas que importa son M3U, M3U8 y
PLS, y el archivo del título un `.txt`. La clave se puede cambiar con `password` mientras la cabina corre.

## Versión nueva y copia de los ajustes

La cabina pregunta a los servidores Nodo Radio de sus salidas si ofrecen una versión más nueva (`GET /nodo/cabina`, con
la clave de la salida), al minuto de abrir y cada 6 horas. El instalador lo sube el administrador en el panel, en Radio
→ Ajustes. La ventana lo descarga a la carpeta de descargas, comprueba su SHA-256 y lo muestra en el Explorador: no lo
ejecuta. Al abrirlo la cabina se cierra, así que sale del aire hasta que vuelve a abrirse.

En Ajustes, «Guardar una copia» baja un solo archivo con los ajustes y la automatización (biblioteca, cola, listas,
relojes, eventos, publicidad y cartuchera). **Lleva las claves de las emisoras.** No lleva los audios, el registro de
emisión, el túnel, la clave de la cabina en la nube ni cómo se comporta la ventana. Se restaura fuera del aire, y lo que
había queda en `cabina-antes.json`, que se restaura igual.

## Instalador de Windows

```bash
bash apps/radio-encoder/build.sh 0.1.0
```

Deja en `dist/` el instalador `nodo-radio-cabina-<versión>-setup.exe`. Instala para el usuario, sin pedir permisos de
administrador, en `%LOCALAPPDATA%\Programs\Nodo Radio Cabina`, con acceso en el menú Inicio y en el escritorio.
Actualizar cierra la cabina abierta y no toca sus ajustes: al abrirla vuelve al aire si lo estaba.

El instalador lleva su propio FFmpeg (`ffmpeg/build.sh`, en Docker): LGPL, sin red y solo de audio, con AAC propio,
MP3 con LAME (LGPL) y Opus con libopus (BSD), las dos desde los paquetes de fuentes firmados de Debian. Pesa unos
pocos MB y no trae nada GPL. Los avisos de licencias van en `LICENSES.txt`.

La ventana dibuja su propia barra de título, la de Nodo Play con el logo de Nodo Radio (`brand/nodo-radio`), y deja
los errores de su página en `cabina.log`, junto a los ajustes. «Buscar…» abre el diálogo de Windows para elegir el
archivo de lo que suena; la ruta también se puede escribir.

El programa instalado es de ventana (no abre una consola detrás). Desde una terminal, los comandos (`devices`,
`version`, `serve`…) escriben en esa terminal.

## Uso

```bash
nodo-radio-encoder devices
nodo-radio-encoder run -in loopback -out "icecast://source:<clave>@radio.example:8000/live" -codec mp3 -kbps 128 \
  -name "Mi Radio" -title-file "C:\ZaraRadio\tema.txt"
nodo-radio-encoder run -in tone -out "srt://radio.example:8890?streamid=live:<clave>" -codec aac -kbps 96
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
    {"id": "nodo", "url": "srt://radio.example:8890?streamid=live:<clave>", "codec": "aac", "kbps": 128},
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
