# Nodo Radio: servidor de audio y codificador

Edición de Nodo que recibe audio de las emisoras y lo sirve a los oyentes, a TuneIn y a los directorios, con el
mínimo retardo y el mínimo consumo; y su codificador («Nodo Radio Encoder»), que captura la tarjeta de sonido,
codifica y empuja el audio al servidor. Misma base que el resto de Nodo: un solo binario Go, el panel HeroUI
embebido, usuarios, roles, historial, actualizaciones, licencia y túnel WireGuard propios.

Estado (2026-12-23): no había trabajo previo de radio en ninguna rama, worktree ni plan. Hito 1 hecho (abajo).

## Piezas

```
 ZaraRadio / BUTT / RadioBOSS / Mixxx ──(Icecast SOURCE/PUT, SHOUTcast v1)──┐
 Nodo Radio Encoder (codifica o automatiza) ──(Icecast PUT · SRT · WireGuard)┤
 Otro servidor Icecast/SHOUTcast (relevo) ──(GET)───────────────────────────┤
                                                                           ▼
                                   ┌────────── nodo-agent edición «radio» ──────────┐
                                   │ puerto de radio (8000)    módulo agent/modules/radio
                                   │  ├ ingesta: fuentes por punto de montaje       │
                                   │  ├ anillo por emisora (entramado MP3/AAC/Ogg)  │
                                   │  ├ metadatos ICY, estadísticas, límites        │
                                   │  └ salidas: Icecast HTTP · M3U/PLS · status    │
                                   │ puerto del panel (9980): API /api/v1/radio/…   │
                                   └────────────────────────────────────────────────┘
                                                                           │
             TuneIn, directorios, reproductores, apps, web ◄───────────────┘
```

- **Servidor**: `agent/modules/radio` (módulo como `iptv` o `nodosvc`) y la edición `agent/cmd/nodo-radio`
  (`Name: "radio"`, `NoMediaMTX: true`). Releases `nodo-agent-radio_<versión>_linux_<arch>.tar.gz`. Solo librería
  estándar de Go en el camino del audio; FFmpeg (LGPL, binario aparte) solo para transcodificar cuando se pide.
- **Codificador y automatización**: `apps/radio-encoder/` en Go + WebView2 (igual que Nodo Play para Windows en `apps/windows/`),
  con captura WASAPI propia y códecs en un binario aparte LGPL (el mismo enfoque de `apps/windows/ffmpeg/build.sh`).

## 1. Ingesta (servidor)

| Protocolo | Quién lo usa | Hito |
| --- | --- | --- |
| Icecast 2 `SOURCE /mount` (HTTP/1.0) y `PUT /mount` (Icecast 2.4+, `Expect: 100-continue`), Basic auth | ZaraRadio, BUTT, RadioBOSS, Mixxx, SAM, liquidsoap, ffmpeg `-f mp3 icecast://` | 1 ✔ |
| SHOUTcast v1 (puerto + 1, contraseña en la primera línea, cabeceras `icy-*`) | ZaraRadio, Winamp/DSP, codificadores viejos | 1 ✔ |
| Actualización de título: `/admin/metadata?mode=updinfo` (Icecast) y `/admin.cgi?mode=updinfo` (SHOUTcast) | Todos los anteriores | 1 ✔ |
| SHOUTcast v2 (protocolo «Ultravox 2.1», `uvox`) | BUTT, Sam, DNAS 2 | 3 |
| SRT listener (passphrase, `streamid` = emisora) con MPEG-TS + AAC/MP3 (hecho); modo caller y Opus en TS, pendientes | Nodo Radio Encoder, ffmpeg, OBS | 2 |
| RTP/UDP (Opus RFC 7587, AES67/L24 en LAN) | Consolas y equipos de estudio | 3 |
| Relevo (pull) de otro Icecast/SHOUTcast/HLS | Emisoras que ya tienen servidor | 2 |
| WebRTC WHIP (Opus) desde el navegador | Locutor remoto sin instalar nada | 4 |

Reglas de la ingesta (hito 1):

- Una fuente por punto de montaje. Una segunda recibe `403 Mountpoint in use` (como Icecast); el operador puede
  echar a la actual desde el panel.
- Contraseña propia por emisora; el usuario Basic se ignora (ZaraRadio manda `source`, otros el nombre del montaje).
  En SHOUTcast v1 la contraseña elige la emisora; se acepta también `contraseña:#n` (formato DNAS 2 heredado).
- Freno a fuerza bruta: tras 5 contraseñas malas en un minuto, la IP espera 60 s (`429` / cierre).
- Tiempo sin datos: una fuente que no manda nada en 10 s se cierra (la emisora queda libre para otra).
- Entramado: el flujo se corta en tramas MP3 (MPEG-1/2/2.5 capa III/II), AAC ADTS y páginas Ogg (Opus, Vorbis,
  FLAC). Con eso se sabe el formato, el bitrate real, la frecuencia y la duración exacta, y cada oyente empieza en
  una trama entera. En Ogg se guardan las páginas de cabecera (OpusHead/OpusTags, cabeceras Vorbis) y se mandan
  primero a cada oyente nuevo. Lo desconocido pasa tal cual.

## 1b. Multienlace y radio siempre en línea

Pedido del usuario: que otra cabina pueda superponerse a la transmisión base, y un fondo o audio de espera para que
la radio nunca quede fuera del aire. Hecho en el hito 1:

- **Entradas por emisora** (hasta 20): estudio base, cabinas, codificador de respaldo. Cada una con su contraseña y
  su **prioridad**. Al aire está la entrada viva de mayor prioridad: una cabina con prioridad 10 se superpone al
  estudio base (0) en cuanto manda audio, y al irse (o al quedar 2 s sin mandar nada) la base vuelve sola. Los
  oyentes siguen conectados en todos los cambios; empatadas, gana la que llegó primero.
- **Audio de espera**: un MP3, AAC o Ogg subido al panel que suena en bucle, a su ritmo real, cuando no hay
  ninguna entrada viva; retoma donde quedó. Con él la emisora está siempre en línea (TuneIn no la da por caída) y
  el título es el de la emisora o uno propio («En breve volvemos»).
- En Ogg cada cambio de fuente manda las cabeceras nuevas en línea (flujo encadenado), así el reproductor sigue. En
  MP3/AAC conviene que todas las entradas usen el mismo formato y bitrate (el panel avisará si difieren).
- Siguiente (hito 2): **mezcla** en lugar de reemplazo (la cabina habla sobre la música de la base con *ducking*,
  decodificando y recodificando con FFmpeg solo cuando se pide), aviso en el panel de formatos distintos, y que el
  codificador muestre quién está al aire y pueda pedir el aire o devolverlo.

## 2. Salidas

| Salida | Para qué | Hito |
| --- | --- | --- |
| Icecast HTTP `GET /mount` (MP3, AAC/ADTS, Ogg Opus/Vorbis), cabeceras `icy-*`/`ice-*`, metadatos ICY intercalados (`Icy-MetaData: 1`, `icy-metaint`) | TuneIn, directorios, Winamp/VLC, radios por internet, apps | 1 ✔ |
| `/mount.m3u`, `/mount.pls`, `/mount.xspf` | Enlaces para webs y reproductores | 1 ✔ (m3u, pls) |
| `/status-json.xsl` compatible con Icecast | Webs de emisora, widgets «Ahora suena», monitores | 1 ✔ |
| Transcodificación (FFmpeg, binario aparte): una entrada Opus → MP3 128 k + AAC 64 k + Opus 48 k | TuneIn pide MP3/AAC; móviles con poca banda | 2 |
| HLS de audio (segmentos AAC/fMP4 de 2 s, LL-HLS con partes de 200 ms) | Apple, Smart TV, CDN | 3 |
| WebRTC (WHEP, Opus, < 500 ms) y WebSocket+Opus con reproductor propio | Escucha en directo con retardo mínimo | 3 |
| Reenvío (push) a otro Icecast/SHOUTcast/CDN | Redundancia, plataformas de terceros | 2 |
| Directorios: YP de Icecast (dir.xiph.org), API de TuneIn AIR para «Ahora suena» | Que la emisora aparezca y muestre el tema | 2 |

