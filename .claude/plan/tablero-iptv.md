# Tablero: plataforma IPTV Nodo

Seguimiento del [plan maestro](plataforma-iptv-plan.md) (fases en §8) y del [subplan Xtream](xtream-api-plan.md) (fases en §9).
El plan dice **qué** y **por qué**; este tablero dice **en qué va**. Si los dos chocan, manda el plan y se corrige el tablero.

Última actualización: 2026-12-20 (calidad técnica y conteo de avance; antes, 2026-12-17: portal de operación, facturación con moroso y corte, mensajes en pantalla, integración con Argos) · Última versión publicada: **v0.17.0** (2026-12-26)

Guía para el operador de lo que ya funciona en las TV (modo niños, mensajes, calidad, Nodo TV web, app Android, menú escondido y modo Xtream): [docs/nodo-tv-guia.md](../../docs/nodo-tv-guia.md).

## Cómo se usa

- Cada tarea es una casilla. Se marca `[x]` en el **mismo commit o PR** que la termina, con la versión o el commit al lado.
- `[~]` marca una tarea a medias; al lado dice qué falta.
- Estados de fase: ✅ hecha · 🔨 en curso · ⏭️ siguiente · ⏸️ pendiente · ⛔ bloqueada (por una decisión de §10 o por hardware).
- Una fase pasa a ✅ solo cuando se cumple su **"Hecho cuando"**, no cuando se marcan todas sus casillas.
- `(base)` señala lo que el agente ya trae y la fase solo amplía.
- Tareas nuevas: se agregan a su fase; si cambian el alcance, se cambia primero el plan.

## Resumen

| Fase | Qué | Estado | Tamaño | Bloqueada por |
|---|---|---|---|---|
| M0 | Módulos y ediciones | ✅ v0.6.0 (publicada en v0.6.2) | M | — |
| 0 | Contrato: modelo de canal, cuentas, OpenAPI de Lineup | ⏭️ siguiente | S | — |
| 1 | Headend IPTV: plan multicast, SDT/LCN, pasarela udpxy, mapa de canales hotel | 🔨 plan multicast, pasarela, NIT/LCN y chequeo de red hechos; faltan los mapas de hotel (decisión 1) y el hotel piloto | M | decisiones 1 y 5 (mapa de hotel) |
| 2 | Abonados, sitios, dispositivos, Xtream/M3U/XMLTV | 🔨 servidor Xtream, panel, equipos de la app y sitios hechos (módulo `iptv`); faltan la prueba con TiviMate, el export para la OLT y el portal propio | M | fase 0 (para la app) |
| 3 | App Android (móvil, TV, Fire OS) | 🔧 | L | decisión 3 (STB), decisión 4 (marca) |
| C | Operación comercial: facturación, moroso y corte, pantalla de pago, mensajes, Argos | ⏸️ después de la fase 3 | M | fase 2 (portal básico), fase 3 (app), decisiones 7, 8 y 9 |
| 4 | EIT, HLS de salida con transcodificación, app Web TV | ⏸️ | L | decisión 2 (MPEG-2 y hardware) |
| 5 | App Apple (iOS, tvOS) | ⏸️ | L | decisión 4 (marca) |
| R | App Roku (HLS) | ⏸️ después de la fase 4 | L | fase 4 (HLS), decisión 6 (demanda y distribución) |
| B | Balancer (bordes, URLs firmadas) | ⏸️ cuando la carga OTT lo pida | M | fase 2 |
| 6 | QoE, FEC, PMS, facturación, MAG, catch-up | ⏸️ | M–L | según demanda |

## Avance (conteo de casillas, 2026-12-20)

Sin contar las decisiones abiertas: **93 de 137 hechas (≈ 68 %)**, 11 a medias, 33 pendientes. Con las a medias como medio punto: ≈ 71 %. Es un conteo de casillas, no de esfuerzo: las fases pesan distinto y una fase solo pasa a ✅ con su "Hecho cuando". Decisiones cerradas: 2 de 9.

| Fase | Hechas | A medias | Pendientes |
|---|---|---|---|
| M0 | 8 | 0 | 0 |
| 0 | 10 | 0 | 1 |
| 1 | 11 | 0 | 3 |
| 2 | 24 | 2 | 3 |
| 3 | 10 | 4 | 1 |
| 4 | 2 | 2 | 1 |
| 5 | 0 | 0 | 3 |
| C | 26 | 2 | 2 |
| R | 2 | 0 | 8 |
| B | 0 | 0 | 7 |
| 6 | 0 | 1 | 4 |

## Calidad técnica — 🔨

Robustez del agente y del CI. Va aparte de las fases del plan y **no cuenta** en el porcentaje de arriba: no cambia el alcance, protege lo que ya existe.

- [x] Cada migración de `iptv.db` corre en una transacción con su versión: una migración que falla a medias ya no deja el esquema a medias — `e869a79`
- [x] Pruebas de actualización desde cada una de las 25 versiones anteriores del esquema (datos intactos, integridad, mismo esquema que una instalación nueva) — `e869a79`
- [x] Copia consistente de la base antes de migrar (`iptv.db.bak-v<N>`, 0600, las 3 últimas) — `b8389b3`
- [x] `nodo-agent restore-db`: lista las copias y repone una con el servicio parado, guardando la base reemplazada como `.before-restore` — `9428699`
- [x] CI: `gofmt` obligatorio y 12 archivos Go formateados — `8092066`
- [x] CI: `govulncheck` bloqueante; `x/image` y `x/text` actualizados (5 vulnerabilidades), `go.mod` pasa a Go 1.25 — `39cc4c8`
- [x] CI: job `realtime` con ffmpeg (las pruebas de tiempo real no corrían en el CI) y bloqueante — `83cbcb0`
- [x] Prueba de tasa del buffer sin CBR medía el pacer de la salida UDP, no el buffer; ahora mide el buffer — `83cbcb0`
- [ ] Linters: `staticcheck` o `golangci-lint` para Go y ESLint para el panel
- [x] Cobertura de pruebas: el job `test` mide el total (≈ 71 % sin las pruebas de tiempo real) y falla bajo un piso de 65 %; por paquete, bajos: `app` 23 %, `configbundle` 30 %, `dvb` 45 %, y 0 % en `httpx`, `module`, `nodeinfo`, `modules/dvb` y `modules/descramble`
- [ ] Subir la cobertura de `internal/app` (23 % → 30 %: token, listas y rollback ya cubiertos; falta `Main`/`run`, que arranca todo el agente) (`internal/configbundle` ya en 92 %): son los comandos de instalar, actualizar y volver atrás
- [x] `playout.measure` cuenta como segundo completo los segundos parciales que rodean un corte: sin PCR, la tasa de salida baja 6 a 10 % durante unos 10 s tras un corte de 1,5 s (medido: 1500 → 1405 kbps). Con instrumentación de cobertura la prueba de tasa del buffer rozó su margen (−17 %) → corregido: los segundos que bordean un corte se excluyen de la medición (si no queda ninguno, se usan todos); prueba nueva que falla sin el arreglo
- [x] `backupData` (copia al actualizar y base de `rollback`): las bases SQLite (`nodo.db`, `iptv.db`) se guardan como copia consistente de cualquier tamaño y en uso (antes se saltaban si pasaban de 8 MiB y se copiaban archivo por archivo con el servicio escribiendo); sin `-wal`/`-shm` ni copias de migración; al restaurar se borran el `-wal` y `-shm` de la base reemplazada
- [x] `agent/modules/iptv/store.go` (1.376 líneas) partido por entidad en `schema.go`, `store_catalog.go`, `store_packages.go` y `store_subscribers.go`, sin cambiar una sola declaración (mismo conjunto de funciones y tipos antes y después) y con las pruebas del paquete en verde
- [x] Partir `src/pages/IptvPage.tsx` (4.676 líneas) en `src/pages/iptv/` (abonados, paquetes, calidad, mensajes, canales, cobros, equipos, importación, ajustes y compartidos); la página queda en 139 líneas, sin ciclos de importación
- [x] Regla del proyecto (CLAUDE.md): ningún archivo de código propio pasa de 800 líneas; lo verifica `src/core/repoRules.test.ts` en cada push. Partidos sin cambiar comportamiento: 9 de Go (`tunnel.go`, `server.go`, `runtime.go`, `catalog.go`, `admin.go`, `device_api.go`, `import.go`, `resellers.go`, `reader_test.go`; mismas 434 declaraciones), 4 del panel (`es.ts` con textos idénticos, `iptv.ts`, `types.ts`, `subscribers.tsx`), `tv.js` en 10 piezas de `agent/modules/iptv/tvsrc/` (el servido se genera idéntico con `node scripts/build-tv-js.mjs`) y 3 de Android (compilado en CI)
- [ ] Rediseñar para bajar de 800: `Watch.kt` (1.247; `WatchScreen` es un solo composable de unas 1.100 líneas, pasar a un estado propio y sub-composables) y `AppModel.kt` (1.145; separar en clases colaboradoras: cuentas/Xtream, mensajes, guía, bucles). Están en la lista de pendientes de la prueba, con tope
- [x] Regla del proyecto: el panel usa los componentes de HeroUI, sin `<button>`, `<input>`, `<select>` ni `<textarea>` nativos (excepción: selector de archivo oculto con comentario `native:`); unos 55 controles cambiados (`ToggleButtonGroup` vía `Choice`, `Tabs`, `Checkbox`, `Select`, `TextArea`, `Link`, `Button` con la clase `plain`); lo verifica la misma prueba
- [x] `/healthz` (ya existía) y `/metrics` en formato Prometheus (autenticado) para monitoreo externo
- [x] Pruebas de carga de la pasarela y del HLS de salida (gateway: 150 espectadores, un solo join, sin fugas; HLS: 40 lectores en paralelo, en orden y sin fugas)

