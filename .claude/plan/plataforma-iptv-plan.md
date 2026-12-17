# Plan maestro: plataforma IPTV Nodo (headend, red y apps)

Estado: planificación. Este documento manda sobre los demás planes. Los detalles de cada parte van en subplanes:

- [xtream-api-plan.md](xtream-api-plan.md): abonados, API Xtream, M3U, XMLTV y mejoras del hub (Go).
- [hls-native-plan.md](../../docs/hls-native-plan.md): lector HLS nativo de **entrada**.

Avance de cada fase y sus tareas: [tablero-iptv.md](tablero-iptv.md).

Regla de sala limpia (ver `xtream-api-plan.md` §0): nada de código de XC_VM, XUI.one ni Xtream Codes. Solo estándares públicos y
comportamiento observable de los clientes.

**Nodo es software cerrado, para operación propia.** El agente y el panel corren solo en equipos del operador y sus binarios no se
entregan a terceros. Las **apps cliente sí se entregan a los abonados**: son lo único que se distribuye, así que solo ellas deben
cuidar las licencias de lo que incluyen (§6.4).

## 1. Objetivo

Un único headend con **dos formas de entregar los mismos canales**, con una sola lista de canales (el *lineup*) para ambas:

1. **IPTV gestionada (IPTV real):** MPEG-TS por UDP/RTP **multicast** dentro de la red del operador. Los clientes se unen con IGMP
   y la red replica. Un canal cuesta lo mismo con 1 que con 10 000 espectadores. Clientes: STB, Smart TV de hotel, apps en la LAN y
   VLC/Kodi.
2. **OTT / unicast:** HTTP-TS y HLS, para Wi-Fi, para fuera de la red y para plataformas que no pueden recibir multicast (Apple,
   Roku, la mayoría de webOS/Tizen).

Además, **apps propias** para Android (móvil, Android TV/Google TV), Fire TV, Apple (iOS, iPadOS, tvOS), LG webOS, Samsung Tizen y Roku.
También **compatibilidad con los estándares de facto** (M3U, XMLTV, Xtream, URLs udpxy) para que funcionen TiviMate, IPTV Smarters,
Kodi, VLC, MAG con M3U o Enigma2 sin desarrollar nada.

### 1.1 Perfiles de despliegue: hotel y FTTH/ISP

La plataforma sirve a **los dos** con el mismo headend y el mismo agente. Lo que cambia es el perfil del nodo de sitio y el tipo de cuenta:

| | Hotel | FTTH / ISP propio |
|---|---|---|
| Nodo de sitio | uno por hotel, **equipo del operador** instalado en el hotel | uno por zona, OLT o POP |
| Red de acceso | LAN del hotel: VLAN IPTV, switches con IGMP snooping y querier | OLT/ONT: VLAN multicast (MVR), **perfiles IGMP por ONT** según el paquete contratado |
| Pantalla principal | TV de habitación en **modo hospitality** (LG Pro:Centric, Samsung hospitality): reproduce el multicast con su propio mapa de canales, **sin app** | **STB Android en modo operador** por Ethernet, con la app Nodo |
| Pantallas secundarias | móvil del huésped por Wi-Fi: app o web con HLS/pasarela, sin multicast | móvil, Smart TV y Fire TV del abonado, en casa (multicast o HTTP) y fuera (OTT) |
| Cuenta | **sitio** (el hotel) con habitaciones como dispositivos; sin usuario por huésped | **abonado** con paquetes, límite de dispositivos y emparejamiento |
| Lineup | subconjunto de canales por hotel (su paquete) + canales propios del hotel (informativo, bienvenida) | según el paquete del abonado |
| Imprescindible | TS limpio con SDT y LCN, exportar el mapa de canales al formato de cada marca de TV, EIT ahora/después (el TV no tiene app que muestre la guía) | autorización en la red (perfiles IGMP), STB estandarizado, OTT seguro fuera de casa |
| Más adelante | integración PMS (check-in y check-out), pantalla de bienvenida con el nombre del huésped, casting en la habitación | integración con facturación del ISP para altas y bajas automáticas |

Consecuencia para las fases: el **multicast con TS limpio (fase 1)** sirve a los dos perfiles, así que va primero. El modo hotel de
los TV no necesita app, así que los hoteles pueden operar desde la fase 1. FTTH necesita el STB con la app (fase 3).

### 1.2 IPTV como módulos opcionales: ediciones de Nodo

No todos los despliegues necesitan IPTV ni STB multicast. Un nodo que solo estabiliza canales, gestiona MediaMTX o reparte por SRT no
debe cargar con abonados, Xtream ni pasarela. Por eso **todo lo de este plan son módulos opcionales** del agente, que se eligen **al
compilar**. Del mismo repo salen varias ediciones.

**Núcleo (siempre presente):** servicios con failover, estabilizador, hub, entradas y salidas UDP/RTP/SRT, MediaMTX y sus versiones,
cuentas del panel, auditoría, host y panel.

**Módulos:**

| Módulo | Contenido |
|---|---|
| `dvb` | receptores satelitales |
| `descramble` | softcam + CSA (el único con código derivado de GPL) |
| `iptv/multicast` | plan multicast, SDT/LCN, exportación del mapa de canales para TV de hotel y de los grupos para la OLT |
| `iptv/gateway` | pasarela multicast→HTTP (udpxy) |
| `iptv/hls` | salida HLS + perfiles de transcodificación |
| `iptv/lineup` | Lineup API, cuentas abonado y sitio, dispositivos, emparejamiento, EPG |
| `iptv/xtream` | `player_api.php`, `get.php`, `xmltv.php` |
| `iptv/edge` | nodo de borde sin base de abonados: trae canales del origen **bajo demanda**, los sirve por HTTP-TS/HLS, valida tokens firmados y reporta su carga |
| `iptv/balance` | en el middleware: elige el nodo de borde para cada espectador (carga, salud, subred) y lo redirige |
| `iptv/comercial` | portal de operación: abonados, paquetes, equipos, roles de atención y técnico, facturación con morosidad y corte, mensajes en pantalla e integración con Argos (§4.9–4.12). Solo en el central |
| `iptv/stalker` | portal compatible con STB MAG (protocolo Stalker/Ministra, autenticación por MAC). Solo si hay parque de MAG; escrito desde cero |

HTTP play (`/play/`) no es un módulo: va en el núcleo, porque todas las ediciones lo llevan.

**Ediciones** (un `main` por edición en `agent/cmd/`; el CI compila y prueba todas):

| Edición | Módulos | Uso típico |
|---|---|---|
| **Site** | núcleo (incluye HTTP play) | estabilizar y repartir canales (también por HTTP play), gestionar MediaMTX. **Sin código GPL** |
| **Headend** | Site + `dvb` + `descramble` | headend2 sin servicio a abonados |
| **TV** | Site + `iptv/multicast` + `iptv/gateway` + `iptv/lineup` | nodo de hotel; nodo FTTH (sin `gateway` si no hay Wi-Fi) |
| **Balancer** | Site + `iptv/edge` + `iptv/hls` | nodo de borde para OTT: más ancho de banda de salida sin tocar el headend |
| **Full** | todos | headend que también es middleware central |

