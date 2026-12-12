# Plan: lector HLS nativo en Go (`#native=1`)

Estado: M1, M2 y M3 hechos. M3: el lector renumera el CC por PID en cada discontinuidad y marca el *discontinuity indicator* (el analizador de entrada ya no cuenta pérdidas falsas); `hls` en el estado de la entrada. El reenvío de PAT/PMT tras un salto se descartó: el estabilizador ya emite los suyos cada 100 ms. Pendiente: M4 (panel, AES-128, ayuda). Regla de diseño: **práctico, seguro, fluido y robusto**.
Opcional, apagado por defecto; cada usuario decide si lo activa.

## 1. Punto de partida (código actual)

- `media.NewInput` (`agent/internal/media/media.go`): una URL `http(s)://…m3u8` crea un `ffmpegInput` y le copia `#ua`, `#variant`,
  `#referer`, `#cookies`, `#headers` (`parseHTTPOpts`, `ValidateVariant`).
- `ffmpegInput.Run` (`ffmpeg.go`): resuelve la variante con `resolveVariant` (el agente baja el master, `parseMaster`/`chooseVariant`),
  lanza `ffmpeg -re -i … -c copy -f mpegts pipe:1` y pasa la salida por `Aligner` hacia `emit`.
- Interfaz: `media.Input{ Run(ctx, emit func([]byte)) error }`. Los trozos son múltiplos de 188 bytes y empiezan en sync byte.
- `service.Runtime.readInput` llama a `Run` en bucle; si devuelve error lo manda por `r.errs` (→ `InputStatus.LastError`) y reintenta tras
  `restartBackoff` (2 s). Opcionalmente implementa `media.LinkReporter` (hoy solo SRT) para `InputStatus.Link`.
- `media.Redact` oculta tokens, JWT, cookies y headers en cualquier texto. `Redact(in.url)` ya se usa en los errores.
- El estabilizador reescribe el CC por PID de salida, así que un salto de CC en la entrada solo suma a `CCErrors` de la entrada; la
  discontinuidad en salida solo se marca al cambiar de entrada (`SetProgram(..., switched)` → `pendingDisc`). El buffer de continuidad
  (`playout.go`) absorbe huecos si el usuario lo activó.
- Debilidades de FFmpeg a resolver: segfault de 3.4.11 con ciertos HLS (ch76), error opaco ("Server returned 4XX"), un proceso por canal,
  token visible en la línea de comandos del proceso, sin control fino de reintentos ni de qué hacer ante token vencido.

## 2. Objetivos y no objetivos

Objetivos
1. Leer HLS de segmentos MPEG-TS (el caso del 95 % de las fuentes IPTV) sin FFmpeg.
2. Errores precisos y redactados (4xx, reset, token vencido, lista detenida) y recuperación automática.
3. Entregar bytes TS con ritmo estable (el estabilizador, el buffer y el UDP pacing ya existen).
4. Cero cambios de comportamiento si no se activa; si el lector nativo no puede con una fuente, cae a FFmpeg con aviso visible.

No objetivos (fase inicial)
- Transcodificar o remuxar. fMP4/CMAF, DASH, DRM, SAMPLE-AES y subtítulos WebVTT → FFmpeg.
- LL-HLS (partes, preload hints, blocking reload): se reconoce y se cae a FFmpeg.
- Reproducir VOD completo o seek. Solo vivo (y VOD corto se lee de principio a fin una vez).
- Sustituir `-ffmpeg` para otras fuentes (RTSP, RTMP…).

## 3. Activación

- `#native=1` por URL (también `#native=0` explícito; ausente = FFmpeg, como hoy). Se valida en `NewInput` junto con `#variant`.
- Futuro opcional: `Service.HLSNative` (interruptor por canal en el editor) y `-hls-native` global del agente. Todos APAGADOS por defecto.
  Precedencia: `#native=` de la URL > interruptor del canal > flag global.