Dirección de los oyentes (2026-12-23, pedido del usuario): `/<nombre>-<clave>`, con una clave al azar de 16
letras (80 bits) por emisora y por calidad, así nadie la adivina por el punto de montaje. El nombre es solo para la
gente: la clave sola encuentra la emisora, aunque se cambie el nombre. Las cabinas siguen entrando por el punto de
montaje con su contraseña. «Aceptar también la dirección corta» (`/mount`) queda encendida en las emisoras de antes,
para no romper sus reproductores, y apagada en las nuevas. «Cambiar la dirección» da otra clave si se filtró. La
página de estado y el índice solo muestran las emisoras públicas.

TuneIn: acepta un enlace Icecast/SHOUTcast directo (MP3 o AAC), estable, sin redirecciones raras y con
metadatos ICY. Para el título en la ficha usa su API «AIR» (partnerId, partnerKey, stationId): Nodo llama a esa
API cuando cambia el tema, con los datos que el operador pega en el panel.

## 3. Rendimiento y retardo

Objetivos medidos en las pruebas de carga (hito 1 tiene la base; se miden en el hito 2):

- **Retardo del servidor**: 0 ms añadidos al directo. Lo que entra se reparte en el mismo instante (anillo con
  despertar por canal, `TCP_NODELAY`). El retardo lo fija el búfer del reproductor.
- **Arranque**: ráfaga inicial configurable (por defecto 2 s de audio, medida con la duración real de las tramas),
  para que el reproductor empiece al momento sin cargar 5-10 s como Icecast con `burst-size` de 64 KiB.
  `burst = 0` es el modo «retardo mínimo» (la app propia y WebRTC no la necesitan).
- **Escala**: 10 000 oyentes a 128 kbps (≈1,3 Gb/s) en 4 núcleos; < 10 KiB de memoria por oyente; una sola copia
  del audio por emisora (anillo de 2 MiB), una copia por oyente al escribir. Oyentes lentos: si se quedan fuera del
  anillo saltan al directo en una trama entera (se cuenta como salto); si no leen en 30 s se cierran.
- **Codificador**: captura WASAPI en modo compartido con periodo de 10 ms (exclusivo opcional, 3 ms); Opus 20 ms
  (10 ms en modo retardo mínimo) ⇒ extremo a extremo < 150 ms en LAN por SRT/WebRTC, < 1 s por Icecast + app
  propia, 2-4 s en reproductores genéricos. CPU < 2 % de un núcleo para estéreo 48 kHz.
- **Aceleración por hardware**: el audio no tiene códecs por GPU útiles; lo que acelera es SIMD (Opus y FDK/AAC
  con AVX2/NEON), MMCSS «Pro Audio» en Windows para el hilo de captura, y en Linux `SO_REUSEPORT` + `sendfile` no
  aplica (es en vivo) pero sí `writev` por lotes y GSO para UDP/RTP.

## 4. Codificador «Nodo Radio Encoder» (Windows primero)

- **Captura**: WASAPI (dispositivo de entrada, o *loopback* de una salida para tomar «lo que suena» de ZaraRadio sin
  cables). Lista de dispositivos con nombre, canales y frecuencia; cambio en caliente si se desconecta uno.
- **Códecs**: Opus (libopus, BSD), AAC-LC/HE-AAC (FDK-AAC no es libre para distribuir: usar el AAC de Media
  Foundation de Windows, que viene con el sistema, o el `aac` nativo de FFmpeg LGPL), MP3 (LAME es LGPL: en el
  binario aparte). Varias salidas a la vez (p. ej. Opus a Nodo por SRT + MP3 a un Icecast de terceros).
- **Envío**: Icecast PUT (compatible con cualquier servidor), SRT a Nodo (retardo mínimo, reintento rápido), y
  túnel WireGuard (abajo). Reconexión automática con espera creciente; cola local de 30 s para no cortar en un
  microcorte; aviso si el servidor no acepta.
- **Interfaz** (WebView2 + HeroUI, en español): vúmetros grandes L/R con pico y clip, estado de cada salida,
  «Ahora suena» (lee el título de ZaraRadio/RadioBOSS por su archivo de texto o su API, o manual), un botón
  «Al aire», bandeja del sistema, arranque con Windows, perfiles por emisora. Instalador firmado, actualización
  sola como Nodo Play.
- **Procesado opcional**: AGC/normalizador a −16 LUFS (EBU R128), limitador, puerta de ruido, mezcla de micrófono
  (talkover con *ducking*). Todo en Go puro o en el binario LGPL.
- **Red** (pedido del usuario, 2026-12-23): servidor (dirección, Icecast o SRT, montaje; o un código de unión de
  Nodo que lo llena, y el túnel WireGuard), «Probar conexión» sin salir al aire (DNS, conexión TCP, ida y vuelta,
  clave), prueba de velocidad de subida hacia el servidor contra la suma de las salidas, con la tasa y la latencia
  SRT recomendadas (≈ 4 × RTT; necesita en Nodo Radio un punto que reciba datos de prueba con la clave de la
  emisora), y en el aire por salida: RTT, pérdida y retransmisiones SRT, búfer de envío, bloques perdidos,
  reconexiones con su motivo y gráfico de los últimos minutos.
- Diseño de la interfaz (8 pantallas: unir cabina, Al aire, Multienlace, Audio, Salidas, Ajustes, ventana
  compacta, menú): https://claude.ai/artifact/WyfS5BwmBoD35HZB4awtfz (privado del usuario).
- Después: macOS (CoreAudio) y Linux (PipeWire/ALSA), y una versión Android para transmisiones móviles.

## 4b. Cabina en la nube (el cliente en un servidor, manejado por web)

Pedido del usuario: instalar el cliente en un servidor en línea y manejarlo desde el navegador.

- **Un solo programa, dos modos**: el codificador es Go con su interfaz web dentro (WebView2 en Windows). En modo
  servidor (`nodo-radio-encoder serve`, Linux amd64/arm64, sin pantalla) la misma interfaz se sirve por HTTPS con
  inicio de sesión de Nodo (usuarios, roles, historial), así se maneja desde cualquier navegador o el móvil.
- **De dónde sale el audio sin tarjeta de sonido**: (1) el micrófono del locutor desde su navegador por WebRTC
  (Opus, eco y ruido cancelados por el navegador), (2) listas y AutoDJ con archivos subidos, (3) relevos de otras
  radios o de un estudio por SRT/RTP/Icecast, (4) dispositivos virtuales de PipeWire/ALSA para programas que corran
  en el mismo servidor. Todo se mezcla en la cabina (con *ducking* del micrófono sobre la música) y sale codificado.
- **Retorno al locutor**: escucha del programa con retardo mínimo (WebRTC) y de la cabina misma sin retardo
  (monitor local en el navegador), con vúmetros iguales a los de Windows.