Reglas:

- Cada módulo implementa una interfaz pequeña (`Name`, `Init(core)`, `Routes(mux)`, `Start(ctx)`) y se registra al ser importado. La
  edición la decide qué módulos importa su `main`. Un módulo no importado no está en el binario: ni código, ni rutas, ni listeners.
- **Sin build tags para elegir edición**, porque esconden código a `go vet` y a los tests. **Sin `plugin` de Go**, porque exige cgo y
  rompe `CGO_ENABLED=0`.
- Los módulos viven bajo `agent/`, así que pueden usar `agent/internal/...` sin exponer nada ni crear otro repo.
- El núcleo **nunca importa un módulo**. Lo que hoy está acoplado se convierte en puntos de extensión: `media.RegisterInput("dvb", …)`
  y una interfaz `Descrambler` opcional en `service.Runtime`, en lugar de los imports directos de `dvb` y `descramble`.
- Cada módulo guarda su propia configuración y se encarga de exportarla e importarla en el bundle de configuración.
- El agente informa sus módulos en `/api/v1/info` (`"edition"`, `"modules": [...]`). El panel muestra solo las páginas de los módulos
  presentes. Es un solo bundle React.
- Los datos de un módulo ausente se conservan: pasar de Site a TV no borra nada, y volver atrás tampoco.

Lo mismo en las apps (`nodo-tv`): un núcleo como librería por plataforma (módulo Gradle `core`, Swift Package `NodoKit`, paquete
`@nodo/core`) con cliente de lineup, elección de entrega y QoE. La app de STB, la de móvil y la de huésped son cáscaras sobre ese núcleo.

## 2. Arquitectura

```
                      ┌─────────────────────── HEADEND (headend2) ───────────────────────┐
 satélite / DVB / IP ─▶ entradas → descrambling → estabilizador (PCR/CC) → servicios     │
                      └───────────────┬──────────────────────────────────────────────────┘
                                      │ SRT / UDP sobre WireGuard (unicast: el multicast no cruza WG)
          ┌───────────────────────────┼────────────────────────────┐
          ▼                           ▼                            ▼
   ┌─ NODO de sitio ─────────────────────────────────────────────────────────┐
   │ 1. salida multicast por canal (239.x / 232.x SSM) → VLAN IPTV (IGMP)    │──▶ STB, TV de hotel, apps en LAN
   │ 2. pasarela multicast→HTTP (formato udpxy /udp/grupo:puerto)            │──▶ Wi-Fi, apps sin multicast
   │ 3. HTTP-TS /play y /live (hub en memoria)                               │──▶ apps, terceros
   │ 4. HLS de salida (+ perfil H.264/AAC cuando la fuente no sirve)         │──▶ Apple, webOS, Tizen, Roku, navegador
   │ 5. Middleware: Lineup API (propia) + Xtream + M3U + XMLTV               │──▶ todas las apps
   │ 6. Abonados, dispositivos, paquetes, QoE                                │
   └─────────────────────────────────────────────────────────────────────────┘
```

- El **headend central** produce los canales limpios (ya existe). Cada **nodo de sitio** los recibe por unicast (SRT o UDP sobre
  WireGuard, como hoy) y los **re-emite en multicast en su LAN**. El multicast nunca viaja por WAN ni por WG.
- Un mismo binario `nodo-agent` hace de headend o de nodo de sitio según su configuración, como ahora.

## 3. Estándares que se soportan

| Área | Estándar | Uso |
|---|---|---|
| Transporte gestionado | MPEG-TS SPTS (ISO/IEC 13818-1) sobre UDP; RTP (RFC 3550) | salida multicast por canal, 7×188 = 1316 B por datagrama |
| Grupos multicast | IGMPv2 / IGMPv3 (RFC 3376), SSM 232/8 (RFC 4607) | IGMPv2 por defecto (headend2 lo necesita); SSM opcional |
| Corrección de errores | SMPTE 2022-1 (FEC por columnas/filas) | fase posterior, para redes con pérdida |
| Calidad de servicio | DSCP CS4/AF41 (ya hay `tos`) | marcado por canal |
| Señalización DVB en el TS | PAT/PMT, SDT (nombre y proveedor), NIT con LCN, EIT presente/siguiente (EN 300 468) | que STB y TV muestren nombre, número y "ahora/después" |
| Anuncio de canales | SAP/SDP (RFC 2974 / RFC 4566) | descubrimiento automático en VLC y algunos STB |
| Descubrimiento DVB-IPTV | ETSI TS 102 034 (SD&S) | opcional, solo si un cliente hotelero lo pide |
| Pasarela | convención udpxy `/udp/<grupo>:<puerto>`, `/rtp/...` | listas M3U y apps sin multicast |
| OTT | HLS (RFC 8216), HTTP progresivo TS | apps y terceros |
| Listas | M3U extendido (`#EXTINF` con `tvg-id`, `tvg-name`, `tvg-logo`, `group-title`, `tvg-chno`, `catchup` en el futuro) | universal |
| Guía | XMLTV | universal |
| Middleware de facto | API Xtream (`player_api.php`, `get.php`, `xmltv.php`) | TiviMate, Smarters, etc. |
| Middleware STB | portal Stalker/Ministra (MAG), autenticación por MAC | módulo opcional `iptv/stalker` (fase 6) si hay parque de MAG. El alta por MAC para STB propios va antes, en `iptv/lineup` (§4.6) |

## 4. Lado headend y nodo (Go, dentro del agente)

### 4.1 Plan de multicast

El agente ya tiene salida `udp://` y `rtp://` multicast con TTL, interfaz, paquetes por datagrama, ritmo y TOS
(`internal/media/udp.go`). Falta gestionarla como **plan de canales**:

- Rango por sitio (por ejemplo `239.10.0.0/24`, puerto 1234). Asignación automática y estable por canal, con edición manual.
- Validación: sin colisiones de grupo:puerto en el sitio y avisos si el TTL o la interfaz no cuadran con la VLAN IPTV.
- "Salida multicast" como casilla en el canal, en vez de escribir la URL a mano. Debajo sigue siendo un `Output` normal.
- Exportación del plan (CSV/JSON) para configurar switches y OLT. En FTTH, también la lista de grupos por paquete, para cargar los
  perfiles IGMP de la OLT.
- **Mapa de canales para TV de hotel**: exportar número, nombre y grupo:puerto en el formato que importa cada marca (LG Pro:Centric,
  Samsung hospitality). Los formatos exactos se verifican con un TV real de cada marca antes de implementarlos.

