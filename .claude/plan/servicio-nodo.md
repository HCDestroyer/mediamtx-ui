# Servicio de Nodo: licencias, catálogo y autorización del relay (contrato v1)

Servicio central del operador que decide qué Nodo puede pasar qué servidores externos por su relay
(modo «Otro servidor» de Nodo TV web). Es el punto de cobro: sin licencia activa no hay relay.

**Nadie escribe ni ve direcciones.** El servicio da un **catálogo** por licencia: empresas o servidores con su
nombre, su logo y su dirección. El panel elige de ese catálogo por nombre (buscador) y las TV ven solo nombre y logo.
La dirección queda dentro de Nodo: la TV pide `/tv/xc/…?s=<id>`, las listas HLS salen con enlaces cifrados
(AES-GCM con una clave del proceso) y Nodo quita de las respuestas de la API la dirección y los puertos
(`server_info`), las fuentes directas, y pasa los logos de los canales también por él.

## El servicio es una edición de Nodo

El servicio no es otro programa: es **Nodo en una edición propia, «Servicio»**, que solo administra la lista y las
licencias (mismo binario, mismo panel, mismos usuarios, roles y registro; sin IPTV, señales ni MediaMTX). Se
instala en el servidor del dominio del servicio y es el único que tiene la clave privada.

Qué tiene su panel:

1. **Catálogo.** Empresas o servidores: nombre, logo (se sube al panel), dirección (`http(s)://host[:puerto]`),
   activo o vetado. El id es corto y estable (`[A-Za-z0-9_-]{1,40}`).
2. **Clientes y licencias.** Cliente, licencia (se genera y se muestra una vez), plan: qué servidores del catálogo
   ve, cuántos puede usar a la vez, cuántos Nodo distintos, vencimiento, suspendida o no.
3. **Nodo vistos.** Por licencia: id del Nodo, versión, última revisión, servidores autorizados y hasta cuándo.
4. **Uso.** Bytes y sesiones por licencia, Nodo y servidor, por día: la base para cobrar (Argos puede leerlo).
5. **Clave del servicio.** Se genera en el primer arranque; el panel muestra la pública en base64 para la variable
   `NODO_SERVICE_KEY`. La privada no sale del equipo.
6. **API** (`/api/v1/relay/…`, abajo) con límite de pedidos por licencia y registro de cada respuesta.

### Estado (2026-12-18)

Hecho: `agent/modules/nodosvc` y `agent/cmd/nodo-service` (edición `service`). Servidor del contrato completo
(catálogo, autorizar, revisión con uso, logos públicos), clave propia en `<data>/service-key`, licencias guardadas
solo como hash (la clave se muestra una vez; se puede rotar), límites de servidores y de Nodo, servidores vetados,
uso por día (400 días). API del panel en `/api/v1/service/…` (solo administradores): ajustes y clave pública,
catálogo y logos, licencias, Nodo vistos (liberar el lugar de uno), uso. Pruebas propias y una de punta a punta con
el cliente real de Nodo.

Panel (hecho): en esa edición el menú muestra Inicio (resumen y lo que hay que revisar), Catálogo, Licencias,
Equipos Nodo, Uso (con CSV) y Ajustes → Servicio; esconde señales, reproducción, conexiones y MediaMTX.

Límites (hecho): 30 pedidos por minuto por licencia, y una dirección que prueba 10 licencias desconocidas en un
minuto espera hasta que termine (`429` con `Retry-After`; detrás de un proxy en el mismo equipo o en la red privada
cuenta el último `X-Forwarded-For`, el que escribe el proxy: los anteriores los pone el cliente). El uso se agrupa por
día en la hora local del equipo del servicio.

No va en las versiones públicas (`EDITIONS` por defecto es `full site tv radio`). Para el equipo del servicio:
`EDITIONS=service scripts/release.sh <versión>`, y arrancar con `-mediamtx-rtsp "" -mediamtx-api ""` detrás de
HTTPS (proxy con `X-Forwarded-Proto`), o con la dirección pública en sus ajustes.

La dirección del servicio **no va en el repo** (es público). Se pone al compilar la versión:

| Variable del repositorio | Qué es | Va en el binario como |
|---|---|---|
| `NODO_SERVICE_URL` | Base del servicio, sin barra final (`https://<dominio>`) | `iptv.serviceURL` |
| `NODO_SERVICE_KEY` | Clave **pública** Ed25519 del servicio, en base64 (32 bytes) | `iptv.serviceKey` |

Las dos variables ya existen en el repositorio (2026-12-19). La clave se generó antes de instalar el servicio: el
archivo `service-key` (semilla privada) se copia a la carpeta de datos del servicio **antes de su primer arranque**;
si arranca sin él, crea otro par y las versiones de Nodo no le creen. Comprobar: Ajustes → Servicio debe mostrar la
misma clave pública que la variable.