## Traspaso de sesión (2026-12-21)

Rama de trabajo: `claude/busy-babbage-m9yzw4` (último commit al escribir esto: `91a2a3c`). No hay PR abierto. La CI del agente
está en verde hasta `f859525`; la de `91a2a3c` quedó disparada y sin revisar. La CI de la app Android (`tv-android.yml`, nueva)
pasó en `e5a7262`. Reglas del proyecto: respuestas en español; código, comentarios y commits en inglés; textos del panel en
`src/i18n/es.ts`. Los commits de la nube llevan los trailers `Co-Authored-By` y `Claude-Session`.

**Hecho en esta sesión (resumen)**
- [x] Robustez del agente: migraciones por transacción con copia previa, `restore-db`, copia consistente de las bases, CI con gofmt, staticcheck, govulncheck, job `realtime` y piso de cobertura.
- [x] `/metrics` (Prometheus), pruebas de carga del gateway y de HLS, `playout.measure` corregido.
- [x] Cobertura nueva: `configbundle` 92 %, `httpx` y `module` 100 %, `nodeinfo` 91 %, `dvb` 57 %, `internal/app` 30 %.
- [x] Panel: `IptvPage.tsx` partido en `src/pages/iptv/`; alta de TV ofrece todos los abonados y muestra errores con reintento; formularios a pantalla completa en celular con el campo en foco visible (`ResponsiveOverlay`); sin scroll horizontal a 320, 375 y 768 px; Audiencia rediseñada.
- [x] App Android: OK sobre un canal ya lo sintoniza (la fila Favoritos/Opciones de la lista en TV quedaba seleccionada); las flechas de categorías son botones con contador; inicio limpio al iniciar sesión.
- [x] CI nueva `tv-android.yml`: compila y prueba `apps/android` en cada cambio.

**Pendiente, en este orden**
- [ ] **Bug de la app: cerrar sesión y volver a entrar, el canal no carga.** Sin causa confirmada; solo se añadió un inicio limpio (`stopWatching()` en `login`). Falta saber, con el equipo real, si al cerrar sesión la app se cierra o vuelve a la pantalla de entrada, qué muestra tras volver a entrar (Sintonizando, error o negro) y si es TV o teléfono. Código: `AppModel.logout/login/route/watch`, `NodoPlayer.stop/play`. **2026-12-21, emulador Android TV 14 en WSL contra un Nodo local (dos canales ffmpeg, abonado de prueba): no se reproduce.** Al cerrar sesión la app vuelve a «Habilite este equipo» (no se cierra) y al volver a entrar con usuario y contraseña el canal carga, en TV y en teléfono, en el primer canal y en otro, entrando enseguida o tras 45 s, con la versión actual y con la de antes de `efe3567`; con una cuenta Xtream (contra el Xtream del mismo Nodo) también. Lo que el emulador no cubre: multicast (FTTH) y el servidor y el equipo reales; hace falta saber en qué equipo, con qué cuenta (Nodo o Xtream) y qué muestra.
- [ ] Probar en una TV y un teléfono reales los cambios de la app Android y los formularios a pantalla completa del panel.
- [ ] Revisar con datos reales y largos las pantallas del panel (la auditoría de desborde se hizo con datos de ejemplo).
- [x] Regenerar `agent/internal/web/dist` (panel embebido) con `scripts/build-agent.sh` — hecho en `248cde1` (2026-12-21), tras typecheck, lint, las 463 pruebas del panel y `gofmt`/`vet`/pruebas del agente en Linux sin ffmpeg. La rama `claude/busy-babbage-m9yzw4` quedó integrada en main.
- [ ] Revisar la CI de `91a2a3c`.
- [ ] Cobertura: `Main`/`run` de `internal/app` (arrancan todo el agente), `modules/dvb`, `modules/descramble`, `testutil`. Lo de `dvb` que falta es acceso al hardware (ioctl): no se puede probar sin tarjeta.
- [ ] Seis advertencias `exhaustive-deps` del panel (a propósito como advertencias; cambiarlas puede alterar cuándo corren los efectos).
- [ ] Decisiones abiertas del plan (1 a 6 y 8): son del dueño del proyecto.

**Cómo verificar sin romper nada**
- Agente: `cd agent && gofmt -l . && go vet ./... && go test ./...` (la suite de `internal/service` tarda unos 285 s y necesita ffmpeg; `-race` solo corre en CI).
- Panel: `npm run typecheck && npm run lint && npm test && npm run build`.
- Responsivo: levantar el agente con el panel embebido y recorrer rutas a 320, 375 y 768 px midiendo `scrollWidth - clientWidth` (el script usado no se guardó en el repo).
- Se dispara la CI del agente con `gh api -X POST repos/HCDestroyer/mediamtx-ui/actions/workflows/agent.yml/dispatches -f ref=claude/busy-babbage-m9yzw4`; lo mismo con `tv-android.yml`.
- El servicio de recordatorios persistentes (`send_later`) fue rechazado en esta sesión; los temporizadores solo viven mientras la sesión esté abierta.

## Decisiones abiertas (plan §10)

- [ ] 1. Marcas y modelos de TV de los hoteles, y modelo de OLT del FTTH
- [ ] 2. Porcentaje de canales MPEG-2/MP2 y hardware de transcodificación en headend y nodos
- [ ] 3. Modelo de STB Android para el modo operador
- [ ] 4. Nombre y marca de las apps
- [ ] 5. Si el nodo de sitio del hotel es siempre del operador o algún cliente querrá comprarlo
- [ ] 6. Roku: cuántos abonados y hoteles lo usan, y qué vía de distribución acepta hoy Roku (beta o tienda con certificación)
- [x] 7. Factura fiscal: Nodo no emite FEL; la factura la hace Argos (cerrada el 17 dic 2026)
- [ ] 8. Medios de pago: solo registro manual o también pago en línea (qué pasarela) para el QR de la pantalla de pago
- [x] 9. Argos: resuelta por el contrato `contrato-nodo-iptv.md` 0.4.0 (17 dic): observaciones de Nodo aceptadas y hoteles fuera de la integración

## M0 · Módulos y ediciones — ✅

- [x] Registro de módulos `internal/module` y puntos de extensión (`media.DescramblerFactory`, `configbundle.Extension`, `module.AstraImporter`) — v0.6.0
- [x] `dvb` y `descramble` pasados a `agent/modules/`; programa común en `internal/app` — v0.6.0
- [x] Ediciones `cmd/nodo-agent` (Full) y `cmd/nodo-site` (Site) — v0.6.0
- [x] `edition` y `modules` en `/api/v1/info`; el panel oculta Satélite/Softcam sin su módulo — v0.6.0
- [x] `release.sh` y `nodo-agent update` por edición — v0.6.0
- [x] Hecho cuando: Full igual que antes (tests + e2e) y Site sin `dvb`/`descramble`/`softcam`/`csa` — verificado para v0.6.0 y v0.6.2
- [x] Desplegada v0.6.2 en headend y nodos (salvo uno sin acceso SSH) — 2026-12-17
- [x] Edición TV `cmd/nodo-tv` (iptv, multicast y pasarela, sin `dvb`/`descramble`); `release.sh` construye full, site y tv