- Fallback automático a FFmpeg cuando la primera descarga del master/media revela algo no soportado:
  `#EXT-X-MAP` (fMP4), segmentos `.m4s`/`.mp4`/`.cmfv`, `#EXT-X-KEY:METHOD=SAMPLE-AES` o `KEYFORMAT` ≠ identity, `#EXT-X-PART*` / `SERVER-CONTROL`
  (LL-HLS), `#EXT-X-VERSION` > 7 con tags desconocidos críticos, segmento que no empieza con sync TS tras 3 intentos, DASH (`.mpd`).
  El motivo se guarda en `Status.Input.Notice` (campo nuevo, ver §9) y en el historial (`Config.Notify`, nivel info) una vez por arranque.
  Con `#native=strict` no hay fallback: falla con error claro (para pruebas).
- El fallback es sticky durante la vida del proceso del servicio: no se alterna entre motores en cada reinicio.

## 4. Estructura de paquetes

```
agent/internal/media/hls/          paquete nuevo, sin dependencias hacia service/
  playlist.go   parseo de master y media (puro, sin red) + fuzz
  fetch.go      cliente HTTP, cabeceras, reintentos, redirecciones
  reader.go     Reader: bucle de vivo, ventana, prefetch
  tsfix.go      comprobación de sync y marcas de discontinuidad
  errors.go     taxonomía de errores
  *_test.go     httptest + fixtures
agent/internal/media/hlsnative.go  adaptador: tipo nativeHLSInput que implementa media.Input (+ LinkReporter-like stats)
```

- El paquete `hls` no importa `media` (evita ciclo). Para no duplicar, `parseMaster`, `chooseVariant`, `attrs`, `httpOpts`, `variantHeight`
  se mueven (o se exportan) a `hls` en M1 y `hlsopts.go` los reutiliza; los tests existentes (`hlsopts_test.go`, `hls_test.go`) se mantienen verdes
  como prueba de no regresión del camino FFmpeg.
- Interfaz mínima del lector:

```go
type Options struct {
    URL        string
    Variant    string            // "", best, worst, 720, <=720 (misma semántica)
    UserAgent  string
    Headers    http.Header       // referer/cookies/headers ya validados
    Redact     func(string) string
    Notify     func(level, msg string)
}
type Reader struct{ … }
func New(o Options) *Reader
func (r *Reader) Run(ctx context.Context, emit func([]byte)) error // misma firma que media.Input
func (r *Reader) Stats() Stats                                      // para estado/panel
var ErrUnsupported = errors.New("hls: unsupported feature")        // errors.Is → fallback a FFmpeg
```

- `nativeHLSInput.Run` crea un `Reader`, y si `Run` devuelve `ErrUnsupported` (envuelto con el motivo) y no es strict, delega **en el mismo
  objeto** a `ffmpegInput.Run` (misma URL, mismas opciones). `Aligner` se usa igual que en FFmpeg para garantizar trozos alineados a 188.

## 5. Parseo de listas

Media playlist: `#EXTM3U`, `#EXT-X-VERSION`, `#EXT-X-TARGETDURATION`, `#EXT-X-MEDIA-SEQUENCE` (def. 0), `#EXT-X-DISCONTINUITY-SEQUENCE`,
`#EXTINF:<dur>[,title]`, `#EXT-X-DISCONTINUITY`, `#EXT-X-ENDLIST`, `#EXT-X-PLAYLIST-TYPE`, `#EXT-X-BYTERANGE:n[@o]` (implícito: offset = fin
del anterior), `#EXT-X-PROGRAM-DATE-TIME` (se guarda, no se usa), `#EXT-X-KEY` y `#EXT-X-MAP` (detección; ver abajo).
Reglas: tolerar CRLF, BOM, líneas en blanco, tags desconocidos (se ignoran salvo los críticos de §3), URIs relativas/absolutas resueltas con la URL
final tras redirecciones (`resp.Request.URL`), query de la lista **heredada** en segmentos relativos si el proveedor lo exige (opción
`#hlsquery=inherit`, off por defecto; muchos CDN firman cada URI por separado). Límites: 4 MiB por lista, 20 000 segmentos por lista, 4096 B por URI.
Master: reutiliza `parseMaster`/`chooseVariant` (mismas reglas `best|worst|720|<=720`), con `EXT-X-MEDIA TYPE=AUDIO URI=` → audio separado:
**no soportado** → fallback a FFmpeg (FFmpeg tampoco lo hace con URL de rendición, pero sí con el master completo).
Si la URL ya es media playlist (sin `EXT-X-STREAM-INF`), se usa tal cual.
AES-128 (fase 2): `METHOD=AES-128`, `URI`, `IV` (o secuencia como IV big-endian de 16 bytes). Clave de 16 B bajada con **las mismas cabeceras y
política de redirección**, cacheada por URI (máx. 4), nunca registrada ni enviada al estado; descifrado CBC con `crypto/aes`, PKCS7 al final del segmento.
SAMPLE-AES queda fuera.