La clave **privada** se queda solo en el servicio. Una compilación sin las dos variables no puede autorizar
servidores (el relay queda apagado para servidores nuevos).

## Qué mejora frente a «preguntar sí o no»

1. **Licencia por Nodo.** El operador escribe en el panel la licencia que da el servicio. El servicio sabe de qué
   cliente es cada Nodo y qué plan tiene (cuántos servidores, hasta cuándo).
2. **Respuestas firmadas.** El servicio firma cada respuesta con su clave Ed25519. Nodo la comprueba con la clave
   pública del binario: un DNS falso o un proxy no pueden aprobar servidores.
3. **Sin repetición.** Cada pedido lleva un `nonce` al azar y la hora. La respuesta firmada repite el `nonce`: una
   respuesta vieja copiada no sirve.
4. **Autorizaciones que vencen.** Cada servidor aprobado trae `until` (fecha de vencimiento). Nodo lo vuelve a
   preguntar todos los días y lo apaga solo al vencer. Así se cobra por suscripción, no una sola vez, y se puede
   cortar un servidor o un cliente desde el servicio.
5. **Sin internet, sigue andando hasta `until`.** Si el servicio no responde, Nodo mantiene lo ya aprobado hasta su
   vencimiento (el servicio decide el margen, por ejemplo 7 días).
6. **Uso para cobrar.** En la revisión diaria Nodo informa, por servidor, cuántos bytes pasó y cuántas sesiones
   (aperturas de canal) hubo desde la última revisión.
7. **Identificador por Nodo.** `nodo` es un id al azar de 32 caracteres hex que cada Nodo crea una vez
   (`<data>/nodo-id`). La licencia puede limitar cuántos Nodo distintos la usan.

## Pedidos

Todos por HTTPS, `Content-Type: application/json`, con `Authorization: Bearer <licencia>`.
Las respuestas exitosas llevan la cabecera `X-Nodo-Firma: <base64 de la firma Ed25519 del cuerpo exacto>`.

Campos comunes del pedido:

| Campo | Tipo | Qué es |
|---|---|---|
| `nodo` | string | id del Nodo |
| `version` | string | versión de Nodo (`v0.7.1`) |
| `nonce` | string | 32 hex al azar, nuevo en cada pedido |
| `time` | int | hora Unix del Nodo |

Campos comunes de la respuesta (dentro del cuerpo firmado):

| Campo | Tipo | Qué es |
|---|---|---|
| `nodo` | string | el mismo del pedido |
| `nonce` | string | el mismo del pedido |
| `time` | int | hora Unix del servicio |

Nodo rechaza la respuesta si la firma no verifica, si `nodo` o `nonce` no coinciden, o si `time` difiere más de 10
minutos de su propia hora.

### `POST /api/v1/relay/catalog` — la lista para elegir

Al abrir el ajuste en el panel y en cada revisión diaria. Pedido con solo los campos comunes. Respuesta `200`:

```json
{ "nodo": "9f…", "nonce": "c3…", "time": 1797650001,
  "catalog": [
    { "id": "42", "name": "TV Ejemplo", "server": "http://tv.ejemplo.com:8080",
      "logo": "https://<dominio>/logos/42.png" }
  ] }
```

Solo los servidores que el plan de esa licencia deja ver. Nodo descarta entradas sin nombre, con id inválido o
dirección que no sea http(s), copia cada logo (imagen de hasta 128 KiB) en `<data>/relay-logos/<id>` y guarda el
catálogo en `<data>/relay-catalog.json`: si el servicio no responde, el panel muestra el último.

### `POST /api/v1/relay/authorize` — antes de agregar un servidor

```json
{ "nodo": "9f…", "version": "v0.7.1", "nonce": "a1…", "time": 1797650000, "id": "42" }
```

Respuesta `200`:

```json
{ "nodo": "9f…", "nonce": "a1…", "time": 1797650003, "id": "42",
  "allowed": true, "until": 1798254803, "code": "", "message": "" }
```

Nodo solo pregunta por ids que están en el catálogo que tiene guardado; un id fuera del catálogo no se guarda.

Con `allowed: false`, `code` dice por qué y `message` es el texto para el operador, en español:

| `code` | Cuándo |
|---|---|
| `licencia_invalida` | la licencia no existe |
| `licencia_vencida` | la licencia venció o está suspendida |
| `limite_servidores` | el plan no admite más servidores |
| `limite_nodos` | la licencia ya está en el máximo de Nodo |
| `servidor_bloqueado` | ese servidor está vetado |

### `POST /api/v1/relay/check` — una vez al día (y al arrancar Nodo)