## Fase 0 · Contrato — ⏭️

Hecho cuando: **OpenAPI revisado y fixtures listos.**

- [x] Modelo de canal: `lcn`, `key` estable, logo, categoría, `epgId`, idiomas de audio, subtítulos, entregas (multicast, HTTP-TS, HLS) con `networks` (plan §4.5): `GET /nodo/v1/canales`, `apiVersion` 1
- [x] Idioma del audio de salida (base: se elige en Estructura y por entrada desde v0.6.2): la lista de canales lleva los idiomas de audio y subtítulos que anuncia la salida
- [x] Número de canal (base: el M3U de `/play` ya lo lleva): `num` (lo que marca el espectador) y `lcn` (el de la NIT)
- [x] Modelo de cuentas: **abonado** (paquetes, caducidad, límites) y **sitio** (paquete único, habitaciones como dispositivos) (plan §4.6, Xtream §4)
- [x] Modelo de dispositivo: emparejamiento por código, alta por MAC + token de dispositivo (plan §4.6): tabla `devices` en `iptv.db`, token de 32 bytes guardado como SHA-256
- [x] OpenAPI de la Lineup API con versión y ETag: `agent/modules/iptv/device_openapi.yaml`, servido en `/nodo/v1/openapi.yaml`; una prueba exige que cada ruta esté descrita
- [x] Configuración que el panel envía al equipo: modo (Televisor o Teléfono/tableta), entrega principal y de respaldo, canal de arranque, modo niños (plan §4.5, §6.3): `GET /nodo/v1/equipo`
- [x] Descriptor del sitio firmado (Ed25519) y endpoint de descubrimiento: sitio, versión, formas de entrega ofrecidas y la recomendada (plan §4.5): `GET /nodo/v1/sitio`, firma en `X-Nodo-Signature`
- [x] Fixtures: lineup de ejemplo, un abonado FTTH, un sitio hotel con habitaciones: ejemplos del OpenAPI (`SitioFTTH`, `LineupFTTH`, `LineupHotel`), comprobados contra los tipos del servidor
- [x] Revisión del OpenAPI: una prueba compara los campos de cada respuesta y cuerpo documentados (sitio, registro, estado del equipo con su configuración y cuenta, estado de cuenta, lista de canales, guía, informe de red, mensajes; y en el contrato con Argos: credenciales, abonado, vista, equipo y aviso de equipo) con los tipos del servidor, en los dos sentidos y anidados; encontró `cut` de la lista de canales sin documentar
- [ ] Cerrar al menos las decisiones 1 y 5 antes de empezar la fase 1

## Fase 1 · Headend IPTV — 🔨

Hecho cuando: **hotel piloto operando con TVs en modo hospitality; VLC, Kodi y TiviMate reproducen el multicast en LAN y por la
pasarela en Wi-Fi.**

Plan de multicast (§4.1):
- [x] Rango por sitio con asignación automática y estable por canal, editable a mano (módulo `multicast`, página Multicast)
- [x] Validación de colisiones grupo:puerto y avisos de TTL/interfaz (una interfaz que el equipo no tiene se rechaza)
- [x] Casilla "Salida multicast" en el canal (debajo sigue siendo un `Output`), con "encender todos"
- [x] Exportación del plan en CSV (y JSON por la API) para switches y OLT

TS limpio (§4.2):
- [x] SDT con nombre y proveedor, `service_id` estable (el estabilizador; el plan muestra el SID)
- [x] NIT con LCN: descriptor EACEM 0x83 en el PID 16, nombrado en el PAT; el plan multicast copia el número de canal al LCN (1-1023)

Pasarela multicast → HTTP (§4.3):
- [x] `GET /udp/<grupo>:<puerto>` y `/rtp/...` compatibles con udpxy (módulo `gateway`, puerto propio)
- [x] Una unión IGMP por grupo con fan-out; se suelta 3 s después del último cliente; límite de espectadores; probado con multicast real en Linux
- [x] Solo con token o IP permitida, y solo grupos del plan del sitio (más redes extra de otro headend)

Listas y red:
- [x] M3U con `udp://@` (plan) y `http://` (pasarela, lleva el token)
- [x] Página "chequeo de red": grupo de prueba numerado (pérdidas exactas) y escucha de cualquier grupo con origen, tasa, errores, canal y LCN; probado con multicast real en Linux
- [ ] ⛔ Mapa de canales para TV de hotel: LG Pro:Centric (decisión 1; verificar con un TV real)
- [ ] ⛔ Mapa de canales para TV de hotel: Samsung hospitality (decisión 1; verificar con un TV real)
- [ ] Hotel piloto

## Fase 2 · Abonados y Xtream — 🔨

Hecho cuando: **TiviMate y Smarters entran con abonado y respetan límites; OLT de prueba filtra por paquete.**

- [x] Hub: escrituras agrupadas y arranque en GOP (el espectador nuevo recibe PAT, PMT y el GOP en curso). Medido con GOP de 4 s: primer cuadro decodificable de 2,9 s (mediana) a 0,01 s
- [x] Abonados y paquetes en sqlite (Xtream §4): módulo `iptv` en la edición Full, `iptv.db` con categorías, bouquets, paquetes y abonados; contraseñas PBKDF2
- [x] Categorías y bouquets propios; `stream_id` y `category_id` estables por canal
- [x] Migrar lines de otro panel: volcado de MySQL (tablas lines, bouquets, categorías, streams) o CSV, con simulación; conserva usuario, contraseña, caducidad, conexiones, bouquets, `stream_id` y `category_id`
- [x] Pantalla del panel para la migración (subir el volcado, ver la simulación, corregir canales sin pareja)
- [x] Sitios y habitaciones: abonado tipo sitio con sus redes, habilitación automática y bienvenida; habitación única por sitio; los TV que llegan desde la red del hotel entran a su sitio; un TV de sitio solo ve canales desde esas redes; el límite de un sitio es por habitación, no por pantallas
- [x] Dispositivos: emparejamiento por código, revocación, límite por abonado (límite del paquete o pantallas + 2; `POST /nodo/v1/emparejar` desde el teléfono del abonado)
- [x] Alta por MAC con token de dispositivo, bloqueo de MAC repetida sin token, importación CSV (la MAC preasignada se habilita sola al primer contacto; los intentos con MAC copiada quedan anotados)
- [x] Endpoint de descubrimiento en el agente, firmado con la clave del operador; la clave privada fuera del repo (el nodo genera la suya y el panel importa la del operador; la recomendación de multicast sale de las redes configuradas)
- [x] Registro de equipos pendientes (MAC o identificador, código corto, tipo detectado, pruebas de entrega)
- [~] Portal de operación con listener propio y roles atención y técnico (plan §4.9): rol **Atención** hecho en el panel (abonados, equipos de TV, quién está viendo y la contraseña de Argos; sin catálogo, servicios ni ajustes; menú y pestañas reducidos a su trabajo). rol **Técnico** hecho (activar, preasignar y configurar TVs, su calidad, y servicios/rutas/multicast en lectura; sin abonados ni cobros: el servidor lo cierra ruta por ruta, `auth.Allows`). Falta el listener propio del portal

- [x] Revendedores (2026-12-19): rol «Revendedor» en las cuentas del panel, que solo llega a sus líneas (ni lectura del
  resto); en IPTV → Revendedores el operador le asigna paquetes con su precio en créditos por mes, un máximo de líneas,
  lo pausa y le carga créditos (con historial). El revendedor vende (1 a 12 meses), renueva, pausa, cambia contraseña,
  ve los datos de conexión y elimina (sin devolución). Cada venta y renovación descuenta créditos en la misma
  transacción. Quitar un revendedor deja sus líneas al operador.
- [x] Migrar lines conserva los revendedores: los usuarios del panel anterior (`users` o `reg_users`, sin los del grupo
  administrador) que tienen lines pasan a revendedores con su saldo, y sus lines los llevan como dueño (`member_id`); una
  segunda migración no vuelve a sumar el saldo. Sus cuentas del panel no se migran