## 6. Selección de variante

Se reutiliza `resolveVariant` como lógica: al arrancar y **tras cada fallo duro** (§7) se vuelve a pedir el master (el token/URL de rendición puede
haber cambiado). Si el master no se puede bajar pero ya había una rendición, se sigue con ella. `variant` se fija durante la vida de la conexión
(sin cambio adaptativo: ABR no es objetivo, al ser un reenvío fijo). Si el master falla con 4xx persistente → error `auth`.

## 7. Algoritmo de borde en vivo

```
state: seqNext (próximo MEDIA-SEQUENCE a emitir), lastGood time, playlist cache
start:   leer media playlist. Si ENDLIST o PLAYLIST-TYPE:VOD → modo VOD: bajar todos en orden y terminar con error "input ended" (el runtime reintenta).
         Vivo: empezar `liveOffset` segmentos antes del final (def. 3, o ≥ 9 s; mínimo 1) → seqNext = max(first, last-liveOffset+1).
loop:
  1. emitir (en orden) todos los segmentos con seq ≥ seqNext que estén en la lista, con prefetch del siguiente.
  2. esperar reloadInterval = targetDuration/2 (mín. 500 ms, máx. 6 s); si la lista no avanzó (misma última seq) → intervalos
     sucesivos ×1, ×1.5, ×2 hasta targetDuration; la lista "congelada" > 3×targetDuration (mín. 15 s) → error `stalled`.
  3. recargar con If-None-Match/If-Modified-Since si el servidor da ETag/Last-Modified (304 → no cambió). No usar `_HLS_msn`.
  4. si first > seqNext (la ventana avanzó más que nosotros: gap): contar `skipped = first - seqNext`, saltar a first, marcar discontinuidad (§8),
     avisar (rate-limited) y seguir. Si MEDIA-SEQUENCE retrocede o la lista cambia de "época" (DISCONTINUITY-SEQUENCE retrocede, lista vacía
     tras tener segmentos, o `seqNext > last+1`): reiniciar el borde como en `start` + marca de discontinuidad.
  5. Duplicados: se descartan por seq (y por URI+byterange si la seq es poco fiable, ej. proveedores que reinician en 0).
pacing: igual que `-re` actual. Los segmentos se emiten "a ritmo": se reparte cada segmento en trozos de ≤ 64×188 B con deadline calculado
  a partir de la duración EXTINF y del tamaño (bytes/duración = bitrate medio del segmento), con tope: si vamos > 2 segmentos atrasados respecto a
  su reloj, se emite sin esperar (no acumular retraso). Así el estabilizador y el CBR automático ven un flujo estable y no ráfagas de 6 s.
```
Valores por defecto configurables solo por constantes internas (no se exponen opciones nuevas en M1–M2; `#hlsdelay=N` en M3 si hace falta).

## 8. Descarga de segmentos

- Un `http.Client` por lector: `Transport` con keep-alive, `MaxIdleConnsPerHost=2`, `ResponseHeaderTimeout 8 s`, `TLSHandshakeTimeout 8 s`,
  timeout total por segmento = max(10 s, 3×duración) con cancelación por `ctx`; HTTP/2 permitido; compresión desactivada para segmentos.