- **Instalación**: se instala como Nodo (`install.sh`, servicio systemd), o en el mismo servidor de Nodo Radio
  como módulo de la edición radio (la «cabina» vive junto al servidor y entrega el audio sin red de por medio), o en
  otro servidor unido por el túnel WireGuard.
- **Varias cabinas virtuales** en un servidor (una por programa o por emisora), cada una con su usuario: alquilar
  cabinas en la nube a emisoras pequeñas que no tienen estudio.
- Hito 3 junto con el codificador de Windows (comparten código); el mezclador en el servidor usa FFmpeg (LGPL,
  binario aparte) o Go puro para PCM.

## 4c. Automatización de emisión propia (alternativa a ZaraRadio)

Pedido del usuario (2026-12-23): que la cabina no solo transmita lo que suena en ZaraRadio, sino que pueda hacer lo
mismo que un programa de automatización y mejorarlo. Es la misma app (el codificador crece): con otro programa de
emisión sigue funcionando como codificador (loopback + archivo del tema); sin él, la cabina reproduce y transmite.
Diseño propio: nada de código, pantallas, textos ni recursos de ZaraRadio u otros programas (ZaraRadio es gratuito
pero cerrado); solo se leen sus listas de texto y las M3U/PLS para que una emisora pueda pasarse.

**Cómo encaja en el motor.** El reproductor es una entrada más del motor del hito 3 (como la tarjeta y el tono):

```
 archivos ─► FFmpeg (LGPL, decodifica a PCM 48 kHz, lee por delante) ─┐
 reproductor A ─┐                                                    │
 reproductor B ─┼─ mezclador en Go (fundidos, ducking) ─ procesado ──┼─► salidas del motor (Icecast/SRT)
 cartuchera  ───┤   (bus de aire)                     (AGC, limitador)├─► monitor: salida de la cabina (WASAPI render)
 micrófono/línea┘   bus de pre-escucha ────────────────────────────────┴─► pre-escucha en otra salida
```

Nuevo en la captura: salida WASAPI (render) para el monitor y la pre-escucha, con el reloj de la tarjeta mandando.

**Versión 1 (lo que una emisora usa todos los días):**
- **Biblioteca**: carpetas vigiladas, etiquetas (artista, título, categoría, año), duración; al importar se analiza
  cada tema una vez: volumen (EBU R128, ganancia guardada, sin recodificar), dónde empieza y termina el sonido y
  dónde empezar a mezclar con el siguiente. Marcas editables a mano con la forma de onda.
- **Al aire**: dos reproductores con mezcla automática, lista con la hora en que sonará cada tema, tiempo restante
  grande, intro para hablar encima, pausa al final de un tema (modo asistido) o continuo (automático).
- **Cartuchera**: botonera de jingles, cortinas y efectos, con teclas y pantalla táctil, varias páginas.
- **Eventos a hora fija**: hora locutada (archivos por hora y minuto), tanda publicitaria, cargar una lista,
  conectar un relevo o la señal de otra emisora, salir o entrar al aire; esperar a que termine el tema o cortar.
- **Micrófono**: entrada de la consola o USB con *ducking* de la música (pisador), botón y tecla.
- **Registro de emisión**: cada tema, cuña y evento con su hora real; informe por anunciante (CSV/PDF) como
  constancia de que la cuña salió.
- «Ahora suena» a Nodo Radio y a TuneIn sin configurar nada (el motor ya manda los títulos).
- Si se cierra o se reinicia, sigue donde iba.

**Mejoras sobre los programas de siempre:**
- La transmisión viene dentro: sin BUTT, sin cables, sin «Mezcla estéreo», con la pantalla de Red.
- **Respaldo en el servidor**: si la PC de la cabina se cae, Nodo Radio pasa a su lista de emergencia (ya existe el
  audio de espera); más adelante, con la biblioteca sincronizada, sigue con la misma programación.
- Manejo desde el navegador o el móvil (la misma interfaz servida por la cabina, con usuarios y roles: locutor,
  programador, administrador), y la misma app como cabina en la nube.
- **Programación por relojes** (después de la v1): cada hora sigue un reloj de categorías (éxito, recurrente,
  jingle, tanda…) y la cabina arma la lista sola respetando la separación de artistas y temas; calendario semanal.
- **Locuciones grabadas** (*voice tracking*): el locutor graba sus intervenciones desde su casa o el móvil y la
  cabina las mezcla entre temas como si fuera en vivo.
- Vúmetros, silencio y estado de la cabina visibles en el panel del servidor.

**Interfaz**: WebView2 + HeroUI en español, pensada para pantalla táctil y teclado. Pantallas: Al aire (dos
reproductores, lista, cartuchera, vúmetros, reloj y cuenta hacia el próximo evento), Biblioteca, Eventos,
Cartuchera, Registro, Red, Ajustes. Diseño (2026-12-23), página «Automatización» del mismo artifact del codificador
(https://claude.ai/artifact/WyfS5BwmBoD35HZB4awtfz, privado del usuario): Al aire (dos reproductores, lista con hora
prevista, modo automático/asistido, micrófono con *ducking*, cartuchera rápida, niveles), Biblioteca (categorías,
forma de onda con marcas de entrada/intro/mezcla/final, ganancia), Eventos (a hora fija con cómo entran, la semana),
Cartuchera (12 teclas por página, sobre/bajar/cortar la música), Registro (constancia por anunciante, filtros),
Red (servidor, probar conexión, velocidad de subida, enlace en el aire) y las dos del celular.

**Radios con consola** (pregunta del usuario, 2026-12-23): la consola es la mezcla y la cabina transmite lo que sale
de ella: su salida de programa (o de grabación) a la entrada de línea de la PC, o su USB si la trae (aparece como
una entrada más). Con la automatización propia, la PC sale a un canal de la consola y la mezcla vuelve a la cabina:
dos tarjetas o una con entrada y salida aparte, o *loopback* si la consola mezcla por USB. Después: *fader start*
(subir el canal de la PC arranca el siguiente tema) y la cartuchera desde una superficie MIDI, y la luz «al aire»
por un relé USB o GPIO.

**App del celular** (pedido del usuario, 2026-12-23), una sola app con dos modos:
- [x] **Control remoto** en la misma red (2026-12-24): `apps/radio-android` y `booth/remote.go`.
- [x] **Desde fuera de la red** (2026-12-24): el celular y la cabina en el túnel del servidor; entre sitios no hay paso, así
  que el servidor hace de relé (HTTP CONNECT, solo puertos del control remoto, `agent/internal/tunnel/relay.go`) y el TLS
  va de punta a punta. La app trae su propio túnel WireGuard (`tunnel/`), que también sirve para transmitir por él.
- **Control remoto** de la cabina de la PC (misma red, túnel WireGuard o desde fuera por el servidor Nodo): al aire,
  lista, cartuchera, eventos, red, y hablar al aire desde el celular (la voz entra por la cabina con *ducking*).
- [x] **Cabina móvil** (2026-12-24): `apps/radio-android/.../mobile`. Motor propio en Kotlin (mezcla, nivel de voz,
  limitador), MP3 con LAME y Opus con libopus en dos bibliotecas aparte (`codecs/`), AAC del sistema, envío Icecast con
  reconexión, servicio en primer plano, retorno con ExoPlayer y grabación local. `/nodo/check` dice cómo suena la
  emisora, quién está al aire y su dirección, y `?burst=` baja el retardo del retorno. El panel da el QR. Falta SRT.