- [x] El operador pasa una línea a un revendedor o la devuelve (Abonados → ⋯ → «Pasar a un revendedor»): sin mover
  créditos, respeta el tope y la pausa del revendedor, queda en los movimientos de ambos; las de Argos no se pasan
- [x] Líneas de prueba de revendedor: 24 h gratis, tope por revendedor en 24 h móviles, de un paquete que vende, cuentan
  en su máximo; renovarla la cobra como venta; queda en sus movimientos; la que vence sin renovarse se quita sola a los
  3 días y libera el cupo
- [ ] Sub-revendedores, si hace falta
- [ ] Portal: abonados (alta, baja, suspender, paquete, límite de equipos), paquetes con sus canales, sitios y habitaciones
- [ ] El central manda: abonados y paquetes en el central, copia de lo suyo en cada nodo de sitio
- [x] Panel "Equipos por habilitar": asignar a abonado, sitio o habitación, modo, entrega principal y respaldo, canal de arranque, modo niños; "Habilitar y enviar" (pestaña Equipos de IPTV, con vista por sitio y cuadrícula de habitaciones)
- [x] Cambiar la configuración de un equipo habilitado desde el panel, sin ir al sitio
- [x] Configuración por defecto en la cuenta del abonado (modo, entrega y respaldo) para el atajo con usuario y contraseña, el emparejamiento por código y el panel en automático; si el equipo no puede usarla (Apple/Roku, multicast por inalámbrico) se elige sola. Es de Nodo: Argos no la pisa
- [x] `player_api` (login, categorías, canales), `get.php`, `/live/*.ts` y límites de conexión (Xtream fase 2); listener propio del módulo, separado del panel
- [x] Límite de pantallas: el zapping desde la misma IP reemplaza la sesión vieja; otra IP se rechaza al pasarse. Un equipo Nodo TV cuenta por equipo, no por IP: su canal nuevo reemplaza al anterior al momento (antes, un TV que alternaba IPv4 e IPv6 se quedaba sin pantallas al hacer zapping)
- [x] Altas y bajas de abonados desde el panel (Xtream fase 3): página IPTV con abonados, paquetes, bouquets, canales, categorías, en línea, migrar y ajustes; e2e `iptv.e2e.cjs` contra un agente real
- [x] EPG XMLTV: `xmltv.php` y `get_short_epg` con ahora/después de la EIT de cada canal; `GET /nodo/v1/guia` para las apps; Nodo TV lo muestra en el banner (con barra de avance) y en la lista
- [x] Salida HLS `.m3u8` por abonado (Xtream fase 5), con los enlaces de segmento por `stream_id`
- [x] Acceso por abonado (fibra o inalámbrico) y redes inalámbricas en Ajustes: en inalámbrico los equipos arrancan en HTTP-TS con respaldo HLS, nunca multicast por defecto; la app recibe `link` para ajustar su búfer
- [x] Exportar grupos por paquete para los perfiles IGMP de la OLT: botón "Grupos para la OLT" en cada paquete, con rangos compactos, lista de canales, canales sin grupo y CSV (sin comandos de fabricante hasta probarlos con la OLT real)
- [~] Prueba con TiviMate, Smarters y Kodi: VLC, ffmpeg y ffprobe reproducen por `/live/…/N.ts`, `.m3u8` y la forma corta `/user/pass/N`; `player_api`, `get.php` y `xmltv.php` también aceptan POST (Smarters). Falta probar las tres apps en un equipo real

## Fase 3 · App Android — 🔧 (`apps/android`, sin probar en cajas reales)

Hecho cuando: **FTTH piloto: zapping < 1 s por multicast en STB y cambio a HTTP solo fuera de casa.**

- [~] App móvil, Android TV y Fire OS sobre la Lineup API: un APK (API 23+, Android 6), Kotlin + Compose + Media3; compila y pasa sus pruebas; falta probarla en cajas reales
- [x] Primera vez: escribir el servidor (grabado de fábrica con `NODO_SERVER`), verificar la firma Ed25519 con las claves del operador (`NODO_SITE_KEYS`) y probar el multicast del sitio
- [x] Pantalla de espera con MAC (o id de instalación) y código; arranca sola al recibir la configuración
- [x] Atajo: usuario y contraseña del abonado en la pantalla de espera, habilita al momento; sin guardar la contraseña; bloqueo tras 5 intentos
- [~] Modo Televisor o Teléfono/tableta: al primer inicio la app pregunta (con lo detectado primero; se cambia en Opciones → «Este equipo»); televisor siempre a lo ancho, teléfono gira libre: derecho, imagen arriba y lista de canales táctil debajo; menús, mensajes y pantalla completa giran a lo ancho; en modo `stb` abre sola al encender y no pregunta. Falta probarlo en un teléfono real
- [x] App cerrada: rechaza servidores que no sean Nodo verificados; sin M3U ni URLs de terceros. Excepción decidida el 18 dic 2026: **cuenta Xtream** (0.5.0 escondida; desde 0.10.0 a la vista con «Usar una cuenta Xtream», porque el operador tiene servidores Xtream en producción) para ver los canales en vivo de un servidor Xtream con una línea (usuario y contraseña), sin las funciones de Nodo; se entra con la combinación ▲ ▼ ▲ ▼ ▲ de volumen o canal, desde el menú técnico o escribiendo `xtream` como dirección
- [x] Menú técnico oculto con PIN (`NODO_TECH_PIN`): en TV mantener OK 3 s sobre ⚙ Opciones en la lista (antes ▼ ▼ ▼ ▼ ▼ OK, que abría el menú al bajar 5 canales y elegir uno; cambiado en 0.13.1); en móvil 7 toques en la versión; también con ▲ ▼ ▲ ▼ ▲ en las teclas de volumen o de canal (en menos de 5 s, sin quitarles su función)
- [x] Entrega decidida por el operador (multicast UDP/RTP, HTTP-TS o HLS) con respaldo automático (1,5 s sin imagen en multicast); sin selector para el usuario
- [x] Modo Televisor: arranque a pantalla completa en el último canal (o el que fije el operador); Atrás vuelve al canal anterior, no sale de la app
- [~] Interfaz del lienzo "App Nodo TV: diseño": banner, lista con OK y categorías, ahora/después, pantalla de pago con QR, errores sin jerga; guía completa, favoritos (mantener OK), prueba de red con informe al panel y modo niños con las categorías «Para niños» del operador que cada familia ajusta en su TV (también en Nodo TV web: Ajustes → Canales para niños); fichas con foto de lo que dan (fotograma clave cortado por Nodo sin FFmpeg; JPEG con FFmpeg de respaldo) y programa de ahora; PIN de la familia, hora de dormir y tiempo de pantalla al día
- [x] Diagnóstico dentro del menú técnico (servidor y firma, entrega en uso y configurada, red, contadores, versión)
- [~] Modo operador en STB: "Pantalla de inicio: Nodo" desde el menú técnico y alta por MAC donde el sistema la deja leer; falta *device owner*
- [x] Abrir al encender (0.13.1): interruptor en el menú técnico; en Android 14 una ventana invisible de un punto deja abrir la app desde el arranque (probado en el emulador Google TV API 34: `BAL_ALLOW_VISIBLE_WINDOW`)
- [x] Buscar actualización en Mi cuenta (0.13.1): consulta al nodo en el momento
- [x] Dejar en modo niños desde la TV (0.13.1): sin el operador, vuelve al encender; el operador lo quita encendiendo y apagando el modo niños del equipo
- [x] Ícono nuevo de la marca (cuadro oscuro, 20 dic 2026), ícono temático de Android 13 y pantalla de inicio con Pantallín (0.13.1)
- [x] Actualización propia desde el nodo, sin tienda (0.7.0): el operador sube el APK en Equipos de TV → «App de Android»; Nodo lee paquete y versión del propio APK (manifiesto binario), lo ofrece en el estado del equipo (`app`) y lo sirve en `/nodo/v1/app.apk` con el token del equipo (admite `Range`). La TV muestra «Actualización» sobre la imagen (OK actualizar, Atrás más tarde: no vuelve hasta mañana; nunca en modo niños), baja y comprueba el SHA-256 y la instala con el instalador de Android (pide el permiso una vez; Android exige la misma firma; desde Android 12 las siguientes no piden toque). Cada llamada lleva `X-Nodo-App` y el panel muestra cuántas TVs siguen en una versión anterior. Falta probarla en una caja real
- [x] Audio que el equipo no trae (0.13.0, 23 dic 2026): decodificadores FFmpeg de AC3, E-AC3 y MP2 (LGPL 2.1, `apps/android/ffmpeg`, `.so` en el repo, `build.sh` los rehace con el NDK r26b); el equipo va primero y FFmpeg solo entra si no puede. En tcwifixui 4 de 115 canales los necesitan (2 AC3, 2 MP2; el resto H.264 + AAC). Probado en el emulador, en debug y en release achicada: AC3 y MP2 por FFmpeg, AAC por el del equipo. APK 2,3 → 3,9 MB
- [x] Latido de la app (estado cada 30 s, informe de red cada 10 min); en multicast, pedir y renovar el permiso (`multicastPermit`) y soltarlo al parar o pasar a HTTP
- [ ] FTTH piloto