- Cabeceras: `User-Agent` (`#ua` > `Config.UserAgent` > `defaultHTTPUserAgent`), `Referer`, `Cookie`, `#headers` — mismo conjunto que `ffmpegHeaders`.
  Si `Set-Cookie` llega, **no** se acepta (sin jar), igual que hoy con FFmpeg salvo `-cookies`. Redirecciones: máx. 5, solo http/https, y las
  cabeceras sensibles se quitan al cambiar de host (lógica ya existente en `resolveVariant`, se extrae a una función compartida).
- Política por código:
  - 200/206: ok. 304 en lista: sin cambios.
  - 401/403 en **lista/master**: token vencido o bloqueo → refrescar master una vez (puede traer URL nueva) y reintentar; si persiste → error `auth`
    (`lastError: "HLS: acceso denegado (403)"`), backoff exponencial 2→4→8→16→30 s, sin martillar al proveedor.
  - 401/403 en **segmento**: igual (re-resolver playlist una vez, saltar al borde, marcar discontinuidad); 3 seguidos → error `auth` y reconexión.
  - 404/410 en segmento: el segmento ya salió de la ventana → saltar al siguiente (cuenta `skipped`); 5 seguidos o 404 en la lista → error `gone`.
  - 429 / 503: respetar `Retry-After` (máx. 30 s), backoff.
  - 5xx / reset / timeout / EOF corto (menos bytes que `Content-Length`): reintento del mismo segmento hasta 2 veces (0,5 s, 1 s), luego se descarta
    y se salta (con discontinuidad).
- Prefetch: el siguiente segmento se baja mientras se emite el actual (1 en vuelo, 2 si el servidor es lento y vamos por detrás). Memoria acotada:
  máx. 2 segmentos en RAM × `maxSegmentBytes` (def. 32 MiB; mayor → error `segment-too-large`, el segmento se descarta). Se streamean directamente al
  `emit` sin acumular cuando no hace falta descifrar.
- Todo texto de error y log pasa por `media.Redact`; las URLs de segmentos y de claves nunca se escriben tal cual en errores.

## 9. TS: sincronía y discontinuidades

- Cada segmento debe empezar con 0x47 y repetirse cada 188 B (comprobar los 3 primeros). Si no: buscar el primer sync válido (resync con 3 coincidencias,
  como `Aligner`); si no hay ninguno en los primeros 4 KiB → segmento inválido (`bad-segment`; cuenta, se salta). Los restos no alineados al final se
  descartan. Segmentos con relleno de 0x00 o cabecera ID3 al principio: se recortan hasta el primer sync.
- El estabilizador reescribe el CC de salida, así que el CC de entrada solo debe ser coherente **dentro** de un segmento; los saltos entre segmentos
  contiguos son normales y solo suman al contador informativo.
- Cuando el lector cambia de contexto (gap, `#EXT-X-DISCONTINUITY`, reinicio del borde, reconexión) debe avisar al estabilizador. Dos opciones:
  1. (Recomendada, M3) `emit` ya recibe bytes; añadir al lector una señal `Discontinuity()` consultada por `readInput` mediante una interfaz opcional
     `media.DiscontinuityReporter{ TakeDiscontinuity() bool }`, y `Runtime` llama a un nuevo `Stabilizer.MarkDiscontinuity()` que reutiliza `pendingDisc`
     (mismo mecanismo de failover, sin tocar los PID).
  2. (M1/M2, simple y suficiente al principio) el lector pone el *discontinuity indicator* él mismo en el primer paquete con adaptation field de
     cada PID tras un gap (`ts.SetDiscontinuity` ya existe) y, tras una discontinuidad, antepone una copia de PAT/PMT si el segmento no empieza por
     ellas (se guardan los últimos PAT/PMT vistos, se reenvían una vez).
- `ts.Analyzer` por entrada ya mide `CCErrors`/PCR; no se duplica. El quality failover (`quality.go`) puede contar el gap como degradación: se
  documenta que `skipped` ≠ error de CC.

## 10. Errores, estado y métricas