- **Cabina móvil**, pedido: el celular transmite solo a Nodo Radio (Icecast/SRT) con su micrófono, su música y su
  cartuchera, «encima de la base» (multienlace: al cortar vuelve la base) o como emisión propia; retorno del
  programa por los audífonos con poco retardo. Para exteriores y locutores fuera del estudio.
- Android primero (el repo ya tiene su base Android), con la interfaz web de la cabina; el motor de audio del
  celular usa los códecs del sistema (AAC de Android) o el mismo FFmpeg LGPL.

**Licencias**: decodificación con el FFmpeg LGPL aparte (MP3, AAC/M4A, FLAC, Ogg, WAV); mezclador, análisis y
procesado en Go.

## 5. Enlace WireGuard entre el codificador y el servidor

Nodo ya trae su túnel (`agent/internal/tunnel`: servidor, sitios y **códigos de unión** `nodo-wg1:…`). Nodo Radio
lo reutiliza:

1. En el panel del servidor: Túnel → «Agregar codificador» genera un código de unión para esa emisora.
2. En el codificador se pega el código (o se escanea un QR). El codificador levanta WireGuard **dentro del propio
   proceso** con `wireguard-go` + `netstack` (gVisor, licencias MIT/Apache): no instala driver ni pide permisos de
   administrador, y no toca las rutas del equipo de la emisora.
3. El audio va por la dirección privada del túnel (p. ej. `http://10.0.0.1:8000`), cifrado, aunque la emisora esté
   detrás de un CG-NAT o una red que bloquea puertos. El servidor puede cerrar el puerto de ingesta a internet y
   aceptarla solo por el túnel (ajuste «Fuentes solo por el túnel»).
4. Además: el panel ve el estado del codificador (vúmetros, dispositivo, CPU) por el túnel y puede mandarle
   órdenes (al aire, cambiar de perfil, actualizar).

## 6. Licencia, acceso e identidad

- **Edición** `radio`: se instala y actualiza como las demás (`nodo-agent update` baja `nodo-agent-radio_…`).
- **Licencia**: la misma del servicio Nodo (`modules/nodosvc`, respuestas firmadas Ed25519 con `NODO_SERVICE_KEY`).
  Se añade un producto `radio` al plan de la licencia con límites: emisoras, oyentes simultáneos totales,
  transcodificaciones y codificadores. Revisión diaria firmada; sin conexión se respeta la última respuesta durante
  7 días; vencida, las emisoras siguen al aire pero no se pueden crear nuevas ni subir límites (nunca se corta una
  radio en vivo por un fallo de red con el servicio).
- **Acceso**: usuarios y roles de Nodo (administrador, operador, soporte). Rol nuevo «emisora» (como el de
  revendedor): ve y maneja solo sus emisoras, su contraseña de fuente, sus estadísticas y su codificador.
- **Codificador**: inicia sesión con un usuario de Nodo (o con el código de unión), descarga sus perfiles y la
  contraseña de la fuente; nada de contraseñas escritas a mano.
- **Oyentes**: emisión pública por defecto; opcional, montajes privados con token (`?token=`) o usuario y
  contraseña, para radios internas de hotel o de empresa, y límite por IP.

## 6b. En el mismo servidor que la TV (2026-12-24)

La edición TV incluye el módulo `radio` **apagado** (`Settings.Off`): sin puertos, emisoras, avisos ni licencia hasta que
el administrador lo enciende. SRT nace en 10890 porque MediaMTX usa 8890. `GET /api/v1/info` lista los módulos apagados en
`off`; el panel muestra entonces solo la página que lo enciende. Un `radio.json` de la edición Radio sigue encendido. El
panel decide «sin TV» por la ausencia de `iptv` (`withoutTv`), no por la presencia de `radio`. El permiso `radioStations`
de los roles a medida cubre `/api/v1/radio` (las emisoras llevan las claves de sus cabinas).

## 7. Panel (edición radio)

Menú: Inicio (emisoras al aire, oyentes ahora, pico del día, alertas), Emisoras, Estadísticas, Túnel, Ajustes,
Usuarios, Historial. Por emisora:

- Datos: nombre, montaje, género, descripción, web, logo, idioma, contraseña de fuente (mostrar/copiar/rotar).
- «Cómo conectar»: tarjetas listas para copiar para ZaraRadio, BUTT, RadioBOSS, Mixxx y Nodo Radio Encoder
  (servidor, puerto, montaje, usuario, contraseña, tipo), y el enlace para TuneIn y la web.
- En vivo: fuente (programa, IP, desde cuándo, formato, bitrate real), «Ahora suena», oyentes por país/reproductor,
  botón «Echar fuente», vúmetro calculado en el servidor (picos de las tramas decodificadas, hito 3).
- Reproductor de prueba en el panel.

## 8. Funciones extra propuestas

Ideas que no estaban en el pedido pero encajan, ordenadas por valor para una emisora:

1. **Respaldo automático (fallback)**: la base ya está (entradas por prioridad + audio de espera). Falta: relevo
   de otra emisora como entrada, y una **lista de emergencia** de varios archivos en lugar de uno.
2. **Detector de silencio**: alerta (panel, correo, Telegram/WhatsApp) si la fuente manda silencio o desaparece más de
   N segundos, y opcionalmente pasa al respaldo.
3. **Programación y AutoDJ ligero**: horarios por día (programas en vivo, relevos de otra emisora, lista de
   emergencia), para que la radio nunca quede muda de noche.
4. **Grabación y podcast**: grabar el aire por programa o 24/7 en bloques de 1 h (sin recodificar), retención por
   días, descarga, y publicar un programa como podcast (RSS) con un clic. Útil también como registro legal.
5. **Estadísticas para anunciantes**: oyentes por hora, pico, tiempo medio de escucha (TSL), sesiones, países,
   reproductores, exportar CSV/PDF. Formato compatible con las cifras que piden las agencias.
6. **Inserción de anuncios por oyente o por zona** (más adelante): cortes marcados por la fuente, cuñas distintas por
   país o por plataforma.
7. **Reproductor web y página de la emisora**: página pública con logo, «Ahora suena», historial de temas y botón
   de escucha (retardo mínimo con WebSocket/Opus), embebible en la web de la radio con un `<iframe>`.
8. **App de la emisora**: reusar Nodo Play para escuchar radios (Android TV, Android, Windows), con la lista de las
   emisoras del servidor.
9. **Radio para hoteles y FTTH**: la misma radio como canal de audio en Nodo TV (multicast con imagen fija y
   «Ahora suena» en pantalla), para los clientes actuales de Nodo.
10. **Locutor remoto**: entrar al aire desde el navegador (WHIP) o el móvil, con retorno del programa con retardo
    mínimo; varios invitados mezclados en el servidor.
11. **Normalización de volumen en el servidor** (EBU R128) para relevos con volúmenes distintos.
12. **Alta disponibilidad**: dos servidores Nodo Radio; el codificador manda a ambos, y un DNS o el reproductor elige
    el que responde. Reenvío a CDN para grandes audiencias.
13. **Webhooks y API**: cambios de tema, fuente arriba/abajo, oyentes, para integrar con webs, carteles o Argos.

## Hitos

1. **Ingesta + salida Icecast** (hecho): módulo `radio`, edición `nodo-radio`, puerto de radio con ingesta
   Icecast (SOURCE/PUT) y SHOUTcast v1, metadatos, entramado MP3/AAC/Ogg, ráfaga medida en ms, oyentes con
   metadatos ICY, M3U/PLS, `status-json.xsl`, entradas por prioridad (multienlace), audio de espera, API de
   emisoras y ajustes, pruebas (incluida una con FFmpeg real como codificador y como oyente, MP3 y Opus).