## Fase 3b · Nodo Play para Windows — 🔧 (`apps/windows`)

Hecho cuando: **una PC con Windows 10/11 se instala, se habilita con el código y ve todos los canales con sonido.**

- [x] App Go + WebView2 (go-webview2, MIT): el lanzador de LG/Samsung embebido, Nodo TV web del servidor en una ventana propia, maximizada, F11 o doble clic para pantalla completa, una sola copia abierta, registro en `%LOCALAPPDATA%\NodoPlay`
- [x] Dirección local (0.1.1): un puerto (47390 o el siguiente libre; Windows reserva rangos para Hyper-V/WSL, y en la 0.1.0 el puerto por servidor caía en uno: «No se pudo abrir ese servidor») y un nombre `s<hash>.localhost` por servidor, `X-Forwarded-Host`: el HLS que prepara la app queda en el mismo origen que la página, sin CORS ni Local Network Access; cada servidor guarda sus datos aparte
- [x] Nodo TV propia de la app (0.1.1): `/tv/` sale de la copia de la app, así una PC tiene los arreglos aunque el servidor sea anterior. Probado el 23 dic 2026 contra un servidor v0.9.0 (pantalla del código) y el Nodo de prueba (AC3 con sonido)
- [x] Barra de título propia (0.1.1): sin la de Windows, con arrastrar, doble clic, pantalla completa/minimizar/maximizar/cerrar y el servidor en uso; se esconde sobre el canal
- [x] «Otro servidor» (0.1.1): el lanzador con `NODO_SERVICE_URL` lo muestra; Nodo TV corre en `nodo.localhost` y pide el servidor por su nombre local (CORS solo para el lanzador), los canales van por FFmpeg (MPEG-TS, HLS de respaldo); el servicio cuenta el uso como `windows`
- [x] App Android 0.13.2: el aro de carga de un canal muestra su logo, como Nodo TV
- [x] Reproductor propio con FFmpeg 6.0 LGPL estático (5,9 MB, `apps/windows/ffmpeg/build.sh`): toma el MPEG-TS por HTTP, copia la imagen, pasa el audio a AAC estéreo; MPEG-2 (y HEVC donde no se decodifica) a H.264 con Media Foundation. FFmpeg atado a la app con un *job* de Windows. Probado el 23 dic 2026 con el Nodo de prueba: AC3, MP2 y MPEG-2 entrelazado con imagen y sonido
- [x] Equipo «Windows (Nodo Play)» en el panel; el revendedor lo habilita desde **Pantallas** de la línea (también para LG, Samsung y Android)
- [x] Instalador NSIS por usuario, sin administrador (4,7 MB; `apps/windows/build.sh`, NSIS en Docker), desinstalación limpia; LICENSES.txt y FFMPEG-BUILD.txt
- [ ] Multicast (permiso del servidor y grupo), buscar actualización, abrir al iniciar Windows, firma del instalador
- [x] Radio, etapa 1 (23 dic 2026): Canales y paquetes → **Radios** (emisoras por paquete, para niños, orden, logo, «Probar»); Nodo TV web con la sección Radio (Opciones, Ajustes, barra del ratón, botón en modo niños), el audio pasa por el Nodo con el permiso del equipo (la TV nunca ve la dirección), .pls/.m3u e ICY resueltos, HLS rechazado por ahora. Probado en navegador contra un Nodo local: MP3, .pls, emisora caída con reintento, modo niños y vertical
- [x] Radio, etapa 2 (23 dic 2026): la app Android tiene su pantalla Radio (Opciones → Radio, botón en modo niños), con un reproductor de audio aparte que reintenta solo y recuerda la última emisora; la imagen descansa mientras suena y Atrás vuelve al canal. Probado en el emulador Android TV contra un Nodo local (MP3, .pls, reintento, modo niños). Falta probar en teléfono vertical y en cajas reales, y sacar una versión de la app
- [x] Radio, etapa 3 (23 dic 2026): lo que suena ahora (el Nodo pide los metadatos ICY, los saca del audio y los da en `/nodo/v1/radios/now`; Nodo TV web y Android lo muestran), emisoras HLS (el Nodo sigue la lista en vivo y entrega AAC/MP3 continuo; no las cifradas ni fMP4) y las emisoras en el archivo del catálogo (paquetes por nombre). Probado en emulador Android TV y en Chrome contra un Nodo local con una emisora con títulos y una HLS en MPEG-TS. Falta probar con emisoras reales de internet y en LG/Samsung
- [x] Radio en el teléfono (23 dic 2026): botón Radio en la barra del teléfono, Radio primera en Opciones (TV y teléfono) y en el teléfono sigue sonando en segundo plano (servicio de reproducción Media3 con notificación, pantalla bloqueada, auriculares; se detiene al quitar la app de recientes; en TV y cajas se sigue deteniendo al salir). Probado en el emulador en modo teléfono vertical y en modo TV. Falta un teléfono real y sacar versión de la app
- [ ] Probar la reproducción en una PC del operador contra un servidor real

## Fase 4 · EIT, HLS y Web TV — ⏸️

Hecho cuando: **un TV de hotel muestra "ahora/después" y la app corre en un LG y un Samsung reales con HLS.**

