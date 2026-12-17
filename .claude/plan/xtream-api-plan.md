# Plan: API compatible con Xtream en el agente (módulo `iptv/xtream`)

Estado: planificación. No hay código todavía. Opcional y apagado por defecto.
Regla de diseño: **práctico, seguro, fluido y robusto**, igual que `docs/hls-native-plan.md`.
Subplan de [plataforma-iptv-plan.md](plataforma-iptv-plan.md), que manda sobre este documento. Se implementa como módulos
opcionales `iptv/lineup` e `iptv/xtream` (plan maestro §1.2): donde aquí dice `internal/xtream`, léase `modules/iptv/xtream`. Las
mejoras del hub (§1.2 de este documento) sí van al núcleo.

## 0. Regla de sala limpia (obligatoria)

Este módulo se escribe **desde cero**. No se copia código, textos ni esquemas SQL de XC_VM, XUI.one ni Xtream Codes.

- XC_VM es AGPL-3.0 y depende de un binario cerrado (`xcvm_core`). Nodo es cerrado y de operación propia, pero eso **no basta** para
  usar código AGPL: la cláusula §13 obliga a ofrecer el código fuente a quien use el programa modificado **por red**. Los abonados usan
  esta API por red, así que copiar código de XC_VM obligaría a publicar Nodo. Además, el panel PHP muestra rastros de código heredado de
  XUI.one (`CoreUtilities`, la nomenclatura `$rSettings`, el esquema de tablas): su procedencia no está limpia.
- `XC_VM_Fanout` (Go, AGPL + términos adicionales) tampoco se importa ni se copia. Solo se toman **ideas** de sus documentos de diseño.
- Lo que sí se usa como referencia es el **comportamiento observable** del protocolo: las URLs y los JSON que esperan los reproductores
  (TiviMate, IPTV Smarters, Kodi PVR IPTV Simple, VLC). Se verifica con capturas de esos clientes, no leyendo código ajeno.
- En cada PR se anota de dónde sale cada detalle del protocolo (documentación pública, captura de un cliente o prueba).

## 1. Lenguaje del motor: Go (decisión)

Se queda todo en **Go**, dentro del mismo binario `nodo-agent`. Rust se reserva para un caso medido (§1.3).

### 1.1 Por qué no hace falta Rust para servir canales

- El cuello de botella de servir TS por HTTP **no es la CPU del lenguaje**. Son las llamadas al sistema (`write` por cliente), las copias
  al kernel y la red. Eso cuesta lo mismo en Rust y en Go si se usa el mismo patrón de E/S.
- La referencia pública más cercana (el diseño de `XC_VM_Fanout`, en Go) documenta unos 352 canales y ~2 Gbps de entrada en un solo proceso.
  La RAM de esa medición (factor ×3 sobre los datos) viene del margen del heap de Go. Es el único punto donde Rust ganaría claramente.
- El agente ya es Go. Se compila con `CGO_ENABLED=0` (`scripts/build-agent.sh`, `release.sh`): un binario estático por arquitectura,
  sqlite en Go puro (`modernc.org/sqlite`). Meter Rust en el mismo proceso exige cgo y rompe esa propiedad: compilación cruzada más
  complicada, dependencia de libc y depuración en dos lenguajes.
- En headend2, el CPU y el ancho de banda altos venían del uplink WAN con pérdidas, no de Nodo. El lenguaje no era el problema.

### 1.2 Lo que sí mejora el rendimiento (en Go)

En `service.Hub` (`internal/service/hub.go`) cada viewer recibe lotes de 7 paquetes (1316 B) por un canal y los escribe uno a uno:

1. **Agrupar escrituras**: el goroutine de cada viewer vacía todo lo pendiente del canal y lo envía con un único `net.Buffers.WriteTo`
   (`writev`). Pasa de ~475 `write`/s por viewer a 5 Mbps a unas decenas. Es la mejora más barata y con más efecto.
2. **Arranque limpio al hacer zapping**: el hub guarda la última PAT/PMT y el GOP desde el último fotograma clave (un anillo acotado
   por bytes). Al suscribirse, el viewer recibe primero `PAT + PMT + GOP` y luego el directo. El canal aparece al instante en vez de
   esperar al siguiente IDR. Idea tomada del ADR de fanout de XC_VM e implementada con código propio (el estabilizador ya conoce PAT/PMT).