### 4.2 TS limpio para decodificadores

- SDT con nombre de canal y proveedor; `service_id` estable.
- NIT con LCN (número lógico de canal) para que los TV ordenen solos.
- EIT presente/siguiente generado desde la EPG (fase 6), para que STB y TV muestren el programa actual sin app.

### 4.3 Pasarela multicast → HTTP

- `GET /udp/239.10.0.5:1234` y `/rtp/...`, compatibles con udpxy (muchas listas M3U ya usan esa forma).
- Una sola unión IGMP por grupo, fan-out por el hub en memoria (el mismo de `/play`). Se suelta el grupo tras el último cliente.
- Requiere token o lista de IP permitidas, y solo puede abrir grupos del plan de su sitio. No es un proxy abierto.
- Uso típico: clientes Wi-Fi (el multicast en Wi-Fi es malo), iPhone sin permiso de multicast, acceso remoto y diagnóstico.

### 4.4 Salida HLS

- Segmentador en memoria desde el TS estabilizado: segmentos de 2–6 s, ventana corta, sin disco.
- **Compatibilidad de códecs**: Apple (AVPlayer), webOS, Tizen y Roku esperan H.264/HEVC + AAC (AC-3/E-AC-3 según el modelo). Si una
  fuente es MPEG-2 o el audio es MP2, el canal necesita un **perfil de transcodificación** (FFmpeg; hardware QSV/VAAPI/NVENC si hay).
  Es el costo de CPU más importante de la plataforma. Se activa por canal y el panel muestra qué canales lo necesitan.
- URLs firmadas con HMAC y caducidad por dispositivo.

### 4.5 Middleware: Lineup API

API propia (OpenAPI) que consumen las apps. Las APIs Xtream, M3U y XMLTV se generan desde los mismos datos para los terceros.

Cada canal del lineup lleva: `id`, `lcn`, nombre, logo, categoría, `epg_id`, idiomas de audio, subtítulos y **una lista de entregas
en orden de preferencia**:

```json
{ "id": "ch076", "lcn": 76, "name": "...", "logo": "...", "category": "Deportes", "epgId": "...",
  "audio": ["spa", "eng"],
  "delivery": [
    { "type": "multicast", "url": "udp://@239.10.0.76:1234", "source": "10.10.0.2", "networks": ["10.20.0.0/16"] },
    { "type": "http-ts",   "url": "https://nodo.sitio/live/ch076.ts?t=..." },
    { "type": "hls",       "url": "https://nodo.sitio/hls/ch076/index.m3u8?t=...", "codecs": "avc1,mp4a" }
  ] }
```

- `networks` indica en qué subredes el multicast llega. La app solo lo intenta si su IP está dentro.
- **Descubrimiento del servidor**: el técnico escribe en la app la dirección del servidor Nodo (nombre o IP). El agente responde
  con un **descriptor del sitio firmado** (Ed25519, con la clave del operador; la app trae la clave pública): nombre del sitio,
  versión, formas de entrega que ofrece (multicast con sus redes, HTTP-TS, HLS) y la recomendada para esa red. La app verifica la
  firma y **prueba cada forma desde el equipo** (un grupo multicast de prueba, una petición HTTP y una HLS). El endpoint y el
  formato del descriptor se fijan en la fase 0.
- **Registro y habilitación remota**: tras verificar el servidor, el equipo se registra como **pendiente** con su MAC (o un
  identificador en móviles, que no muestran la MAC), un código corto, el tipo de equipo detectado y el resultado de cada prueba de
  entrega, y muestra la MAC y el código en pantalla. En el panel de Nodo aparece en **Equipos por habilitar**; el operador o el
  técnico elige a quién pertenece (abonado, sitio o habitación), el modo (Televisor o Teléfono/tableta, sugerido por el tipo
  detectado), la entrega principal y la de respaldo (solo entre las que el equipo comprobó), el canal de arranque y el modo niños, y
  pulsa **Habilitar y enviar**. El equipo recibe su configuración y su token de dispositivo (§4.6) y arranca solo. Así el control
  casi no se toca: solo para escribir el servidor, y ni eso en los equipos del operador, que lo traen grabado.
- **Atajo con usuario y contraseña del abonado**: si al técnico ya le asignaron el usuario y la contraseña de ese abonado, los
  escribe en la pantalla de espera y el equipo queda habilitado al momento, a nombre del abonado, con su paquete, su límite de
  equipos y la configuración guardada en su cuenta (modo y entrega por defecto). En el panel aparece ya habilitado con su MAC. La
  contraseña no se guarda en el equipo: el servidor le entrega su token de dispositivo (§4.6). Tras 5 intentos fallidos se
  bloquea 5 minutos.
- **La forma de entrega la decide el operador**, en el panel al habilitar el equipo o después, sin ir al sitio; el usuario nunca la
  elige. Apple y Roku solo pueden usar HLS.
- **Respaldo automático**: si la principal no trae paquetes en 1,5 s, la app pasa a la de respaldo y vuelve a probar la principal
  más tarde. Lo que pasó lo informa en el latido (§4.8), para que el operador lo vea en el panel.
- Cambios del lineup con versión y ETag. Las apps se refrescan sin reiniciar.

### 4.6 Abonados y dispositivos

Detalle en `xtream-api-plan.md` §4–6. Hay **dos tipos de cuenta** (§1.1):

- **Abonado** (FTTH/ISP): usuario, paquetes, caducidad, límite de dispositivos y de conexiones.
- **Sitio** (hotel): un paquete para todo el hotel, canales propios del sitio y habitaciones como dispositivos (número de habitación,
  TV o STB). No hay usuario por huésped; el límite es por habitación. La IP o la VLAN del hotel puede bastar para autorizar dentro
  de su LAN.

Para las apps se añade:

- **Emparejamiento por código** en TV (flujo de dispositivo): la TV muestra `ABCD-1234` y el operador o el abonado lo confirma en
  el panel o en el móvil. Nada de teclear contraseñas con el mando.
- Límite de dispositivos por abonado; revocación de un dispositivo desde el panel.
- **Alta por MAC (estilo Ministra)**: el operador registra la MAC del STB y la asocia a un abonado o a una habitación. El STB arranca y
  entra solo, sin códigos ni contraseñas. Es la forma natural en hotel (habitación ↔ MAC) y en el parque de STB propio.
  - **La MAC no es un secreto**: se ve en la red y se puede falsificar. Por eso solo sirve como identificador para el **primer**
    contacto. En ese contacto el agente entrega un **token de dispositivo** y a partir de ahí se usa el token. Si llega otra petición
    con la misma MAC y sin el token, queda bloqueada hasta que el operador la libere desde el panel.
  - Se ata además a algo de la red que el abonado no controla: en FTTH, la VLAN u ONT de origen o la IP que asigna el operador; en
    hotel, la VLAN IPTV del sitio. Una MAC que aparece desde otro lugar no entra.
  - En la app Android: desde Android 10 una app normal no puede leer la MAC real (y en Wi-Fi es aleatoria). En los STB del operador
    la app corre como app de sistema o *device owner* (modo operador), que sí puede leerla. En móviles y TV de terceros no hay alta por
    MAC: se usa el emparejamiento por código.
  - Altas masivas: importar una lista de MAC desde CSV (lo que llega con el lote de STB).