- [~] EIT presente/siguiente: Nodo la lee de la entrada activa de cada servicio (tabla 0x4E, texto DVB ISO 6937/8859/UTF-8) y la reenvía en la salida con el número de servicio de salida, así los nodos alimentados por la principal también tienen guía (probado: un servicio alimentado por otro muestra la misma programación). Guía de los próximos días hecha con **XMLTV importado** (Ajustes → Guía de programación: hasta 5 direcciones .xml o .xml.gz, cada 6 horas o «Actualizar ahora»; enlaza por el «ID de guía» del canal o por el nombre; guarda 8 días; si todas las fuentes fallan se queda la guía anterior; el panel dice cuántos canales tienen guía, los errores por fuente y qué canales no la tienen). La sirve en xmltv.php (la semana), get_short_epg (`limit`) y get_simple_data_table, y a las apps en `/nodo/v1/guia/{key}?horas=`; el EIT sigue mandando en el ahora/después y la guía importada lo completa donde la señal no trae. EIT schedule de la propia señal hecho (tablas 0x50–0x5F del servicio activo): los canales sin guía importada toman de ahí sus próximos días, la importada manda cuando existe, y la tarjeta del panel dice cuántos la toman de la señal (en la demo con señales reales: 16 de 25 canales, unos 3 días). De paso, el texto en Latin-1 sin marca de tabla que empieza con «Á» ante consonante («Área») ya no se lee como ISO 6937 (en Nodo TV web y en la app Android 0.9.0 la programación recorre los días con ◀ ▶ y OK sobre un programa futuro pone un aviso ⏰ que al empezar ofrece verlo. La guía por días está en Nodo TV web y en la app Android 0.8.0, esta sin probar en un equipo: en la Guía, ▶ abre la programación del día del canal elegido, ▲ ▼ la recorre con la descripción, ◀ vuelve; «Después» queda bajo el programa actual de cada fila)
- [x] Segmentador HLS de salida en memoria (base: `/play/<id>/index.m3u8` ya existe): uno por canal compartido por todos. Segmentos de un grupo de imágenes (corte al primer keyframe tras 1 s) y lista de 24 s; el audio AAC se realinea por PES para que hls.js no reintente el mismo segmento sin fin. Desde que un equipo usa HLS, cada canal guarda unos segundos (hasta 3 MB) y el segmentador arranca con ellos: la primera lista ya trae varios segmentos y la TV empieza con reserva. Medido en la demo con canales reales: imagen en 0,26–0,37 s tras la tecla, sin congelarse después y con 5–9 s de reserva (antes: imagen al instante pero congelada 3–6 s). Canales entrelazados (PAFF) fallan a ratos solo en el navegador (Chrome); en IPTV Smarters y las apps funcionan todos, así que no se transcodifica
- [ ] Perfiles de transcodificación por canal, con aviso de qué canales los necesitan (decisión 2)
- [x] URLs firmadas con HMAC y caducidad: las URLs de la lista de canales llevan un ticket (equipo + vencimiento, 1 a 2 días, cambia una vez al día para no romper el ETag), nunca el token del equipo; la clave sale de la clave del sitio, así que todos los nodos del operador aceptan el mismo ticket
- [~] App Web TV (webOS, Tizen, navegador): versión ligera en el navegador hecha, servida en `/tv/` del puerto de abonados, con el diseño de `.claude/plan/diseno-tv/`: encendido con el código en grande, atajo con usuario y contraseña, banner con AHORA/Después y barra, tira de canales con categorías y ★ Favoritos (OK mantenido), guía «Ahora y después», sin señal con reintento solo y otro canal a mano, Atrás vuelve al canal anterior, pago y recordatorio, modo niños (salir: Atrás 3 s); HLS nativo o hls.js. Medido en local: primer cuadro 0,06–0,4 s tras la tecla. Lanzadores de LG webOS y Samsung Tizen en `tv-apps/` (recuerdan el servidor y abren su `/tv/`, así la app no se reinstala al actualizar Nodo; `tv-apps/build.sh` y guía en `tv-apps/README.md`). Ajustes (botón azul, «m», o «Ajustes» al final de la fila de categorías; con ratón, barra arriba a la derecha): idioma del audio predeterminado y por canal (Nodo deja en el HLS solo la pista pedida, `?audio=`), subtítulos CEA-608/708 encendidos/apagados y su tamaño, canal al encender, y «Mi cuenta y este equipo». Teclas de color: verde/«a» cambia el audio, rojo/«c» los subtítulos, amarillo la guía. Pantalla de pago con QR (texto dibujado en la TV o imagen del banco), cuentas e indicaciones, configurables en el panel y reemplazables por Argos. Tipografía Nunito incluida. Opciones (volumen, silencio, formato de imagen), «Estabilidad del video» con reserva automática según la red, pantalla «Prueba de red» con indicador animado, pasos detallados y «Cómo recibe los canales» (HLS, reserva, conexión, reproductor); el informe llega al panel en cada equipo. «Mi cuenta» con estado de cuenta y cerrar sesión. Estados claros: al abrir un canal, aro con el logo y el nombre (el canal anterior se atenúa; a los 5 s avisa que tarda más, a los 12 s sugiere cambiar con ▲ ▼), «Recuperando la señal…» si el video se queda esperando, y avisos con ícono propio (sin señal, sin red, cuenta bloqueada, pantallas en uso) con cuenta atrás visible del reintento. En el panel, carga con siluetas del contenido (avisa a los 8 s), error con motivo en palabras simples, detalle técnico, «Reintentar» y reintento solo, y listas vacías con el siguiente paso. Faltan los subtítulos DVB y de teletexto (pasarlos a WebVTT). Falta generar el .ipk/.wgt con las herramientas de LG y Samsung y probar en un TV real (usuario)

## Fase 5 · App Apple — ⏸️

Hecho cuando: **aprobada para distribución privada y AirPlay funcionando.**

- [ ] App iOS y tvOS con HLS
- [ ] Solicitud del permiso de multicast
- [ ] Cuenta de demostración y documentación para la revisión

## Fase C · Operación comercial — ⏸️

Hecho cuando: **un abonado pasa solo de al día a moroso y a corte, ve la pantalla de pago en su TV y vuelve solo a los canales al
registrar el pago; un evento anunciado aparece en los equipos de su paquete.**

Facturación (plan §4.10):
- [x] Precio por paquete; día de corte y días de gracia por abonado (el cobro se activa por abonado en «Cobros»; los ligados los cobra Argos)
- [x] Cargos por ciclo, registro de pagos en el portal y saldo: cargo automático el día de cobro (sin repetir el mes), pagos con forma de pago y nota, ajustes con motivo, quién registró cada uno; los pagos cubren primero los cargos más viejos. Lo usa también el rol Atención
- [x] Estados al día, moroso y corte, automáticos por fechas (cada 10 min) y manuales desde el portal; Nodo solo levanta los cortes que hizo él
- [x] Corte aplicado en el servidor: la Lineup API no entrega canales y Xtream rechaza el login (y se cortan las reproducciones abiertas). Canal del operador opcional (IPTV → Ajustes → «Canal durante el corte»): se elige uno de los canales o se arma uno con una tarjeta (título, texto, fondo; luego imagen o video propio en su pantalla de espera) que Nodo compila una vez a TS con FFmpeg y repite en loop, sin señal de origen (entrada `card://`). En corte la pantalla de pago de Nodo TV ofrece «Ver <canal>»; se ve solo ese, con el aviso «Servicio en pausa», OK o Atrás vuelve a cómo pagar y, al registrar el pago, vuelven todos solos. Xtream sigue rechazando el login en corte; las apps nativas deben mostrar el botón
- [x] Reactivación automática al registrar el pago que cubre el saldo; la TV muestra saldo y cargos pendientes en la pantalla de pago
- [x] Cobros del mes y exportación (sin factura FEL: la hace Argos, decisión 7): pestaña «Cobros» en Abonados, también para Atención, con mes anterior/siguiente, cobrado, cargado, ajustes, por cobrar hoy (morosos y en corte), cobrado por forma de pago, los movimientos y «Exportar a Excel (CSV)» (una fila por movimiento con su efecto en el saldo; notas que parecen fórmulas quedan como texto). API `GET /api/v1/iptv/billing/report?month=AAAA-MM`. Todo esto es para los abonados solo de Nodo; los ligados los factura Argos
- [ ] ⛔ Pago en línea con QR (decisión 8)

App:
- [x] Recordatorio de pago al encender y banner discreto en moroso (Nodo TV web y app Android)
- [x] Pantalla de pago en corte (monto, cómo pagar, "Ya pagué: comprobar") y vuelta sola al último canal (Nodo TV web y app Android)

Mensajes en pantalla (plan §4.11):
- [x] Tipos: evento en vivo ("Ver ahora" / "Recordarme", y aviso al empezar si la familia lo pidió), banner (se oculta a los 10 s), recordatorio y anuncio al encender — panel en Equipos de TV → Mensajes; API `GET /nodo/v1/mensajes`; hechos en Nodo TV web y en la app Android (0.4.0)
- [~] Segmentación por paquete, zona, estado (al día, morosos, cortados) o abonado; fechas, horario del día (también pasando la medianoche) y veces al día por TV — hecho; falta por sitio u hotel (parqueado con los hoteles)
- [x] Reglas: uno a la vez, solo sobre un canal que ya se ve (nunca cargando, con el banner del cambio, la lista, el teclado de números ni otra pantalla), nunca en modo niños salvo los marcados para niños, se cierran con OK o Atrás; un banner se cierra con cualquier tecla y deja zapear
- [x] Métricas: veces visto, cerrado y «Ver ahora» por mensaje, en el panel y en la ficha del abonado (los mensajes que le tocan ahora) — hecho; imagen opcional por mensaje subida desde el panel (JPEG, PNG o WebP hasta 1 MB, servida por su hash con caché permanente) en Nodo TV web y la app Android 0.6.0