Taxonomía (`hls.ErrKind`): `network` (reset, timeout, DNS), `auth` (401/403), `gone` (404/410 en lista), `stalled` (lista sin avanzar),
`bad-playlist`, `bad-segment`, `segment-too-large`, `unsupported` (→ fallback), `ended` (ENDLIST). Cada error lleva un texto corto en español-neutro
**sin URL**: p. ej. `HLS: acceso denegado (403)`; la URL redactada solo en logs de depuración.

Estado: `InputStatus.Link`-like nuevo `HLS *HLSStatus` (JSON `hls`, omitempty) vía interfaz `media.HLSReporter{ HLSStats() *HLSStats }`, igual que
`LinkReporter`: `{engine:"native"|"ffmpeg-fallback", variant, bandwidthKbps, mediaSequence, segments, skipped, retries, lastStatus, lagSegments,
reconnects, notice}`. Panel (M4): chip "HLS nativo", en el detalle `omitidos`, `reintentos`, y el `notice` del fallback. Nada de URLs de segmentos.
Historial (`Notify`): conexión/reconexión, salto de N segmentos (agrupado, máx. 1 aviso/30 s), fallback a FFmpeg (1 vez), error `auth` (1 vez por racha).
Métricas internas (contadores atómicos): bytes, segmentos, reintentos por código, tiempos de descarga p50/p95 (ventana de 60 s) → `lagSegments`.

## 11. Límites de recursos

Goroutines por lector: ≤ 3 (lista, descarga, emisión). RAM ≤ 2×`maxSegmentBytes` + lista (≤ 4 MiB). Descargas simultáneas por lector ≤ 2.
Sin ficheros temporales. Cancelación por `ctx` cierra todo (los `http.Request` llevan el `ctx`). Un `recover` envuelve el lector (como `r.guard`) y un
pánico se convierte en error + fallback a FFmpeg en el siguiente reinicio.

## 12. Estrategia de pruebas

1. **Parser (puro)**: tabla de listas reales anonimizadas (Wowza, nginx-rtmp, Akamai, Flussonic, tvheadend, listas con BYTERANGE, DISCONTINUITY, ENDLIST,
   CRLF, sin `#EXT-X-VERSION`). `Fuzz` con `go test -fuzz` sobre `parseMedia`/`parseMaster` (sin pánicos, límites respetados).
2. **Servidor httptest programable** (`hlsfake`): escenarios deterministas con reloj simulado:
   ventana deslizante normal; lista detenida; token vencido (403 tras N peticiones, URL nueva en el master); 404/410 de un segmento; DISCONTINUITY
   y reinicio de MEDIA-SEQUENCE; cambio de variante en el master; servidor lento (segmento > duración); segmento enorme; segmento truncado;
   `Retry-After`; redirección entre hosts (cabeceras quitadas); `Set-Cookie` ignorada; lista gigante.
3. **Comparación con FFmpeg** sobre la misma fixture (ya hay `hlsServer` con ffmpeg real en `hls_test.go`): mismos PID/PAT, mismos bytes de vídeo
   (hash de payload TS), el nativo no pierde ni duplica segmentos; test omitido si no hay ffmpeg.
4. **Integración con el servicio**: `Runtime` con una entrada nativa, caída del servidor y vuelta; con buffer de continuidad activado la salida no se
   interrumpe; fallback a FFmpeg con `#EXT-X-MAP` produce el aviso y datos.
5. **Redacción**: canarios en query/cookies/headers/segmentos; ningún texto de error/estado/historial/test log los contiene.
6. **Carrera y soak**: `go test -race` en el paquete; soak de 10 min con 20 lectores simultáneos contra el servidor falso (mide goroutines/RAM
   estables); `-count=20` en los tests con tiempo para cazar flakiness.

## 13. Tabla nativo vs FFmpeg