- **El multicast no se puede autorizar canal por canal desde la app**: cualquiera en la VLAN puede unirse a un grupo. El control de
  acceso real se hace en la red: VLAN IPTV, perfiles IGMP por puerto en switch/OLT y filtrado por abonado. La app solo filtra la UI.
  Si hiciera falta protección criptográfica, se cifraría el multicast (CSA/BISS) con claves por app. Queda fuera de v1.

### 4.7 Balanceo: edición Balancer

Para cuando un solo nodo no alcanza (subida, CPU o espectadores OTT fuera de la red gestionada). El multicast no lo necesita: la red
replica sola.

- **Origen**: el headend o un nodo TV. **Bordes**: nodos con la edición Balancer, cerca de los espectadores (POP, otra salida de
  Internet, otra ciudad).
- **El borde no tiene base de abonados ni credenciales del origen.** El middleware (`iptv/lineup` + `iptv/balance`) autentica al
  espectador y le entrega una URL **firmada** (Ed25519, con canal, dispositivo y caducidad) hacia el borde elegido. El borde solo
  verifica la firma con la clave pública del middleware. Si roban un borde, no se llevan cuentas ni contraseñas.
- **Bajo demanda**: el borde trae un canal del origen (SRT o HTTP-TS) con el primer espectador y lo suelta tras el último más un margen.
  Una sola copia por canal y borde, repartida por el hub en memoria. Idea tomada del diseño de fanout de XC_VM, implementada con
  código propio.
- **Elección del borde**, en este orden: salud (latido cada 5 s; sin latido, fuera), subred del espectador (FTTH de una zona → su POP),
  carga (ancho de banda de salida frente a su límite configurado y número de espectadores) y, al final, el que tenga el canal ya abierto.
  La app recibe la URL ya resuelta; los clientes Xtream reciben una redirección 302.
- **Drenado**: marcar un borde "en mantenimiento" deja de asignarle espectadores nuevos sin cortar a los actuales.
- **Alta de un borde**: código de un solo uso generado en el panel del origen; el borde recibe la clave pública del middleware y su
  identidad. Revocar un borde lo saca del balanceo al instante.
- Cada borde reporta al origen sus espectadores y su carga. El panel del origen muestra todos los bordes en una sola vista.

### 4.8 Monitoreo y QoE

- Por canal: bitrate, errores de CC y PCR de la salida multicast (el estabilizador ya cuenta CC).
- Uniones IGMP vistas por el nodo (escuchando reports en la VLAN IPTV), cuando sea viable.
- **Latido de las apps** cada 60 s: canal, entrega usada (multicast/HTTP/HLS), rebuffers, errores y versión de la app. El panel
  muestra quién ve qué, por qué vía y con qué calidad.

### 4.9 Portal de operación (módulo `iptv/comercial`)

Una vista **exclusiva para la operación comercial**, separada del panel técnico, dentro del mismo agente y con la misma base de datos:

- **Listener propio** (como el de Xtream, §3 de `xtream-api-plan.md`): se puede abrir a la oficina o a Internet sin exponer el panel
  técnico. Quien entra ahí no ve canales, entradas, túneles ni nada del headend.
- **Roles nuevos**, además de `admin`, `operator` y `viewer`: **atención** (altas, bajas, suspender, renovar, cambiar paquete,
  registrar pagos, ver y revocar equipos) y **técnico** (equipos por habilitar y sus instalaciones asignadas). `admin` además crea
  paquetes, precios y mensajes, y gestiona las cuentas de los empleados. Todo queda en la auditoría.
- Secciones: **Resumen** (activos, morosos, en corte, equipos en línea, cobros del mes), **Abonados** (ficha con datos, paquete,
  estado, facturación y equipos), **Equipos** (por habilitar y habilitados, cambio de modo o entrega a distancia), **Paquetes**
  (canales y precio), **Sitios y hoteles** (habitaciones como equipos), **Técnicos** (instalaciones y credenciales asignadas),
  **Facturación** (§4.10) y **Mensajes** (§4.11).
- **El headend central manda**: abonados, paquetes, facturación y mensajes viven en el central (edición Full o TV central). Los nodos
  de sitio reciben una copia de lo suyo y siguen funcionando si se corta el enlace; los cambios se hacen solo en el central.

### 4.10 Facturación, morosidad y corte

Con Argos (§4.12) la facturación y el estado de los abonados ligados los lleva Argos y Nodo solo aplica el estado; lo de esta
sección es para los **abonados solo de Nodo**. Las pantallas de la TV (recordatorio y pantalla de pago) son las mismas para los dos.

- Cada paquete tiene precio; cada abonado, día de corte del ciclo y días de gracia. Nodo genera el **cargo** de cada ciclo, registra
  los **pagos** (manual en el portal: efectivo, depósito o transferencia; en línea cuando haya pasarela) y lleva el **saldo**.
- **Estados del abonado**, automáticos según el saldo y las fechas, y también manuales desde el portal:
  - **Al día**: todo normal.
  - **Moroso** (venció y está en los días de gracia): los canales siguen; la app muestra un **recordatorio de pago** al encender y
    un banner discreto, que se cierra con OK.
  - **Corte** (pasaron los días de gracia, o corte manual): el servidor **deja de entregar los canales** a ese abonado (la Lineup API
    no da URLs ni tokens, Xtream rechaza el login) y la app muestra la **pantalla de pago**, como las apps de streaming: monto,
    cómo pagar (QR o enlace al pago en línea, depósito, agencias) y "Ya pagué: comprobar". Se puede dejar abierto un canal del
    operador (bienvenida o informativo).
  - **Reactivación automática** en cuanto se registra el pago que cubre el saldo; la app vuelve sola al último canal.
- El corte se aplica **en el servidor**, no solo en la app. En FTTH el multicast lo controla la red: el corte también debe quitar el
  perfil IGMP del abonado en la OLT (integración en la fase 6; hasta entonces, la app cerrada no reproduce, pero un equipo ajeno en la
  VLAN sí podría unirse a un grupo).
- Hoteles: van en su propia instancia de Nodo, fuera de Argos (§4.12); se factura al hotel, no a cada habitación, y la TV nunca le
  cobra al huésped.
- La **factura fiscal** (en Guatemala, FEL con un certificador autorizado) no la emite Nodo en la v1: el portal exporta los cobros y
  se integra con el certificador cuando se decida (decisión 7).

### 4.11 Mensajes en pantalla: eventos, banners y recordatorios