2. Panel de la edición radio (Emisoras, Cómo conectar, En vivo), respaldo (fallback) y detector de silencio,
   ingesta SRT, relevo y reenvío, transcodificación con FFmpeg, prueba de carga con 10 000 oyentes, licencia
   `radio`.
3. Nodo Radio Encoder para Windows (WASAPI, Opus/AAC/MP3, Icecast y SRT, WireGuard en proceso), HLS/LL-HLS,
   WebRTC/WebSocket con reproductor propio, grabación. Orden del codificador: motor (hecho), ventana con Red e
   instalador (ya sirve con ZaraRadio), automatización v1 (sección 4c), después relojes y locuciones grabadas.
4. Programación/AutoDJ, estadísticas para anunciantes, página pública, locutor remoto, SHOUTcast v2, directorios.

## Hito 1: qué hay (2026-12-23)

- `agent/modules/radio`: `radio.go` (módulo, ajustes y emisoras en `<data>/radio.json`), `mount.go` (anillo por
  emisora, entradas y elección de la que va al aire), `hold.go` (audio de espera), `frames.go` (entramado),
  `ingest.go` (Icecast y SHOUTcast v1, títulos), `listen.go` (oyentes, ICY, listas, status), `admin.go` (API).
- `agent/cmd/nodo-radio`: la edición.
- API (operador o más; la contraseña de fuente solo a operadores):
  `GET/PUT /api/v1/radio/settings`, `GET/POST /api/v1/radio/stations`, `PUT/DELETE /api/v1/radio/stations/{id}`,
  `POST /api/v1/radio/stations/{id}/kick` (`{"input": "…"}` o todas), `GET /api/v1/radio/stations/{id}/listeners`,
  `PUT/DELETE /api/v1/radio/stations/{id}/hold` (`{"name": "espera.mp3", "data": "<base64>"}`, hasta 20 MiB).
- Compilar: `EDITION=radio scripts/build-agent.sh`; release solo a pedido: `EDITIONS="radio" scripts/release.sh`
  (los releases necesitan el OK del usuario). El instalador no baja MediaMTX para esta edición.

## Hito 2: panel y servidor completo (2026-12-23, hecho)

Hecho: la edición radio tiene su menú (Inicio, Emisoras; Ajustes → Radio para administradores) y esconde lo de TV
(servicios, canales, reproducción, conexiones, MediaMTX). Archivos: `src/core/agent/radio.ts` (API y ayudas),
`src/i18n/es/radio.ts`, `src/pages/RadioPage.tsx` (páginas e inicio) y `src/pages/radio/` (emisoras, formulario,
guía «Cómo conectar», oyentes, ajustes).

- Inicio: emisoras al aire, oyentes ahora y pico, cabinas conectadas, escuchas; avisos de emisoras fuera del aire,
  con audio de espera o del puerto de radio que no abrió.
- Emisoras: tarjeta por emisora con estado, «Ahora suena», formato y bitrate, las cabinas como capas por prioridad
  (al aire / conectada en espera / sin audio / sin conexión) con «Desconectar», el audio de espera abajo, aviso de
  formatos distintos entre cabinas, escuchar en el panel y oyentes.
- Formulario: nombre y montaje (sale del nombre), género, web, descripción, límite, pública, desactivada, cabinas
  con nombre, prioridad y contraseña (mostrar, generar), audio de espera (subir, cambiar, quitar) y su título.
- Cómo conectar: por cabina y por programa (ZaraRadio por SHOUTcast, BUTT, RadioBOSS, Mixxx, FFmpeg) con cada dato
  para copiar, y la dirección para TuneIn, M3U, PLS y `status-json.xsl`.
- Ajustes: puertos (SHOUTcast siguiente/otro/apagado), arranque del oyente (0, 1, 2, 5 s), títulos ICY, límite,
  dirección pública, y en qué direcciones escucha.

Detector de silencio (2026-12-23): por emisora (apagado, 10 s, 30 s, 1 min, 2 min; la API acepta 5 a 3600 s). Lee
cada trama sin decodificar: en MP3 la información lateral (ganancia global y tablas de Huffman acotan el nivel; umbral
calibrado con LAME a 64, 128 y 320 kbps: −60 dBFS siempre es silencio, −40 dBFS nunca), en AAC que todas las bandas usen
el libro cero (silencio digital). Opus/Vorbis no se leen. Una cabina en silencio cede el aire como una que dejó de
mandar (a la siguiente o al audio de espera) y lo recupera al volver el sonido (3 tramas seguidas); si todas callan,
sigue la de más prioridad. Queda en el registro (`radio.silence`, `radio.sound`), en la cabina («En silencio») y en el
inicio. Código: `agent/modules/radio/silence.go`.

Ingesta SRT (2026-12-23): puerto UDP 8890 (ajustes: 8890, otro o apagado). La cabina manda MPEG-TS (OBS, vMix, FFmpeg,
equipos de hardware); se toma la primera pista AAC (ADTS) o MPEG audio del primer programa y el video se descarta.
Stream ID `<montaje>:<contraseña>` (también `publish:<montaje>:<contraseña>`), con o sin cifrado; o solo `<montaje>`
cifrado, con la contraseña de la cabina como passphrase (10 a 79 caracteres). Mismas prioridades, bloqueo por
contraseñas fallidas y detector de silencio que Icecast. Sin pista legible en 10 s, se corta. Código:
`agent/modules/radio/srt.go`, `tsaudio.go`; guía «SRT (OBS, vMix…)» en «Cómo conectar».

Relevo y reenvío (2026-12-23):
- Relevo: una entrada con dirección (`url`) en vez de contraseña. La emisora jala ese stream (Icecast, SHOUTcast v1
  con «ICY 200 OK», otro Nodo Radio, HTTP simple; http o https, hasta 3 redirecciones) y lo trata como una cabina con
  su prioridad, títulos ICY incluidos. Se reconecta solo (2 s, duplicando hasta 30 s).
- Reenvío: `forwards` de la emisora (hasta 10): empuja lo que sale al aire a otro Icecast como fuente (SOURCE, usuario
  `source` por defecto) con los datos de la emisora y los títulos por `/admin/metadata`. Solo conecta con la emisora al
  aire; se reconecta solo. No cuenta como oyente.
- Estado de cada enlace en `links` de la vista de la emisora; el panel lo muestra con el error traducido.
- Código: `agent/modules/radio/relay.go`; panel: tipo de entrada «Cabina / Relevo» y `ForwardsEditor.tsx`.

Transcodificación (2026-12-23):
- `outputs` de la emisora (hasta 5): otras calidades en su propio punto de montaje (MP3, AAC o Opus, kbps, mono).
  FFmpeg, como programa aparte (LGPL: aac nativo, libmp3lame, libopus), lee lo que está al aire por stdin y escribe la
  salida por stdout con el mínimo búfer; la salida se sirve como una emisora (oyentes, listas, status-json, títulos).
- Corre solo con la emisora al aire; si las cabinas cambian de formato, FFmpeg arranca de nuevo y los oyentes siguen.
- Estado en `links["out/<id>"]` y `outputsLive`; `settings.transcode` dice si hay FFmpeg en el servidor.
- Código: `agent/modules/radio/transcode.go`; panel: `OutputsEditor.tsx` y `StationOutputs.tsx`.