| Aspecto | FFmpeg (hoy) | Nativo (propuesto) |
|---|---|---|
| Procesos | 1 por canal HLS | 0 (goroutines) |
| Errores | texto opaco ("4XX") | taxonomía + estado |
| Token vencido | falla y reinicia con la misma URL | refresca master, reintenta con backoff |
| Token en `ps` | visible en argumentos | no |
| Segfault FFmpeg 3.4 | posible | no aplica |
| fMP4/CMAF, DASH, DRM | sí (según build) | no → fallback |
| AES-128 | sí | fase 2 |
| Audio en lista aparte | sí | no → fallback |
| Riesgo de regresión | probado en campo | nuevo, por eso opt-in |
| CPU / RAM | proceso + pipe | menor, acotada |

## 14. Hitos

- **M1 – Parser y cliente (≈2 días)**: paquete `hls`, parseo master/media, `Reader` en modo VOD y vivo simple, cabeceras/UA, errores tipados, tests
  de parser + fuzz + fixture ffmpeg. Aún sin conectar al servicio.
- **M2 – Integración opt-in (≈2 días)**: `#native=1` en `NewInput`, adaptador con fallback a FFmpeg y `Notify`, pacing, reglas 4xx/5xx/backoff, lista
  detenida, gap/skip, tests de servicio con servidor falso, README. Releasable (apagado por defecto).
- **M3 – Continuidad (≈2 días)**: marcas de discontinuidad hacia el estabilizador, PAT/PMT tras gap, refresco de master/token, prefetch adaptativo,
  límites de memoria, soak y -race, `HLSStatus` en el estado.
- **M4 – Panel y AES-128 (≈2 días)**: chip y detalle en el panel, interruptor por canal, AES-128, documentación en Ayuda (`addressHelp.ts`:
  `native`) con ejemplo verificado por `doc_examples_test.go`, e2e.
Total estimado 8–10 días de trabajo concentrado; cada hito se puede liberar sin el siguiente.

## 15. Riesgos y mitigaciones

- Comportamientos raros de CDN (listas que reinician la secuencia, tokens por segmento): fallback manual (`#native=0`) siempre disponible; pruebas con
  las fuentes reales del usuario antes de recomendarlo.
- Ritmo de emisión incorrecto (ráfagas o retraso acumulado): tope de retraso y pruebas de tasa con el CBR automático; el buffer es opcional.
- Falta de PAT/PMT tras gap puede confundir moduladores: M3 las reenvía.
- Fuga de secretos en logs: todo por `media.Redact`, tests con canarios.
- Carga extra al proveedor por recargas: ETag/304, intervalo ≥ targetDuration/2, backoff en errores.
- Más código propio que mantener: paquete aislado, interfaz mínima, fallback.

## 16. Criterios para hacerlo el motor por defecto (más adelante)

Todos a la vez, medidos sobre ≥ 7 días en ≥ 5 canales HLS reales del usuario, con FFmpeg como referencia en paralelo:
1. Tasa de reinicios de entrada ≤ la de FFmpeg y 0 pánicos/fugas de goroutines (estable en soak).
2. `skipped` ≤ 0,1 % de segmentos y 0 caídas de la salida UDP con buffer activado.
3. Sin diferencias de PID/PAT/PMT ni errores de CC adicionales frente a FFmpeg (comparación de hashes en la fixture).
4. Cero secretos en logs/estado (auditoría de canarios) y memoria acotada.
5. Fallback a FFmpeg funcionando en fMP4/SAMPLE-AES/LL-HLS/audio separado.
6. Al menos una versión liberada con la opción disponible y sin incidencias abiertas.
Aun así seguiría el interruptor `#native=0`/`-hls-native=false`.

## 17. Preguntas abiertas para el usuario

1. ¿Las fuentes con problemas (ch106, ch85, ch76) son todas de segmentos TS? ¿Alguna usa fMP4, audio en lista aparte o AES-128?
2. ¿Los tokens van en la query de la lista solamente o también firman cada segmento (URI por segmento)?
3. ¿Prefieres un interruptor por canal en el editor (M4) o basta con `#native=1` en la URL al principio?
4. ¿Qué retraso inicial aceptas respecto al borde en vivo (3 segmentos ≈ 18 s con segmentos de 6 s) a cambio de estabilidad?
5. ¿Quieres que los avisos de salto/fallback aparezcan en el historial del canal o solo en el detalle de la entrada?