- **Tipos**: **evento en vivo** (tarjeta "Hoy 20:00, en vivo" con "Ver ahora" o "Recordarme"; al empezar, aviso con "OK para ir al
  canal"), **banner** propio del operador (imagen o texto, abajo, se oculta solo), **recordatorio** (pago, mantenimiento, avisos) y
  **anuncio al encender** (pantalla completa una sola vez, se salta con OK).
- **A quién**: todos, por paquete, por sitio u hotel, por zona, por estado (por ejemplo solo morosos) o a un abonado.
- **Cuándo**: fecha y hora de inicio y fin, horario del día, frecuencia máxima por equipo.
- **Reglas que protegen la experiencia**: nunca en modo niños (salvo los marcados para niños), nunca tapan el número de canal al
  zapear, nunca cortan el audio, como mucho un mensaje a la vez y se cierran siempre con OK o Atrás.
- Las imágenes las sube el operador al portal; la app las descarga con el lineup y las guarda en caché. Solo publicidad propia o de
  sus anunciantes, sin redes de anuncios de terceros (la app sigue cerrada).
- Métricas por mensaje en el latido (§4.8): veces mostrado, cerrado, "ver ahora" pulsado.

### 4.12 Integración con Argos

**La fuente es el contrato [contrato-nodo-iptv.md](contrato-nodo-iptv.md)** (versión 0.4.0-propuesta, 17 dic 2026; 0.3.0 aceptada por Nodo, 0.4.0 deja los hoteles fuera), copiado palabra
por palabra del lado de Argos; se cambia con cambios enlazados en los dos lados. Si este resumen y el contrato no coinciden, manda el
contrato. Lo que implica para Nodo:

- **Dos clases de abonado**: **ligado a Argos** (`argos_servicio_id` = `servicio_id` de Argos; un cliente puede tener varios servicios,
  y estado y paquete son de cada servicio) y **solo de Nodo** (`argos_servicio_id` nulo: cortesías, hoteles o lo que factura Nodo).
  Un abonado de Nodo se liga a Argos con `POST /iptv/vincular`; desde ahí manda Argos.
- **Dueños** (contrato §1): para un ligado, Argos es dueño de datos, plan, estado comercial, **credenciales de TV** (las genera y
  restablece Argos, o las escribe el técnico en Iris) y facturación. Nodo es dueño del catálogo de canales y **grupos de canales**,
  de los equipos y del primer ingreso. **Nodo nunca cambia por su cuenta el estado comercial de un ligado**, ni lo da de alta en Argos.
- **Argos → Nodo** (contrato §4.1), la API de integración de Nodo: `PUT /integracion/abonados/{servicio_id}` (alta y cambios, con
  credenciales solo en el alta), `POST …/estado`, `POST …/credenciales`, `DELETE …`, `PUT /integracion/paquetes/{plan_id}`,
  `GET /integracion/grupos-canales` y `GET /integracion/abonados/{servicio_id}`. **`version`** por servicio que solo sube: Nodo
  descarta una llamada con versión menor o igual a la aplicada (así un corte atrasado nunca corta a quien ya pagó).
- **Nodo → Argos** (contrato §4.2), con un usuario de integración de Argos: conciliación (`GET /iptv/abonados?actualizado_desde=`),
  **estado de cuenta** para la pantalla de pago (Nodo lo guarda unos minutos; límite 1200/min por token y 30/min por servicio, `429`
  con `Retry-After`), aviso de **equipos** habilitados, configurados o revocados (`equipo_id` de Nodo como llave, `mac` o null en
  teléfonos, `modo` `stb` o `app`, `tipo` opcional), **primer ingreso**, pedir **restablecer credenciales** y **vincular**.
- **Usuario de TV único por Nodo** (no solo por empresa): el inicio de sesión de la TV y de Xtream no lleva empresa. Argos lo revisa
  entre las empresas que apuntan al mismo Nodo y Nodo responde `422 iptv_usuario_ocupado`.
- **Planes** (contrato §5): el plan de IPTV se arma en Argos (nombre, precio, `pantallas` = reproducciones a la vez, `equipos_max` o null = `pantallas + 2`, `grupos[]` de Nodo) y llega a
  Nodo como paquete con `argos_plan_id`. Nodo no deja un plan a medias: si un grupo de canales está en uso responde
  `409 grupo_en_uso`. Los paquetes propios de Nodo siguen siendo para los abonados solo de Nodo.
- **Estados** (contrato §6), calculados solo por Argos: `pendiente` (sin canales, mensaje de instalación), `activo` (canales),
  `activo` con `aviso_mora` (canales y recordatorio de pago), `corte` (pantalla de pago con el estado de cuenta) y `baja` (sin
  acceso). Para los ligados Nodo no calcula mora; la facturación propia de §4.10 queda solo para los abonados solo de Nodo.
- **Seguridad** (contrato §3): `Authorization: Bearer` + TLS + lista de IPs; firma `X-Webhook-Signature: v1=<HMAC-SHA256 de
  "timestamp.cuerpo">` con `X-Webhook-Id` y `X-Webhook-Timestamp` (máx. 5 min); `Idempotency-Key` en todo lo que cambia algo;
  errores RFC 9457; reintentos a 1 min, 5 min, 30 min, 2 h y 12 h. **La contraseña de TV solo viaja de Argos a Nodo**, nunca en
  avisos y en la auditoría queda `***`. Nodo la guarda con hash, como las cuentas del panel.
- **Iris nunca habla con Nodo**: el alta en Nodo es un paso del aprovisionamiento de Argos (contrato §7). El técnico puede escribir
  las credenciales de TV en Iris; luego las usa en el equipo con el atajo de usuario y contraseña (§4.5).
- **Hoteles** (decisión del PM, 17 dic): **fuera de la integración con Argos.** Cada hotel corre en **su propia instancia de Nodo**
  (nodo de sitio, edición TV), operada por nosotros: sus habitaciones son equipos de un abonado **solo de Nodo** y se manejan en el
  portal de esa instancia. Esa instancia no tiene conector de Argos. En Argos el hotel es un cliente corporativo que se factura como
  cualquier otro servicio, sin IPTV ligado; si hay que suspender la TV de un hotel, lo hacemos nosotros en su instancia. **La TV de un
  hotel nunca le cobra al huésped**: los abonados de tipo sitio (§4.6) no muestran recordatorio ni pantalla de pago; en corte las
  habitaciones muestran "Servicio no disponible por el momento, consulte en recepción".
- **Si Argos no responde**, Nodo conserva el último estado y nunca corta por falta de comunicación; conciliación cada noche (§8).
- **Lo que Argos le pide a Nodo** (contrato §9, N-N1 a N-N5): la API de §4.1 con OpenAPI publicado, abonados solo de Nodo y
  vinculación, las llamadas de §4.2, las pantallas de la TV de §6 y un entorno de prueba.

## 5. Red (requisitos para IPTV real)

- **VLAN IPTV** separada; **IGMP snooping** en todos los switches y **un querier** por VLAN (sin querier, el snooping deja de podar
  y se inunda la red).
- IGMPv2 por defecto (headend2 no funciona sin él). IGMPv3/SSM donde el equipo lo soporte.
- **Wi-Fi**: no enviar multicast crudo. Usar la conversión multicast→unicast del AP si existe, o la pasarela del nodo (§4.3).
- Multicast entre subredes: PIM en el router o, mejor, un nodo por sitio que re-emite (§2).
- QoS: confiar en DSCP de la VLAN IPTV extremo a extremo.
- El panel tendrá una página de "chequeo de red": enviar un grupo de prueba y que una app o el propio nodo confirme la recepción.

## 6. Apps cliente

### 6.1 Matriz por plataforma

| Plataforma | Tecnología | Reproductor | Multicast | Notas |
|---|---|---|---|---|
| Android móvil/tablet | Kotlin + Jetpack Compose | Media3 (ExoPlayer); libVLC de respaldo | **Sí**: `UdpDataSource` de Media3 + `MulticastLock` en Wi-Fi. RTP crudo necesita un DataSource propio que quite la cabecera (simple) | Play Store o APK |
| Android TV / Google TV / STB Android | la **misma app**, interfaz Compose for TV | Media3 con *tunneled playback*, cambio automático de frecuencia de refresco y passthrough de audio | **Sí** (por Ethernet ideal) | **modo operador**: lanzador o kiosko, arranque al encender, actualización propia del APK |
| Fire TV con Fire OS | la **misma app Android** | Media3 | Sí, como Android | Amazon Appstore o instalación lateral |
| Fire TV con Vega OS (sticks nuevos) | app aparte (React Native, SDK Vega) | el de la plataforma | **Verificar** en hardware | Vega OS no ejecuta APK. Verificar qué modelos lo llevan y su distribución |
| iPhone / iPad / Apple TV | Swift + SwiftUI, un proyecto con objetivos iOS y tvOS | AVPlayer con **HLS** | iOS requiere el permiso de Apple `com.apple.developer.networking.multicast` y además un demuxer TS (VLCKit, LGPL: revisar su uso en App Store). tvOS: **verificar**. **Plan: HLS desde el nodo** | AirPlay y PiP gratis con AVPlayer |
| LG webOS | app web (React + TypeScript) **compartida con Tizen** | `<video>` con HLS nativo o hls.js; HTTP-TS con mpegts.js (MSE, solo H.264/AAC) | Apps de consumo: **verificar** por modelo. En hotel: el TV en modo Pro:Centric puede llevar su propio mapa de canales IP multicast | LG Content Store o modo desarrollador / hotel |
| Samsung Tizen | la misma app web | AVPlay (HLS, HTTP-TS) | **verificar** en AVPlay por modelo. En hotel: modo hospitality del TV | Samsung Seller Office o modo desarrollador / hotel |
| Roku | app aparte: BrightScript + SceneGraph (SDK de Roku) | nodo `Video` de SceneGraph con **HLS** (también DASH); H.264, HEVC en modelos 4K; AAC y passthrough AC-3/E-AC-3 | **No**: el reproductor solo toma URLs HTTP. Depende del HLS de salida (§4.4) | ver §6.4: la distribución privada está restringida; **verificar** condiciones actuales |
| Navegador | la misma app web | hls.js / mpegts.js | No | gratis, útil para soporte |
| Terceros | TiviMate, Smarters, Kodi, VLC, MAG (M3U), Enigma2 | el suyo | VLC/Kodi/TiviMate con `udp://@` en la LAN, o udpxy | sin desarrollo: §3 |

### 6.2 Cuatro bases de código, no siete

- **Android** (Kotlin): móvil, Android TV, Google TV, STB Android y Fire TV con Fire OS. Es la más importante: cubre el parque de
  STB del operador y es la que mejor recibe multicast.
- **Apple** (Swift): iOS, iPadOS y tvOS con un solo proyecto.
- **Web TV** (React + TypeScript): webOS, Tizen y navegador, con adaptadores de reproductor por plataforma (`WebOsPlayer`, `AvPlayPlayer`,
  `HlsJsPlayer`) y navegación espacial con el mando. Reutiliza el stack, la i18n y los componentes del panel Nodo.
- **Roku** (BrightScript + SceneGraph): Roku no ejecuta apps Android ni web, así que es una base aparte y pequeña: lineup,
  zapping, guía y reproductor HLS. No hay generador de cliente OpenAPI para BrightScript: el cliente de la Lineup API se escribe a
  mano y se prueba con los mismos fixtures.
- Vega OS: se decide después de medir cuántos clientes lo tienen. React Native permitiría compartir lógica con la app Web TV.

¿Por qué no un solo framework? Ni Flutter ni React Native cubren bien webOS **y** Tizen **y** tvOS a la vez, y Roku solo acepta BrightScript. Además, el multicast, el
decodificado por hardware, el *tunneling* y el passthrough exigen integración nativa con el reproductor. La lógica compartida va en el
**contrato** (OpenAPI de la Lineup API con clientes generados para Kotlin, Swift y TS) y en **fixtures de prueba comunes**. Kotlin
Multiplatform queda como opción para compartir lógica entre Android e iOS si el equipo crece.

### 6.3 Funciones comunes (v1)

- Emparejamiento por código (TV) o usuario y contraseña (móvil); varios perfiles por cuenta, opcional.
- **Primera vez, en dos pantallas**: (1) dirección del servidor Nodo (ya grabada en los equipos del operador); (2) "Listo, ahora
  habilítelo en el panel de Nodo" con la MAC y el código, mientras el equipo espera su configuración (§4.5), o el atajo de usuario
  y contraseña del abonado. El modo Televisor o
  Teléfono/tableta llega en esa configuración y define cómo se comporta la app y qué opciones ofrece.
- **Modo Televisor**: arranca a pantalla completa en el último canal (o el de bienvenida), sin menús, usuario ni contraseña, y no se
  sale de ella. **Modo Teléfono/tableta**: app normal con lista de canales, deslizar para cambiar de canal y girar para pantalla
  completa.
- **Menú técnico oculto** (para el técnico, con PIN técnico): en TV se abre con la lista de canales abierta y la secuencia
  ▼ ▼ ▼ ▼ ▼ OK en menos de 3 s; en el móvil, tocando 7 veces la versión en "Acerca de". Sirve para diagnóstico y cambios en sitio
  cuando no hay acceso al panel: modo, entrega, servidor, interfaz de multicast, canal de arranque y modo niños, más el diagnóstico
  (señal, entrega en uso, red, versión). Lo que se cambia ahí se informa al servidor y se ve en el panel.
- Tres teclas bastan: ▲ ▼ cambian de canal, OK abre la lista, Atrás vuelve al canal anterior. Teclas numéricas y favoritos.
- Nada depende de leer: número grande, color y logo por canal; un solo color de foco visible desde el sofá.
- Guía simple de "ahora y después" por canal (sin cuadrícula) y banner al cambiar de canal.
- **Modo niños**: solo los canales que eligen los padres, en mosaicos grandes con dibujo; se sale con Atrás largo o PIN.
- Errores sin jerga: "Este canal vuelve en un momento", reintento solo y un canal alternativo; código corto solo para soporte.
- Pistas de audio (spa/eng) y subtítulos DVB/teletexto donde el reproductor lo soporte (Media3 sí; AVPlayer y Roku solo los de HLS).
- PIN parental por categoría o canal.
- Entrega decidida por el operador (§4.5) con respaldo y reconexión solos. El usuario nunca ve el tipo de entrega.
- Latido de QoE (§4.8), configuración remota y aviso de actualización obligatoria.
- **Estados comerciales** (§4.10): recordatorio de pago si el abonado está moroso; **pantalla de pago** en lugar de los canales si
  está en corte, y vuelta sola al último canal al registrarse el pago.
- **Mensajes** (§4.11): eventos en vivo con "Ver ahora" o "Recordarme", banners del operador y recordatorios, con sus reglas.
- Español e inglés.
- Diseño de referencia: lienzo "App Nodo TV: diseño" (prototipo con control remoto, pantallas de TV y de móvil).

Fuera de v1: VOD, catch-up/timeshift, grabación (PVR) y DRM (Widevine/FairPlay/PlayReady). Se diseñan los modelos para no cerrarles
la puerta.

### 6.4 Distribución privada, tiendas y licencias

Al ser operación propia, la v1 se distribuye **de forma privada**, sin publicar en tiendas abiertas:

| Plataforma | Vía privada |
|---|---|
| STB Android del operador | APK preinstalado en modo operador, con actualización propia desde el nodo |
| Android de abonados | APK firmado desde el portal del operador, o app privada de Google Play gestionada |
| Fire TV (Fire OS) | APK por instalación lateral; Amazon Appstore solo si hace falta |
| Apple | distribución no listada o *custom app* de Apple Business Manager. Apple igual revisa la app; TestFlight solo para pruebas (caduca) |
| Roku | modo desarrollador (instalación lateral de una app por equipo) solo para pruebas. Roku ya no admite canales privados sin certificar: quedan los canales beta (con límite de usuarios y caducidad) o la tienda de Roku con certificación y una app que solo entra con cuenta del operador. **Verificar** las condiciones vigentes antes de la fase R |
| LG / Samsung | modo desarrollador para pruebas; en hoteles, modo hospitality del TV. Publicar en sus tiendas solo si un cliente lo exige |

- Si alguna vez se publica en una tienda abierta, piden **prueba de derechos sobre el contenido** y una cuenta de demostración. Las apps
  no dejan cargar listas ajenas: solo el middleware Nodo.
- **Apps cerradas**: solo se conectan a servidores Nodo cuyo descriptor verifica con la clave pública del operador. No aceptan
  M3U, Xtream ni URLs de terceros, así que no son un "reproductor IPTV genérico" (la categoría que las tiendas revisan con lupa) y
  no sirven para ver contenido ajeno. Esto cierra la app; los **derechos de los canales** que el operador emite siguen siendo
  responsabilidad aparte del operador.
- **Licencias en las apps** (son lo único que se distribuye): Media3 (Apache-2.0), hls.js y mpegts.js (Apache-2.0) no imponen nada
  más que el aviso. libVLC y VLCKit son LGPL-2.1: en Android se puede enlazar dinámicamente con aviso y permitiendo reemplazar la
  biblioteca; en iOS el enlace estático lo complica, otra razón para usar HLS en Apple. **Nada GPL dentro de las apps**. El código del
  agente (por ejemplo `internal/csa`) nunca se mete en una app.
- Pantalla "Acerca de / Licencias" en cada app con los avisos de terceros.
- Las claves de firma (Android keystore, certificados Apple, certificados LG y Samsung, clave de firma de Roku) se guardan fuera del repo, con copia de seguridad.

## 7. Seguridad

- Tokens por dispositivo, revocables; HTTPS obligatorio fuera de la LAN; URLs HLS y HTTP firmadas y con caducidad.
- Límite de dispositivos y de conexiones simultáneas por abonado (detalle en `xtream-api-plan.md` §5–6).
- Multicast protegido por la red (§4.6), no por la app.
- Descriptor del sitio firmado con la clave del operador; la app rechaza cualquier servidor que no la verifique. La clave privada no
  sale de los equipos del operador y se puede rotar publicando una nueva clave en una versión de la app.
- Los listeners públicos (middleware, pasarela, HLS) van separados del panel de administración.

## 8. Fases

Cada fase termina con algo usable.

| Fase | Alcance | Hecho cuando | Tamaño |
|---|---|---|---|
| M0 ✅ | **Refactor a módulos y ediciones** (§1.2): registro de módulos (`internal/module`), puntos de extensión (`media.DescramblerFactory`, `configbundle.Extension`, `module.AstraImporter`), `dvb` y `descramble` pasados a `agent/modules/`, programa común en `internal/app`, `cmd/nodo-agent` (Full) y `cmd/nodo-site` (Site), `edition` y `modules` en `/api/v1/info`, panel que oculta Satélite/Softcam sin su módulo, `release.sh` y `update` por edición. Headend nace cuando exista el primer módulo `iptv/*` (hoy sería idéntica a Full) | la edición Full se comporta **exactamente igual** que la versión actual (tests + e2e); Site compila sin `dvb`, `descramble`, `softcam` ni `csa` (verificado con `go list -deps` y sin símbolos de `csa` en el binario) | M |
| 0 | Contrato: modelo de canal (LCN, logo, categoría, `epg_id`, multicast), cuentas abonado y sitio, OpenAPI de la Lineup API, decisiones abiertas (§10) | OpenAPI revisado y fixtures listos | S |
| 1 | Headend: plan multicast en el panel (§4.1), SDT/LCN (§4.2), pasarela udpxy (§4.3), M3U con `udp://@` y `http://`, chequeo de red (§5), **export del mapa de canales para TV de hotel** | **hotel piloto** operando con TVs en modo hospitality; VLC, Kodi y TiviMate reproducen el multicast en LAN y por la pasarela en Wi-Fi | M |
| 2 | Cuentas abonado y sitio, dispositivos, emparejamiento por código y **alta por MAC** con token de dispositivo (§4.6), Xtream/M3U/XMLTV, mejoras del hub (`xtream-api-plan.md`), export de grupos por paquete para la OLT, **portal de operación básico** (abonados, paquetes, equipos por habilitar, roles; §4.9) | TiviMate y Smarters entran con abonado y respetan límites; OLT de prueba filtra por paquete | M |
| 3 | **App Android** (móvil + TV + Fire OS) con multicast y respaldo HTTP, modo operador en STB | **FTTH piloto**: zapping < 1 s por multicast en STB, cambio solo a HTTP fuera de casa | L |
| C | **Operación comercial** (§4.9–4.11): portal de operación con roles, facturación (cargos, pagos, saldo), estados al día, moroso y corte aplicados en el servidor, pantalla de pago y recordatorio en la app, mensajes en pantalla (eventos, banners, recordatorios), **integración con Argos** (§4.12): sincronización por API en los dos sentidos. El portal básico de abonados y equipos nace en la fase 2; esto lo completa | un abonado pasa solo de al día a moroso y a corte según las fechas, ve la pantalla de pago en su TV y vuelve solo a los canales al registrar el pago; un evento anunciado aparece en los equipos de su paquete | M |
| 4 | EIT ahora/después en el TS (adelantada: los TV de hotel no tienen guía sin ella); HLS de salida + perfiles de transcodificación (§4.4); **app Web TV** (webOS, Tizen, navegador) para huéspedes y abonados | TV de hotel muestra "ahora/después"; la app corre en un LG y un Samsung reales con HLS | L |
| 5 | **App Apple** (iOS + tvOS) con HLS; solicitud del permiso de multicast | aprobada para distribución privada; AirPlay funcionando | L |
| R | **App Roku** (BrightScript + SceneGraph) con HLS: lineup, zapping, guía, emparejamiento por código. Va **después de la fase 4** (necesita el HLS de salida y la transcodificación) y cuando se confirme la demanda y la vía de distribución (decisión 6) | la app corre en un Roku real con HLS, entra con abonado por código y hay una vía de distribución confirmada para los abonados | L |
| B | **Balancer** (§4.7): módulos `iptv/edge` e `iptv/balance`, URLs firmadas, alta y drenado de bordes. Se hace **cuando la carga OTT lo pida**, en cualquier momento después de la fase 2 | un espectador OTT se reparte entre dos bordes según la carga; apagar un borde mueve a los nuevos espectadores sin intervención | M |
| 6 | Panel de QoE, SMPTE 2022-1 FEC, integración PMS (hotel), factura fiscal (FEL) y corte en la OLT (ISP), portal para MAG (`iptv/stalker`) y Vega OS si hay demanda; después catch-up/timeshift | según fase | M–L |

M0 va antes que todo: así cada fase siguiente nace como módulo opcional y no engorda a los nodos que no la necesitan.
Las fases 1 y 2 son del agente (Go) y desbloquean a los terceros desde el primer día. **Los hoteles operan desde la fase 1**, porque
sus TV en modo hospitality reproducen el multicast sin app. FTTH arranca con la fase 3: la app Android cubre los STB y es la única que
hace multicast sin restricciones.

## 9. Riesgos

| Riesgo | Mitigación |
|---|---|
| Fuentes MPEG-2/MP2 no reproducibles en Apple, webOS y Tizen | perfil de transcodificación por canal (§4.4); medir CPU y GPU disponibles antes de la fase 4 |
| Multicast inundando la red por falta de querier o snooping | chequeo de red (§5) y documentación para el instalador |
| Apple niega el permiso de multicast | ya está previsto: Apple usa HLS |
| Revisión de Apple incluso en distribución privada | cuenta de demostración y documentación de derechos listas antes de enviar |
| Roku cierra o cambia la distribución privada | verificar sus condiciones antes de la fase R; si solo queda la tienda, preparar certificación, cuenta de demostración y prueba de derechos |
| Corte que solo bloquea la app mientras el multicast sigue abierto en la VLAN | el corte se aplica en el servidor y, en FTTH, quitando el perfil IGMP en la OLT (fase 6) |
| Mensajes que molestan y hacen que la gente deje de usar la app | reglas fijas (§4.11): uno a la vez, nunca en modo niños ni al zapear, siempre se cierran con OK, frecuencia máxima |
| Fragmentación de modelos webOS/Tizen | adaptadores de reproductor y una matriz de TVs de prueba (mínimo 2 años de modelos por marca) |
| CSA derivado de libdvbcsa (GPL-2.0+) dentro del agente | sin riesgo mientras el agente solo corra en equipos propios (la GPL obliga al distribuir). Regla: el binario del agente no se entrega a terceros (ni a un hotel cliente como equipo suyo) y el código de `internal/csa` no entra en ninguna app. Si eso cambiara, reescribir CSA antes |

## 10. Decisiones abiertas

1. Marcas y modelos de TV de los hoteles actuales o previstos (decide qué formato de mapa de canales se hace primero) y modelo de OLT
   del FTTH (decide cómo se cargan los perfiles IGMP).
2. Porcentaje de canales MPEG-2/MP2 en el lineup actual, y hardware de transcodificación disponible en headend2 y en los nodos.
3. Modelo de STB Android a estandarizar para el modo operador.
4. Nombre y marca de las apps.
5. Si en hoteles el nodo de sitio será siempre un equipo **propiedad del operador** (lo que mantiene Nodo sin distribuir) o si algún
   cliente querrá comprarlo.
6. **Roku**: cuántos abonados FTTH (y hoteles) lo usan, y qué vía de distribución acepta hoy Roku para una app de operador
   (beta o tienda con certificación).
7. **Factura fiscal**: si Nodo debe emitir la factura electrónica (FEL, con qué certificador) o solo exportar los cobros a la
   contabilidad actual.
8. **Medios de pago**: solo registro manual en el portal, o también pago en línea (qué pasarela) para el QR de la pantalla de pago.
9. **Argos**: resuelta por el contrato 0.4.0 (§4.12), con las observaciones de Nodo aceptadas y los hoteles fuera de la integración
   (P3, decisión del PM del 17 dic). No quedan preguntas abiertas en el contrato.

Resuelto:
- Nodo es cerrado y de operación propia. La v1 de las apps se distribuye de forma privada (§6.4).
- Clientes objetivo: **hoteles y FTTH/ISP propio, los dos** (§1.1).
- IPTV y STB multicast no siempre hacen falta: van como **módulos opcionales** y Nodo sale en ediciones Site, Headend, TV, Balancer y Full (§1.2).
- Plataformas de apps: Android (incluye Fire OS), Apple, webOS, Tizen y **Roku** (fase R, agregada 2026-12-17).
- Habrá un **portal de operación** exclusivo (abonados, paquetes, equipos, facturación con moroso y corte, mensajes), separado del
  panel técnico (2026-12-17).
- **Argos y Nodo se sincronizan por API en los dos sentidos** según el contrato `contrato-nodo-iptv.md`: Argos es dueño de lo
  comercial y de las credenciales de TV, Nodo del catálogo, los grupos de canales y los equipos (§4.12, 2026-12-17).