Integración con Argos (plan §4.12; contrato `contrato-nodo-iptv.md`, pedidos a Nodo N-N1 a N-N5):
- [x] N-N1 · API `/integracion/` del contrato §4.1: abonados por `servicio_id`, estado con `aviso_mora`, credenciales, paquetes por `argos_plan_id`, catálogo de grupos de canales; `version`, firma v1, `Idempotency-Key`, RFC 9457 — hecho, apagado hasta generar token y secreto; OpenAPI 3.1 en `agent/modules/iptv/openapi.yaml`, servido en `GET /integracion/openapi.yaml` (incluye las llamadas de §4.2 como webhooks); la conciliación ya devuelve los equipos activos
- [x] Grupos de canales en el catálogo de Nodo (son los bouquets); 409 si un plan o abonado lo usa
- [x] N-N2 · Abonados solo de Nodo (`argos_servicio_id` nulo) y vinculación con `POST /iptv/vincular` — botón "Vincular a Argos" en el abonado; Nodo aplica nombre, plan, estado y `version` de la respuesta, conserva usuario y contraseña, y avisa los equipos que ya funcionan y el primer ingreso; los sitios no se vinculan
- [x] N-N3 · Llamadas a Argos (contrato §4.2): equipos (habilitado, configurado, revocado), primer ingreso y pedido de contraseña nueva (botón en el abonado de Argos); cola en `iptv.db` con firma v1, `Idempotency-Key`, reintentos 1 min → 12 h, en orden por abonado, rechazados visibles con "Reintentar"
- [~] N-N4 · TV según el contrato §6: `pendiente` con mensaje de instalación, recordatorio con `aviso_mora`, pantalla de pago con `estado-cuenta`, `baja` sin acceso — lado Nodo hecho: el estado del equipo trae `screen` (instalacion, recordatorio, pago, sin_acceso) y `GET /nodo/v1/equipo/cuenta` lee `estado-cuenta` de Argos con caché de 5 min y último dato si Argos no responde; pantallas hechas en Nodo TV web (pago con QR, recordatorio, «Mi cuenta» con estado de cuenta); también en la app Android (pago, recordatorio, instalación); Roku e iOS cuando existan
- [x] Ligados: Nodo no calcula mora ni cambia el estado; en el portal lo comercial se ve y se cambia en Argos — en un ligado el panel solo cambia nota y acceso
- [x] Contraseña de TV solo de Argos a Nodo, guardada con hash; `***` en la auditoría — los cambios de Argos (actor `argos`) y los del panel de IPTV quedan en la bitácora del agente, la contraseña solo como `***`
- [x] Conciliación con `GET /iptv/abonados?actualizado_desde=`; si Argos no responde, último estado — cada 15 min lo cambiado, completa cada día y con «Conciliar ahora»; aplica versiones nuevas; anota en el panel los servicios sin abonado, los ligados que Argos no lista y los planes sin sincronizar; nunca crea ni corta
- [ ] N-N5 · Entorno de prueba para Argos; credenciales por canal seguro
- [x] Usuario de TV único por Nodo; `422 iptv_usuario_ocupado`
- [x] Límites del plan: `pantallas` (reproducciones a la vez, mensaje en la TV al pasarse) y `equipos_max` (o `pantallas + 2`) — la app recibe `mensaje` listo para mostrar (`pantallas_ocupadas`, `limite_de_equipos`, `cuenta_sin_acceso` con `pantalla`); los reproductores Xtream reciben la respuesta simple. En multicast la pantalla se cuenta por equipo: la app pide permiso a `POST /nodo/v1/equipo/multicast` antes de unirse y lo renueva cada 60 s (zapear en el mismo equipo no suma); el freno duro es el perfil IGMP de la OLT, con el máximo de grupos por ONT que da la exportación del paquete (y los abonados con otras pantallas)
- [x] Estado de cuenta en caché unos minutos; respetar `429` con `Retry-After`; sin Argos, último dato y teléfono de soporte
- [x] Equipos a Argos con `equipo_id` de Nodo, `mac` o null, `tipo` opcional
- [x] Hoteles fuera de la integración (P3, decisión del PM 17 dic): instancia de Nodo propia por hotel, sin conector de Argos — un sitio no se vincula
- [x] Abonado de tipo sitio en la TV: sin recordatorio ni pantalla de pago; en corte "consulte en recepción"

Portal:
- [x] Resumen (activos, morosos, en corte, equipos en línea, cobros del mes): cifras arriba de Abonados y Equipos, y «Cobros» con el mes
- [x] Ficha del abonado (tocar su usuario en Abonados): datos, qué ve ahora, sus equipos de TV con su informe de red, saldo y últimos movimientos, y las acciones (cobrar, editar, contraseña, M3U, vincular, eliminar), y los mensajes que le tocan ahora en su TV

## Fase R · App Roku — ⏸️

Hecho cuando: **la app corre en un Roku real con HLS, entra con abonado por código y hay una vía de distribución confirmada.**

- [ ] ⛔ Verificar la distribución vigente de Roku para una app de operador: canal beta o tienda con certificación (decisión 6)
- [ ] ⛔ Medir cuántos abonados y hoteles tienen Roku (decisión 6)
- [ ] App BrightScript + SceneGraph: lineup, zapping con números y "último canal", favoritos, guía
- [ ] Reproductor HLS con el nodo `Video` (necesita el HLS de salida y la transcodificación de la fase 4)
- [ ] Cliente de la Lineup API escrito a mano, probado con los fixtures comunes
- [ ] Emparejamiento por código y PIN parental
- [x] Audiencia por canal: Nodo cuenta cada minuto los espectadores de cada canal (TS, HLS y permisos multicast, las mismas pantallas que limitan los planes) y guarda la suma por hora y el máximo a la vez (120 días, sin guardar quién). Canales y paquetes → **Audiencia** (operador): «Viendo ahora» (espectadores y hogares en este momento, por canal y cómo lo reciben, cada 10 s; `GET /api/v1/iptv/audience/now`), horas vistas, máximo a la vez, canales más vistos con su parte, a qué hora se ve, y canales que nadie vio en 7, 30 o 90 días; `GET /api/v1/iptv/audience?dias=`
- [x] Señal de los canales: cada minuto, por canal que corre, minuto con o sin señal y cortes, sumados por día (120 días; un canal detenido a propósito no cuenta). Arriba de Canales y paquetes → Canales: qué canales la perdieron en 7 o 30 días, cuánto, cuántos cortes y su porcentaje, con un cuadro por día; `GET /api/v1/iptv/availability?dias=`
- [ ] Latido de QoE cada 60 s
- [ ] Clave de firma de Roku guardada fuera del repo, con copia

## Fase B · Balancer — ⏸️

Hecho cuando: **un espectador OTT se reparte entre dos bordes según la carga, y apagar un borde mueve a los nuevos sin intervención.**

- [ ] Módulos `iptv/edge` e `iptv/balance` y edición Balancer
- [ ] URLs firmadas con Ed25519; el borde solo verifica la firma
- [ ] Extracción bajo demanda en el borde con una copia por canal
- [ ] Elección del borde por salud, subred, carga y canal abierto; 302 para clientes Xtream
- [ ] Alta con código de un solo uso, drenado y revocación de bordes
- [ ] Estado compartido entre bordes (pantallas por abonado, sesiones) en **Valkey** (licencia BSD) solo cuando haya más de un nodo sirviendo al mismo abonado; con un solo nodo el estado queda en memoria del proceso, que es más rápido. Dragonfly descartado por su licencia BSL
- [ ] Vista de todos los bordes en el panel del origen

## Fase 6 · Extras — ⏸️

- [~] Panel de QoE: Equipos de TV → **Calidad** (también para Atención) con las TV de peor a mejor según su informe de red (cortes por hora, reaperturas, velocidad, variación, tiempo de apertura), filtro fibra/inalámbrico, qué falla en palabras simples y qué revisar (radio del abonado, Wi-Fi de la casa, plan, ONT/fibra, tipo de entrega); historia de 7 a 60 días con el peor informe de cada TV por día y resumen por zona (dos meses guardados); aviso solo de las zonas que empeoraron (en la pestaña y en los pendientes de Inicio) y fuera del panel: IPTV → Ajustes → «Avisos al celular» manda a un chat de Telegram (bot del operador; el panel no ve el token) y/o a un webhook JSON propio el aviso de zona (una vez cada 3 días por zona), el de TV nueva esperando activación y el de canal sin señal más de 3 minutos y su vuelta (revisa cada minuto; un canal detenido a propósito no cuenta), con botón de prueba y el último error a la vista; si un destino falla, el aviso cuenta como entregado por el otro y no se repite. Falta correo o WhatsApp si hiciera falta
- [ ] SMPTE 2022-1 FEC
- [ ] Integración PMS (hotel) y facturación (ISP)
- [ ] Portal para MAG (`iptv/stalker`) y Vega OS, si hay demanda
- [ ] Catch-up y timeshift