Licencia y modo demo (2026-12-23):
- La licencia `radio` sale del servicio Nodo, el mismo que da las licencias de Nodo TV. La licencia del servicio
  tiene un plan de radio opcional (`radio: {stations, listeners, outputs}`, 0 sin límite). Nodo Radio pregunta
  `POST /api/v1/radio/check` al arrancar y una vez al día, con respuesta firmada (Ed25519, nonce, hora) e informa
  emisoras y pico de oyentes (se ve en «Equipos Nodo»). `until` = días de autorización del servicio.
- Sin licencia: modo demo con 1 emisora, 10 oyentes a la vez y 1 calidad. Licencia que no vale (vencida,
  suspendida, sin radio, o sin respuesta pasado `until`): nada sale del aire; siguen los límites del último plan
  (o los de la demo si nunca hubo uno) y no se pueden crear emisoras ni calidades nuevas.
- La dirección y la clave del servicio entran al compilar (`-X nodo/agent/modules/radio.serviceURL/serviceKey`,
  las mismas variables `NODO_SERVICE_URL`/`NODO_SERVICE_KEY` de `scripts/release.sh`). Sin ellas, demo.
- Panel: tarjeta de radio en Administración → Licencias, junto a la de Nodo TV (estado, uso contra límites, clave, revisar, quitar), aviso en
  Emisoras y en Inicio; en el servicio, «Incluye Nodo Radio» en el formulario de licencias.

Pruebas e2e del panel (2026-12-23): `e2e/radio.e2e.cjs` arranca su propio agente radio (demo) y recorre emisora nueva,
guía, cabina FFmpeg al aire, calidad AAC, relevo que no conecta, tarjeta de licencia, vista de celular y borrado.

Prueba de carga (2026-12-23): `scripts/radio-load.sh` (Linux/WSL) levanta un servicio Nodo local, un agente radio con
licencia sin límites, una cabina FFmpeg MP3 128 kbit/s y `agent/tools/radio-load` con N oyentes en 127.0.0.1.
Resultado con 10 000 oyentes (WSL2, 12 hilos; la herramienta de carga corre en la misma máquina):

| | antes | después |
|---|---|---|
| Conectados / fallos / cortes > 2 s | 10 000 / 0 / 0 | 10 000 / 0 / 0 |
| Caudal del 1 % más lento | 92 % | 96 % |
| Primer byte de audio p50 / p99 | 49 ms / 198 ms | 0,5 ms / 5,6 ms |
| CPU del agente (media) | 375 % (≈ 4 núcleos) | 110 % (≈ 1 núcleo) |
| Memoria del agente (pico) | 508 MiB | 185 MiB |
| Con títulos ICY (`Icy-MetaData: 1`) | — | igual: 114 %, 183 MiB |

Salen ≈ 1,28 Gbit/s. Lo que cambió en el camino de cada oyente: con muchos oyentes las escrituras se espacian
(1 ms por cada 50 oyentes del servidor, hasta 200 ms con 10 000: el mismo audio en menos escrituras más grandes; con
pocos oyentes cada trama sale al instante y un oyente atrasado se pone al día sin esperar), un temporizador por oyente
en vez de uno nuevo en cada espera, el plazo de escritura se renueva cada 5 s y no en cada escritura, y los búferes se
toman del pool solo mientras se lee y escribe. La prueba encontró un error propio (un búfer de títulos volvía vacío al
pool y dejaba mudo al siguiente oyente) antes de subirlo: lo cubre `TestListenersWithAndWithoutTitles`.

El hito 2 está completo.
- Puerto de radio por defecto 8000 (Icecast) y 8001 (SHOUTcast v1); se cambian en los ajustes.

## Hito 3: codificador, el motor (2026-12-23)

`apps/radio-encoder` (módulo Go `nodo/radioenc`, aparte del agente): `capture` (WASAPI en Go sin C: entradas y
*loopback* de salidas, formato pedido a Windows o el de mezcla del dispositivo, silencio cuando la salida no suena,
hilo «Pro Audio»; tono de prueba; medidor pico/RMS/saturación) y `engine` (una entrada, varias salidas, cada una con
su FFmpeg aparte; Icecast PUT con vuelta a SOURCE, TLS, SRT en MPEG-TS; al aire/fuera del aire; reconexión 1 s → 30 s
desde el directo; títulos a mano o leídos del archivo de ZaraRadio/RadioBOSS en UTF-8 o Windows-1252). Comando
`nodo-radio-encoder devices | run`. Probado contra un agente Nodo Radio real en Windows: *loopback* de los altavoces
por Icecast MP3 128 k con el título del archivo, tono por SRT AAC 96 k, clave equivocada, y el agente apagado y
vuelto a levantar con la cabina al aire (se reconecta sola). Pruebas en Windows y Linux.

## Hito 3: la ventana, Red y la cabina en la nube (2026-12-23)

- **Interfaz** en `src/booth` (HeroUI, textos en `src/i18n/es/booth.ts`), compilada con `npm run build:booth` a
  `apps/radio-encoder/web/dist` y metida en el programa. Pantallas: Al aire (botón grande, niveles, «suena ahora» a
  mano o desde archivo, estado de cada salida), Audio (entrada, con la ayuda para radios con consola), Salidas
  (servidor en campos simples o dirección pegada, formato, calidad, mono, activa; datos de la emisora) y Red.
- **Red**: «Probar conexión» (nombre, conexión, clave) y «Medir subida» sin salir al aire, contra lo que usa la
  salida, con la latencia SRT recomendada (4 × ida y vuelta); en el aire, ida y vuelta, pérdida, reenviados, búfer
  y reconexiones de cada salida SRT. El servidor responde con `POST /nodo/check` en el puerto de radio y el modo SRT
  `check:<emisora>:<clave>` (cuenta lo recibido cada 250 ms): la prueba va por el mismo camino que el audio (túnel
  incluido); las claves equivocadas cuentan como las de una fuente. Icecast ajeno: solo nombre y conexión.
- **Ventana** (`nodo-radio-encoder` sin argumentos): API local en 127.0.0.1 con una llave de un solo uso en la
  primera dirección y luego una cookie; rechaza otros nombres (rebinding) y cambios sin JSON o de otro origen. Una
  sola instancia. Ajustes en `%APPDATA%\NodoRadio\cabina.json` (solo del usuario, guardan las claves).
- **Cabina en la nube**: `nodo-radio-encoder serve -listen … -settings …` con la misma interfaz detrás de una clave
  (`nodo-radio-encoder password`, PBKDF2; 5 intentos por minuto y dirección). Poner HTTPS delante si no es local.
- **Siempre en línea**: la cabina recuerda si estaba al aire y vuelve sola tras un reinicio o un corte de luz.
- Probado: cabina en la nube contra un agente Nodo Radio real, al aire por SRT y por Icecast, título, prueba de
  conexión y de subida por los dos caminos sin cortar lo que estaba al aire, reinicio con vuelta sola al aire; la
  ventana abre en Windows 11. Arreglado de paso: la clave SRT con «:» se veía en parte en la dirección mostrada, y
  un rechazo SRT por entrada ocupada se mostraba como clave equivocada.

