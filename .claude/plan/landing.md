# Sitio web del servicio Nodo (módulo `landing`)

La página pública del servicio Nodo (edición «Servicio», `agent/cmd/nodo-service`): presenta Nodo, sus precios y
recibe solicitudes y pedidos con pago. Se edita desde el mismo panel del servicio (páginas «Sitio web»). No explica
cómo instalar servidores: Nodo es de operación propia y se vende como servicio.

## Piezas

| Pieza | Dónde |
|---|---|
| Servidor (Go) | `agent/modules/landing` (registrado en `agent/cmd/nodo-service`), datos en `<data>/landing.json`, `landing-media/`, `landing-receipts/`, `landing-downloads/` |
| Landing (React + Tailwind + Remotion Player) | `apps/landing`, compilada con `vite.landing.config.ts` a `agent/modules/landing/dist` (embebida, como el panel) |
| Panel «Sitio web» | `src/pages/LandingPage.tsx` + `src/pages/landing/*`, textos en `src/i18n/es/landing.ts` |
| Tipos compartidos | `src/core/landing/types.ts` (mismo JSON que Go) |
| Contenido y planes de fábrica | `agent/modules/landing/defaults.json` (Go lo embebe; la landing lo usa en `vite dev`) |

## Rutas en la raíz del servicio

- `GET /{$}` sirve la landing (si está apagada, redirige a `/panel`).
- `GET /panel` abre el panel de siempre (el comodín `/` del core sirve su `index.html`; sus recursos son relativos y
  caen en `/assets/...`). `GET /panel/{$}` redirige a `/panel`. Un enlace viejo `/#/...` lo pasa la landing a `/panel#/...`.
- `GET /sitio/...` archivos de la landing (Vite `base: "/sitio/"`); `GET /sitio/media/{name}` imágenes subidas.
- `GET /sitio/descargas/{name}`: un instalador por su nombre de archivo, o la última versión de una descarga por su `id`
  (enlace fijo, redirige al archivo). Las descargas ocultas no se sirven.

## API pública (sin sesión, con límite por dirección)

- `GET /api/sitio/site` → `PublicSite`.
- `POST /api/sitio/leads` `{name, company, email, phone, interest, message, website}` → 201 `{id}`. `website` es un
  campo trampa: si viene lleno se contesta 201 y no se guarda.
- `POST /api/sitio/orders` `{plan, yearly, method, name, company, email, phone, message, website}` → 201 `OrderView`
  con `token`. El total lo calcula el servidor (`orderTotal`). Un plan a cotizar (precio 0) o un método apagado → 400.
- `GET /api/sitio/orders/{id}?t=<token>` → `OrderView`.
- `PUT /api/sitio/orders/{id}/receipt?t=<token>` cuerpo crudo (`image/jpeg|png|webp`, `application/pdf`, ≤ 5 MB) →
  `OrderView`; el pedido pasa a `review`. Solo en `pending` o `review`.

Límites: 10 envíos por minuto y dirección (leads + pedidos + comprobantes), 120 lecturas por minuto. Detrás de un
proxy en la misma máquina o en la red privada se toma el último `X-Forwarded-For`, el que escribe el proxy. Textos recortados (nombre 120, mensaje 2000…).

## API del panel (`/api/v1/landing`, solo administrador)

- `GET|PUT /content` (`LandingContent`), `GET|PUT /plans` (`Plan[]`, lista entera), `GET|PUT /settings`
  (`LandingSettings`, el token de Telegram nunca vuelve), `POST /settings/test` (manda un aviso de prueba).
- `GET /leads`, `PUT /leads/{id}` `{status, note}`, `DELETE /leads/{id}`.
- `GET /orders`, `PUT /orders/{id}` `{status, note}`, `DELETE /orders/{id}`, `GET /orders/{id}/receipt`.
- `GET /media`, `POST /media` (cuerpo crudo, imagen ≤ 2 MB, `?name=` sugerido) → `MediaFile`, `DELETE /media/{name}`.
- `GET/PUT /downloads` → `Download[]` (textos y orden; `releases` se ignora al guardar y quitar una entrada borra sus archivos).
- `POST /downloads/{id}/files?version=&name=` (cuerpo crudo ≤ 400 MB; APK, EXE, MSI, IPK, WGT, ZIP, DMG o DEB, se comprueba el
  contenido) → `Download` con la versión nueva primero; la misma versión reemplaza su archivo.
  `DELETE /downloads/{id}/files/{version}` → `Download`.
- `GET /summary` → `LandingSummary` (insignias del menú).
- `POST /reset` `{part: "content"|"plans"}` vuelve a los de fábrica.

Cada cambio queda en el historial (acciones `landing.*` con su texto en español en `audit.actions`).

## Avisos

Solicitud nueva, pedido nuevo y comprobante recibido: Telegram (`sendMessage` con token y chat) y/o webhook (POST
JSON `{event, lead|order}`), en segundo plano y sin bloquear al visitante.

## Pagos

Sin pasarela propia: transferencia o depósito con comprobante, enlace de pago del proveedor del operador (por plan o
general) con la referencia del pedido, o «te contactamos». El operador marca el pedido como pagado o rechazado.
Siguiente paso posible: crear la licencia del cliente al marcarlo pagado (módulo `service`).

## Remotion

La landing usa `@remotion/player` para las animaciones (composiciones en `apps/landing/src/motion`). Licencia de
Remotion: gratis para personas, empresas de hasta 3 empleados y sin fines de lucro; con más empleados hace falta la
licencia de empresa de remotion.pro.