3. **Métricas**: contar los viewers cortados por retraso (`lagged`) y los bytes por viewer (ya existe en `play.Client.Bytes`).
4. **Benchmark** `BenchmarkHubFanout` con 1, 100, 1000 y 5000 suscriptores, medido antes y después.

### 1.3 Cuándo sí valdría la pena Rust (o ensamblador)

El único código del agente limitado por CPU es el **descifrado CSA** (`internal/csa`, bitslice de 64 paquetes en `uint64`). Con
AVX2 (256 bits) se procesan 256 paquetes por pasada: unas 3–4× más rápido en una CPU x86 moderna. Opciones, en orden de preferencia:

1. Ensamblador de Go (`bs_amd64.s`) con AVX2 y la versión actual como respaldo. Sigue sin cgo.
2. Un proceso aparte en Rust (`nodo-csa`) que recibe TS cifrado y devuelve TS en claro por un socket unix. Sin cgo, pero añade un
   salto de IPC y otro binario que mantener.

Solo se hace si `BenchmarkDecryptBatch` en el hardware real muestra que CSA limita el número de canales descifrados.

## 2. Qué se construye

Una capa de **abonados** sobre el HTTP play que ya existe (`internal/play`): cuentas con usuario y contraseña, caducidad, límite de
conexiones y paquetes de canales, servidas con las rutas que entienden los reproductores IPTV.

Rutas (todas `GET`, en un listener propio; ver §3):

| Ruta | Qué devuelve |
|---|---|
| `/player_api.php?username=&password=` | `user_info` + `server_info` (login del reproductor) |
| `…&action=get_live_categories` | categorías del paquete del abonado |
| `…&action=get_live_streams[&category_id=]` | canales con `stream_id`, nombre, icono, `epg_channel_id`, `category_id`, número |
| `…&action=get_short_epg&stream_id=&limit=` | próximos programas (título y descripción en base64, como esperan los clientes) |
| `…&action=get_simple_data_table&stream_id=` | EPG del día |
| `…&action=get_vod_*` / `get_series*` | listas vacías `[]` (no hay VOD en la fase inicial) |
| `/get.php?username=&password=&type=m3u_plus&output=ts` | lista M3U con `tvg-id`, `tvg-name`, `tvg-logo`, `group-title` |
| `/xmltv.php?username=&password=` | guía XMLTV filtrada a los canales del abonado |
| `/live/{user}/{pass}/{stream_id}.ts` y `/{user}/{pass}/{stream_id}` | el TS estabilizado del canal (mismo hub que `/play/`) |
| `/live/{user}/{pass}/{stream_id}.m3u8` | fase 4 (HLS de salida) |

## 3. Activación y red

- Flag nuevo `-xtream-listen` (vacío = apagado). Ejemplo: `-xtream-listen 0.0.0.0:8080`.
- **Listener separado del panel**: se puede publicar en Internet sin exponer el panel ni la API (`-listen` sigue en LAN/VPN).
  Ese listener no sirve nada más: ni `/api/`, ni el panel, ni `/play/`.
- Interruptor en el panel: "Abonados (API Xtream)", apagado por defecto.
- TLS: con `-tls-cert`/`-tls-key` propios del listener, o detrás de un proxy inverso. El panel avisa si está en HTTP plano y expuesto,
  porque el protocolo lleva la contraseña en la URL (§6).

## 4. Modelo de datos (sqlite, en el `data` del agente)

```
subscribers(id, username UNIQUE, password_hash, enabled, expires_at NULL, max_connections, note,
            created_at, last_seen_at, last_ip)
packages(id, name)                         -- "Básico", "Hotel", "Deportes"
package_channels(package_id, service_id)
subscriber_packages(subscriber_id, package_id)
categories(id INTEGER, name, sort)         -- id entero estable: los clientes lo guardan
channel_meta(service_id PK, stream_id INTEGER UNIQUE, category_id, epg_id, icon_url)
epg_sources(id, url, refresh_minutes, last_ok_at, last_error)
```

- `stream_id` es un **entero estable** asignado una sola vez por servicio. Los reproductores guardan favoritos por ese número,
  así que no debe cambiar al renombrar o reordenar.
- Contraseña con hash (argon2id o bcrypt, como `auth`). El M3U necesita la contraseña en cada URL: se toma de la petición que ya
  la trae, no de la base de datos.