Después, el mismo día: guardar ajustes ya no corta lo que no cambió (una salida igual sigue en su conexión; una
nueva o cambiada arranca, una quitada para; otra entrada se abre al momento y las salidas siguen desde ella); el
título también va por SRT, al puerto web de la emisora (`?meta=<puerto>`, 8000 por defecto, `0` para no enviarlo),
con la clave del stream id; y el puerto SRT por defecto de la cabina es el de Nodo Radio (8890). Probado contra el
agente real: título con acentos por SRT, y cambiar la otra salida sin que la SRT se reconecte.

Instalador de Windows (`apps/radio-encoder/build.sh`): «Nodo Radio Cabina», para el usuario y sin permisos de
administrador, con su propio FFmpeg LGPL de 3 MB solo de audio (AAC propio, LAME y libopus desde las fuentes firmadas
de Debian; sin red ni nada GPL) y los avisos de licencias. La ventana tiene la barra de título de Nodo Play con el
logo de Nodo Radio (brand/nodo-radio), un menú liviano con el estado al aire, «Buscar…» para el archivo de lo que
suena (el diálogo de Windows; el campo para escribirla sigue) y los errores de la página en `cabina.log`. Probado
instalado: los tres formatos al aire contra el agente con su FFmpeg, actualizar encima cierra la cabina abierta y al
abrir vuelve al aire, y desinstalar no deja nada. De paso: una cabina recién instalada abría vacía (salidas `null`).

Túnel WireGuard en la cabina (sección 5, 2026-12-23): Red → Túnel WireGuard toma el código de unión que el servidor
ya da a otro Nodo (Agregar sitio, «Otro Nodo o una cabina de Nodo Radio»); wireguard-go + netstack dentro del
proceso, registro con clave propia, salidas, prueba de Red y títulos por el túnel cuando apuntan a la dirección del
servidor en él, y «Pasar las salidas al túnel». Probado contra un agente Nodo Radio real como servidor de túnel: SRT
AAC e Icecast MP3 al aire por el túnel, títulos, subida de 199 Mbit/s y vuelta sola al aire al reabrir. Falta: el
servidor aún no ofrece «Fuentes solo por el túnel» ni ve el estado de la cabina por el túnel (punto 4). Las
conexiones fuera del túnel siguen valiendo (pedido del usuario, 2026-12-23): la cabina manda directo lo que no apunta
al túnel, y «Fuentes solo por el túnel» será una opción del servidor, apagada por defecto.

Automatización v1, primera parte (sección 4c, 2026-12-23): paquete `playout/` en la cabina. Biblioteca por carpetas
(etiquetas y duración con el FFmpeg de la cabina, guardada en `library.json`), medición de cada tema antes de su
turno (BS.1770 con compuertas, entrada/final del sonido, punto de mezcla donde el final bajó 12 dB, ganancia a
-16 LUFS), dos platos con mezcla en su punto, cola con hora prevista, modos automático y asistido, relleno al azar
sin repetir lo reciente ni el artista, registro de lo que sonó, títulos a las salidas al empezar a sonar, y vuelta
donde estaba al reabrir. Es la entrada «auto» del motor; páginas «Automatización» y «Biblioteca». El FFmpeg de la
cabina ahora decodifica MP3, AAC/ALAC, FLAC, Vorbis, Opus y PCM. Falta de la v1: cartuchera, eventos a hora fija,
micrófono con ducking, informe del registro y salida de monitor (WASAPI render); marcas editables con forma de onda.

Automatización v1, segunda parte (2026-12-23): cartuchera (8 páginas de 12 teclas, F1–F12, cada tecla con o sin
bajar la música), micrófono sobre la automatización con la música baja (cualquier entrada, remuestreada a 48 kHz,
búfer acotado a 0,25 s), eventos a hora fija (archivo, lista M3U/PLS, hora locutada, arrancar, parar, modo; esperar
el final del tema o cortarlo) y registro de emisión diario en CSV descargable. Páginas «Cartuchera» y «Eventos», y
tarjeta del micrófono en «Automatización». Probado al aire contra el agente: la cortina bajó la música 12 dB y volvió,
la cuña del evento cortó el tema en su minuto y el micrófono entró sobre la música. Falta de la v1: salida de monitor
(WASAPI render), marcas editables con forma de onda, categorías y rotación por reloj.

Automatización v1, tercera parte (2026-12-23): monitor (el aire en los parlantes o audífonos de la cabina, WASAPI
render en modo compartido, en silencio con el micrófono abierto salvo que se pida lo contrario; `capture/render*.go`,
`booth/monitor.go`), categorías (subcarpetas de primer nivel de la biblioteca, con filtro en Biblioteca) y relojes de
rotación (`playout/rotation.go`: lista de categorías en orden, por horas). Probado al aire: la cola y el registro
siguieron Éxitos → Baladas → Identificaciones. Falta de la v1: marcas editables con forma de onda.

Automatización v1, cuarta parte (2026-12-23): marcas a mano con forma de onda (`playout/marks.go`, editor en
Biblioteca): entrada, mezcla, final y ajuste de volumen por tema, vistas de cerca, y escucha previa con el volumen y el
fundido del aire. Probado al aire: un tema marcado entró en su segundo 3, el siguiente entró en la marca de mezcla y el
final se apagó en sus 2 s. Con esto la v1 de la automatización está completa.

## Versión completa (1.0): lista del ciclo (2026-12-23)

El usuario pidió seguir hasta una versión completa («tienes control total, mejora, propone, implementa, optimiza»).
Esta es la lista cerrada, en orden; lo demás de este plan queda para después de la 1.0.

1. [x] Cabina de todos los días: queda junto al reloj al cerrar la ventana, abre con Windows, no deja suspender el
   equipo al aire, relectura sola de la biblioteca sin perder marcas si falta un disco, clave de la nube desde Ajustes.
2. [x] Procesado del aire: nivelador (AGC) y limitador para cualquier entrada, también ZaraRadio y la consola
   (`apps/radio-encoder/process`, 0,4 % de un núcleo). Medido en un oyente: un pasaje a -34,6 LUFS salió a -24 y el
   fuerte entre -13 y -15, con el pico real en -1,2 dBFS.
3. [x] Listas y tandas: guardar y cargar listas (M3U/PLS), cuñas con anunciante y vigencia, tandas por hora, todas o por
   turnos, e informe por anunciante sacado de lo que sonó. Medido en un oyente: cortina 2,0 s, cuñas 6,0 y 5,0 s.
4. [x] Servidor: grabación del aire en bloques de 1 h con retención y descarga (`agent/modules/radio/record.go` y
   `recordings.go`). El audio se guarda tal cual, sin recodificar, en `radio-rec/<emisora>/<día>/<hora>.<formato>`
   dentro de los datos del agente (esa carpeta puede ser un disco aparte). Corta en la hora del servidor, al cambiar de
   formato y tras 5 s sin audio; guarda 30 días si no se dice otra cosa, con tope de GB opcional, y deja de grabar con
   aviso cuando quedan menos de 2 GB libres. Comprobado: la suma de los archivos es, byte a byte, lo que salió al aire.
5. [x] Servidor: estadísticas de oyentes en el tiempo, con CSV (`agent/modules/radio/stats.go` y `stats_api.go`; página
   Audiencia). Cuenta cada 10 s en tramos de 5 min y guarda un archivo por día en `radio-stats/<emisora>/`, tres años.
   Una escucha vale desde los 10 s. Los oyentes distintos se separan con una huella con sal propia de cada día, que se
   borra al terminar: no se guarda ninguna dirección. Medido con oyentes reales: 89 de 105 s escuchados, porque a cada
   escucha se le pierden al irse hasta 10 s (unos 5 en promedio).