```json
{ "nodo": "9f…", "version": "v0.7.1", "nonce": "b2…", "time": 1797736400,
  "servers": [
    { "id": "42", "bytes": 52428800000, "sessions": 1830 }
  ] }
```

`bytes` y `sessions` cuentan desde la última revisión aceptada. Respuesta `200`:

```json
{ "nodo": "9f…", "nonce": "b2…", "time": 1797736402,
  "servers": [ { "id": "42", "allowed": true, "until": 1798341202, "code": "", "message": "" } ] }
```

Un servidor que no viene en la respuesta, o viene con `allowed: false`, se apaga en el relay (queda en la lista del
panel marcado como no autorizado). El uso informado se da por recibido solo con una respuesta firmada válida; si no,
Nodo lo suma a la próxima revisión.

### Errores

`401` licencia ausente o desconocida, `409` `nonce` repetido, `429` demasiados pedidos (con `Retry-After`), `5xx` el servicio falló.
Ninguno lleva firma; Nodo los trata como «sin respuesta» (mantiene lo aprobado hasta `until`).

## Apps de LG y Samsung sin Nodo (2026-12-19)

Para el abonado cuyo proveedor solo tiene Xtream: la app de la TV abre el servidor directo, sin Nodo de por medio.
Solo LG y Samsung; Android queda como está.

El abonado **escribe la dirección** de su servidor (IP o dominio, con puerto); la app pregunta al servicio si ese
servidor está habilitado y solo entonces entra. Nada lista el catálogo (2026-12-19: la lista se descartó por poco
práctica y porque mostraba los servidores a cualquiera).

- En el Catálogo cada servidor tiene **Habilitado en las apps de LG y Samsung**. Vetado gana.
- `GET /api/v1/apps/check?server=<lo escrito>&app=webos|tizen` → `{disponible: true, id, nombre, url}` o
  `{disponible: false, code: "sin_licencia", mensaje}`. Coincide el mismo host y puerto (sin importar http/https ni
  la ruta); si no escribió puerto, el único servidor habilitado de ese host. `url` es la dirección del catálogo, que
  la app usa para conectarse. Cada comprobación que encuentra un servidor suma una sesión en el uso, bajo la licencia
  `apps` y el tipo de app (`webos`, `tizen`); se guarda por tandas (30 s) y al detenerse.
- Responde con `Access-Control-Allow-Origin: *` (el origen de una app empaquetada es `null`) y tiene límite de 30
  pedidos por minuto por dirección, que también frena a quien pruebe direcciones a ciegas.
- Sin firma: va por HTTPS y la app no tiene cómo verificar Ed25519 en los TV viejos (Chrome 68).
- La app vuelve a comprobar el servidor cada vez que arranca: uno que pierde la habilitación deja de abrirse en la
  siguiente apertura y la app lo dice. Sin respuesta del servicio usa la dirección guardada.

En la app: el lanzador muestra **Otro servidor** (si el paquete trae `NODO_SERVICE_URL`) y abre la copia de Nodo TV
que lleva dentro (`tv/index.html?direct=1`): dirección, usuario y contraseña. La próxima vez entra sola. Ese modo
cambia solo al reinstalar la app.

**En la pantalla de un Nodo** el select de «Otro servidor» tiene «Este mismo servidor», los servidores autorizados
por la licencia del Nodo (por su relay) y **Otra dirección (escribirla)**, que se comprueba igual contra el servicio:
`GET /nodo/v1/servidores` trae `apps` con la dirección del servicio. La página de TV del Nodo permite conectarse a
otros servidores (`connect-src`/`media-src` http y https); los scripts siguen siendo solo los del Nodo.

## Firmas en el servicio (referencia)

```
firma = Ed25519.Sign(clavePrivada, cuerpoExactoDeLaRespuesta)
cabecera X-Nodo-Firma = base64(firma)
```

Generar el par una vez: `openssl genpkey -algorithm ed25519 -out servicio.pem` y la pública en base64 crudo de 32
bytes (`openssl pkey -in servicio.pem -pubout -outform DER | tail -c 32 | base64`).

## Licencia de varias conexiones (2026-12-26)

- `License.bonding {streams}`: señales que un Nodo puede recibir por varias conexiones a la vez; 0 es sin límite; sin el campo, la licencia no lo incluye (`sin_enlaces`).
- `POST /api/v1/bonding/check`: revisión diaria firmada, igual que la de la radio. El Nodo manda cuántas señales lo usan y recibe `allowed`, `until` y `plan`.
- El Nodo lo aplica al entrar la segunda conexión de una señal. Nunca corta una que ya usa varias.
- Al actualizar un servidor que recibe por varias conexiones hay que emitirle esta licencia.