- Límites: 10 000 abonados, 500 paquetes, 1 000 categorías. Mismo estilo de validación que `play.Normalize`.
- Las reglas de IP y los pools de `play.Config` se pueden aplicar también a este listener (lista de permitidos opcional).

## 5. Entrega del vídeo

- `/live/...` autentica, comprueba que el canal esté en sus paquetes y llama a `Streams.Subscribe(id)`: el mismo hub que `/play/`.
  Aquí no hay un segundo motor.
- Límite de conexiones por abonado: si supera `max_connections`, se **rechaza la nueva** con 403. Así un abonado no echa a otro
  dispositivo suyo sin querer. Opción por abonado: "la nueva reemplaza a la más antigua".
- Una conexión cuenta mientras el socket está abierto. Si el mismo IP pide el mismo canal en menos de 5 s, es reconexión del
  reproductor y no gasta otro hueco.
- Los viewers aparecen en `/api/v1/play/clients` con `user` = abonado, y el panel muestra a quién ve qué.
- `server_info.url` / `port`: se toman del `Host` de la petición (como `play.requestOrigin`), con un ajuste opcional "URL pública".

## 6. Seguridad

- La contraseña viaja en la URL por diseño del protocolo. Medidas:
  - nunca se escribe en logs ni en la auditoría (`media.Redact` + redactar las rutas `/live/{user}/{pass}/`);
  - comparación en tiempo constante;
  - recomendar HTTPS en el panel;
  - contraseñas generadas aleatoriamente por defecto, distintas de las cuentas del panel.
- Fuerza bruta: más de 10 fallos por IP en 5 minutos → bloqueo de 15 minutos. Más de 50 usuarios distintos desde una IP → bloqueo.
  Respuesta idéntica para usuario inexistente o contraseña mala.
- Caducidad y `enabled` se comprueban **también durante la reproducción**, con una pasada cada minuto que cierra las conexiones de
  abonados caducados o desactivados.
- El listener no acepta métodos distintos de GET/HEAD, limita el tamaño de la query y tiene timeouts de cabecera.

## 7. EPG

- Fuentes XMLTV por URL (gzip incluido), descargadas cada `refresh_minutes`, con caché en disco y validación de tamaño máximo.
- Se indexan solo los canales con `epg_id` mapeado. `xmltv.php` devuelve únicamente los canales del abonado.
- Fase posterior: EIT de las entradas DVB (`internal/dvb`) como fuente propia, sin depender de terceros.

## 8. Panel y app

- Página "Abonados": lista, alta con contraseña generada, caducidad, conexiones, paquetes, "copiar enlace M3U" y "copiar datos
  Xtream" (servidor, usuario, contraseña).
- Página "Paquetes y categorías".
- En el editor de canal: categoría, `epg_id`, icono y el `stream_id` (solo lectura).
- Mismos componentes en el APK (Capacitor).

## 9. Fases

| Fase | Alcance | Hecho cuando |
|---|---|---|
| 1 | Hub: escrituras agrupadas + arranque en GOP + benchmark (§1.2) | benchmark antes y después; zapping < 1 s en VLC |
| 2 | Abonados, paquetes, `player_api` (login, categorías, canales), `get.php`, `/live/*.ts`, límites | TiviMate, Smarters y Kodi entran y reproducen |
| 3 | Interfaz en panel y app | alta y baja de abonados sin tocar ficheros |
| 4 | EPG XMLTV (`xmltv.php`, `get_short_epg`) | guía visible en TiviMate |
| 5 | Salida HLS `.m3u8` por abonado | Smart TV que no reproduce TS directo funciona |
| 6 (si se mide) | CSA con AVX2 (§1.3) | `BenchmarkDecryptBatch` ≥ 3× en x86 |

## 10. Pruebas

- Tests unitarios por acción de `player_api` con JSON de referencia **escritos por nosotros**, a partir de lo que aceptan los clientes.
- Compatibilidad de tipos: muchos clientes esperan números como cadena (`"auth": 1`, `"exp_date": "1767225600"` o `null`,
  `"max_connections": "2"`). Se fija en tests para no romperlo.
- e2e (`scripts/real-e2e.sh`): crear un abonado, pedir `get.php`, abrir `/live/...ts` y comprobar que llega TS válido; superar
  `max_connections` y recibir 403.
- Prueba manual con TiviMate, IPTV Smarters Pro, Kodi PVR IPTV Simple y VLC antes de cada versión.