6. [x] Servidor: página pública de la emisora con reproductor, lo que suena y los últimos temas; para incrustar
   (`agent/modules/radio/page.go`, `page.html`, `page.css`, `page.js`). En el puerto de radio: `/escuchar/<montaje>`,
   `/mini` para poner en otra web (`?tema=claro|oscuro`), `/datos` y `/logo`. Apagada mientras no se active. Se
   reconecta sola y sus direcciones son relativas: sirve detrás de un proxy con https, que hace falta para ponerla en
   una web https. Los últimos temas viven en memoria: se vacían al reiniciar el agente.
7. [x] Servidor: HLS de audio (`agent/modules/radio/hls.go`), siempre disponible para MP3 y AAC: `<dirección>.m3u8` con
   la emisora y sus otras calidades. Los segmentos de 6 s son tramos del anillo («packed audio» con su hora en ID3): no
   se recodifica ni se guarda nada aparte. Un oyente es quien pidió la lista en los últimos 25 s, y cuenta para los
   límites, la licencia y la audiencia. La página pública lo usa en Safari y, si falla, pasa al stream normal. Probado
   con FFmpeg, hls.js y el HLS propio de Chrome; falta un iPhone real.
8. [x] Servidor: avisos y lista de emergencia.
   - Avisos (`agent/modules/radio/alerts.go`, envío común en `agent/internal/notify`): a Telegram o a un webhook cuando
     una emisora se queda sin cabina, sale en silencio, o se va una cabina marcada con «Avisar si se desconecta», y otra
     vez al volver. Solo se avisa de lo que ya se vio funcionando; por defecto a los 2 minutos.
   - El audio de espera es una lista de hasta 50 audios (`hold.go`), en orden o al azar, con el nombre de cada uno como
     título. Cambiarla no corta el aire. El primero queda donde lo buscan las versiones viejas del agente.
9. [x] Cabina: aviso de versión nueva y copia de los ajustes.
   - Versión nueva: el administrador sube el instalador en Radio → Ajustes («Programa de las cabinas»,
     `agent/modules/radio/cabina.go`); el servidor lee la versión del propio archivo y las cabinas la preguntan en
     `/nodo/cabina` con la clave de su entrada (`booth/update.go`), al minuto de abrir y cada 6 h. La ventana lo
     descarga a la carpeta de descargas, comprueba el SHA-256 y lo muestra; abrirlo lo decide la persona. La cabina en
     la nube solo avisa. Una versión sin número (compilación de desarrollo) no avisa.
   - Copia: un archivo con los ajustes y los archivos de la automatización (`booth/backup.go`). Lleva las claves de las
     salidas; no lleva el túnel, la clave de la nube ni los audios. Restaurar pide estar fuera del aire, revisa todo
     antes de tocar nada y deja lo anterior en `cabina-antes.json`.
10. [x] Revisión final: código, seguridad, carga, e2e del panel y de la cabina, guía de uso.
    - [x] Revisión del servidor (2026-12-24). Corregido: cambiar el puerto de radio podía dejar colgado el módulo;
      cabeceras de petición sin límite de tamaño; probar claves sin decir la emisora no contaba como intento;
      `X-Forwarded-For` falseable detrás de un proxy (vale la última dirección, la que escribe el proxy); sin tope de
      conexiones (50 000 en total, 2 000 por dirección); pedir una vez la lista HLS ocupaba un lugar de oyente; el puerto
      SRT no cambiaba hasta reiniciar; un relevo volvía a su prioridad anterior al reconectar; borrar una emisora con un
      relevo trabado tardaba 10 s; el tipo de contenido de una fuente podía ser HTML; archivos sin asegurar en disco
      ante un corte de luz (y `radio.json.bak`, la copia del último arranque).
    - [x] Carga: 10 000 oyentes y 1 243 por HLS, con títulos y grabando: sin cortes, primer byte p99 4 ms, 129 % de
      CPU (100 % es un núcleo) y 211 MiB de pico.
    - [x] Cabina: corregido lo que encontró su revisión (2026-12-24). Una salida quedaba muda y «al aire» para siempre si
      la red se atascaba; ajustes dañados por un corte de luz (`keep/`: disco asegurado y copia `.bak`), y la copia de
      seguridad que se negaba a salir con un archivo dañado; una medida cortada recortaba el tema al aire; una muestra
      NaN o infinita tumbaba MP3 y AAC; al despertar la computadora podía pedir gigas de silencio; un disco de red caído
      frenaba eventos, publicidad y arranque; un archivo que no contesta dejaba la emisora muda; la clave de la nube se
      podía probar en ráfaga; listas y título podían leer otros archivos del servidor; micrófono abierto dos veces,
      SIGTERM, disco lleno al salir del aire, tema perdido al cerrar en la mezcla y otros menores.
    - [ ] Firma propia del instalador: hoy la cabina comprueba que llegó entero, no quién lo hizo. Va con el certificado,
      que lo pone el usuario.
    - [x] e2e del panel (`e2e/radio.e2e.cjs`) y de la cabina (`e2e/booth.e2e.cjs`), y la guía de uso
      ([docs/nodo-radio-guia.md](../../docs/nodo-radio-guia.md)). La prueba de la cabina encontró que, tras una clave
      equivocada, la correcta no entraba hasta recargar la página: corregido.

Necesita al usuario: certificado para firmar el instalador, la release y oír el monitor en una cabina real.

**Hora incluida y páginas por pestañas (24 de diciembre de 2026).** La cabina trae sus propias voces para decir la hora
(`playout/hora`), un locutor y una locutora hechos con Qwen3-TTS (Apache 2.0); solo se reparten los audios. Se
eligen en Automatización → Rotación. Cómo se grabaron: `apps/radio-encoder/voice/README.md`. Se arma al
salir al aire, no al encolarse. Botón «Decir la hora», eventos que se repiten cada hora, media hora o 15 minutos, y
la opción de que suene sobre la música. Las páginas Automatización, Publicidad, Biblioteca, Audio, Salidas, Red y Ajustes van por
pestañas (`src/booth/PageTabs.tsx`), y el menú, las pestañas y las filas marcan dónde está el cursor.

**Aire real y funciones nuevas (24 de diciembre de 2026).** Entrar y cortar el aire piden confirmación, y la cabina dice
«Al aire» solo si un servidor recibe su sonido («Conectando», «Sin conexión»; sin salidas no deja entrar). Tras mirar qué
hace ZaraRadio (solo las ideas), la automatización suma:
- [x] Parar al terminar el tema (`Player.StopAfter`).
- [x] Conectar con otra radio unos minutos, en el momento o por evento (`playout/relay.go`, `playout/hls.go`): MP3, AAC, Ogg,
  SHOUTcast viejo, listas y HLS (TS, AAC, MP4 fragmentado, AES-128; en vivo o grabado). La conexión la hace la cabina en Go; su
  FFmpeg sigue sin red y solo suma el lector de MPEG-TS. Reconecta en cortes de hasta 5 s; si no vuelve, sigue la música.
- [x] Identificación sobre la música cada tantos temas (`playout/ident.go`) y teclas de cartuchera en bucle.
- [x] Títulos de la otra radio (ICY y `#EXTINF`), «Suena ahora» automático o manual, y micrófono con nivel, música bajo la voz,
  prueba sin salir al aire, silencio y escucha propia (`e2e/booth-mic.e2e.cjs`).
- [ ] Para después: decir la temperatura (pide un servicio del tiempo), una entrada de línea por unos minutos y tonos DTMF.