## Retransmisión (2026-12-25)
- [x] Módulo `agent/modules/restream` y grupo «Retransmisión» del panel (En vivo con sala de control, Destinos, Estadísticas): cada destino por separado, calidad por destino, título y descripción, respaldo (canal, cartel, imagen o video), horario, espectadores e historial. [Guía](../../docs/nodo-retransmision-guia.md)
- [x] YouTube y Facebook con cuenta (código en otro dispositivo) y publicación cruzada de Facebook: probado contra servidores simulados
- [ ] Probar YouTube y Facebook con cuentas reales (el operador crea sus aplicaciones)
- [ ] Medir una conversión UHD en el servidor donde se vaya a usar
- [x] Recibir por varios enlaces a la vez (`srtla://`): receptor propio en `agent/internal/bond` delante del SRT nativo, página «Recibir» con lo que trae cada enlace y la dirección para el emisor; probado con tres enlaces simulados (uno lento, uno con pérdidas) y cortando uno. Falta probar con una app real por Wi‑Fi y datos móviles.
- [x] Recibir por un solo enlace, SRT o RTMP, con los pasos de cada programa. La entrada `rtmp://:puerto/app/clave` espera al emisor (`agent/internal/media/rtmpin.go`)
- [x] **Nodo Enlace** (`apps/enlace`, Windows y Linux): reparte la señal de OBS, vMix u otro programa entre todas las redes de la computadora. Motor propio en `agent/uplink`, que también usa la salida `srtla://` del servidor. Probado con tres redes limitadas de verdad (5 y 40 Mbps), cortando el cable y luego el Wi‑Fi: sin perder nada
- [x] Nodo Enlace 0.2.0: elige la calidad por el hardware (de un procesador sencillo a tarjetas 4K) y por lo que miden las conexiones, trabaja en un perfil propio de OBS y ajusta los Mbps en vivo. Probado con OBS 32.2.2 y OBS Rust 1.1.2 de verdad: de 30 a 4 Mbps en plena transmisión sin perder un paquete; H.264 y H.265 con NVIDIA, y solo con el procesador
- [x] Nodo Enlace mide bien un enlace que pierde algo (móvil): perder una confirmación se tomaba por un enlace lleno, y con un 2 % de pérdida 1 de cada 10 mediciones salía a menos de la mitad
- [x] La recepción por varios enlaces deja su puerto abierto entre un emisor y el siguiente: volver a transmitir pasa de unos 6 s a menos de uno
- [x] Cambiar las salidas de un canal no lo reinicia: solo reconecta la salida que cambia, y las demás, las entradas y quienes lo ven siguen sin cortes
- [x] Tampoco lo reinicia cambiar las entradas, el búfer, el respaldo o la calidad: los respaldos se editan sin que se note, y la entrada al aire se queda hasta que la nueva esté lista (15 s como máximo). El búfer, la revisión de calidad y el tiempo de una entrada antes se guardaban y no hacían nada hasta reiniciar. Solo reinician encender o apagar, «tal como llega» y el descifrado. El búfer nuevo se llena mientras el canal sigue al aire, y nunca se pasa a una entrada con el suyo a medias. Prueba de resistencia: 18 canales cambiados al azar sin un silencio ni un paquete perdido (`NODO_SOAK=38`)
- [ ] Probar Nodo Enlace con vMix, con tarjetas AMD e Intel, y con un módem o teléfono por USB
- [x] Nodo Enlace 0.2.0 publicado en la v0.16.0 (2026-12-25) y en Descargas del sitio, para Windows y Linux
- [x] La pérdida por varios enlaces contaba como perdidos los paquetes que solo llegaban tarde, y una pérdida suelta como dos (en la v0.17.0)
- [x] Transmitir desde un iPhone con una app SRTLA por Wi‑Fi y datos móviles (2026-12-26): apagar el Wi‑Fi a mitad de la transmisión no la corta, y al volver se suma solo
- [x] Cada cuenta y cada destino son de quien los conectó, y el destino se puede compartir con otra persona del panel (publicado en la v0.17.0, 2026-12-26): probado en un servidor de prueba con tres usuarios, cortando en vivo al dejar de compartir
- [x] Facebook: solo se piden los permisos para publicar; los de publicación cruzada, si un administrador la activa. Falta probarlo con una cuenta real
- [ ] El QR de la guía «Cómo transmitir» para el teléfono: dar la configuración completa de la app, con el motor SRT que acepta contraseña
- [x] Reenvío probado entre dos servidores reales (2026-12-28, publicado en la v0.18.0): un canal en su resolución por SRT y otro convertido a 720p por RTMP, con cortes de red de 0,6 y 9 s, 5 % de pérdida, unión de dos redes, respaldo en cadena, reinicio del servidor, receptor apagado y clave cambiada. De ahí salieron el envío SRT propio (sin depender del FFmpeg del sistema), el reloj de la señal cada 40 ms, el arranque desde la última imagen completa, el saludo SRT que se repite y la recepción que se abre al instante. Falta: unión con licencia, y probar con plataformas reales
- [ ] **Nodo Estudio**, pedido el 2026-12-26: primero en la computadora y después en el móvil (plan en `estudio-movil.md`): modo estudio, varias cámaras, audio externo, ATEM y SeeMo. App libre en su propio repositorio, con `libobs` como motor. **0.1.0 para Windows hecha el 2026-12-26**, sin publicar; **0.2.0 el mismo día**: biblioteca de gráficos (tercios inferiores, logo, publicidad, texto que corre, reloj, páginas web), página web como toma y ventanas con nuestro estilo; **0.3.0 el mismo día**: título, destinos y RTMP propios del servidor desde el estudio, control del ATEM por USB y red, y licencia de varias conexiones en el servidor (sale con la próxima versión de Nodo). **0.6.0 publicada el 2026-12-26**; **0.7.0 con ventana nativa publicada el 2026-12-27**; **0.8.0 publicada el mismo día**: mover y recortar en el lienzo, ventanas por pestañas, formas con bordes y neón, y gráficos que salen solos con cada cámara del ATEM; **0.9.0 publicada el 2026-12-28**: sonido e imágenes del ATEM y entradas de cualquier tamaño. **En `main` desde el 2026-12-30, sin publicar**: todo lo del servidor desde el estudio, escenas que se arrastran y agrupan, monitores fijos y tres automáticos. Pedido: una IA que dirija (plan en `estudio-movil.md`). Falta probar con equipos reales; sigue grabar cada cámara y clips
- [ ] Idea: estudio propio (escenas y mezcla). OBS Rust (GPL‑2.0) y midulive (GPL‑3.0, solo macOS) no pueden entrar en Nodo cerrado: ni copiar ni leer su código para rehacerlo. Smelter pide licencia comercial en vivo. Piezas que sí: Open Live Studio (MIT, web), wgpu y windows-capture (Windows), RootEncoder (Apache‑2.0, Android)

## Pedidos del panel (2026-12-18), en orden
1. Galería de logos: subir (PNG/JPEG/WebP, sin SVG), elegir desde el formulario del canal, conectar una galería externa por URL base con asignación automática por nombre, asignación masiva y vista clara/oscura.
2. Servidor IPTV con funciones al estilo de un panel Xtream, diseño propio (nunca copiar código de XC_VM):
   - varios puertos de abonados en un campo propio (lista), no metidos en la dirección;
   - descargar la lista del abonado (M3U, M3U plus, EPG) desde su ficha y desde el menú de la fila;
   - revisar qué vistas se juntan en una sola y cuáles quedan separadas;
   - ideas: límite de conexiones por abonado visible, bloqueo por IP/país/user-agent, usuarios de prueba que caducan solos, revendedores con crédito (si se pide), lista de canales caídos, reinicio de sesiones.
3. Paridad de los ajustes de la app Android en la TV web (Mi cuenta a pantalla completa, ajustes como listas, prueba de red, guía vertical).
4. Pestañas (FormSteps) también en DeviceForm, MessageForm, BouquetForm y PresetForm.
