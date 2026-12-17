# Contrato: Argos ↔ Nodo (plataforma IPTV)

Versión **0.4.0-propuesta** (17 dic 2026; 0.3.0 aceptada por Nodo; 0.4.0 deja los hoteles fuera de la integración) · Lado Argos: líder (contrato), A1 (servicios y credenciales), A6 (conector y webhooks), A3 (estado de cuenta), A4 (pantallas) · Lado Nodo: sesión de Nodo.

No confundir con `nodo-portal.md`, que trata del servidor remoto del portal del cliente de Argos.

Nodo es la plataforma IPTV del operador: headend, apps de TV y portal de operación. Este contrato se espeja palabra por palabra en el repositorio de Nodo y se cambia con PRs enlazadas en los dos lados.

## 0. Decisiones del PM (17 dic 2026)

1. **Argos controla lo que factura.** Para un abonado que factura Argos, Argos es el dueño de:
   - los datos del abonado;
   - el paquete;
   - el estado comercial;
   - **las credenciales de TV**: Argos las genera y las restablece, porque es quien cobra.
2. **Nodo también puede tener abonados propios** que no existen en Argos, por ejemplo los que factura Nodo o las cortesías. Argos los ignora: no los concilia, no los factura y no los corta.
3. **Los planes de IPTV se arman en Argos y se sincronizan con Nodo** (§5): los dos sistemas tienen la misma información del plan.
4. **El técnico puede crear el usuario y la contraseña de TV desde Iris y asignar el plan**, igual que en la instalación de internet (§7). Si Iris no los manda, Argos los genera.
5. **Enviar las credenciales al cliente es opcional y lo decide el operador.** Iris puede enviarlas (§7).
6. **Hoteles (0.4.0): fuera de la integración.** Cada hotel tiene su propia instancia de Nodo, operada por el equipo de Nodo, sin conector de Argos y con abonados solo de Nodo (§0.2). En Argos el hotel se factura como cliente corporativo, sin IPTV ligado: no hay `servicio_id` de IPTV ni sincronización. Si hay que suspender la TV de un hotel, lo hace el equipo de Nodo en su instancia.

## 1. Quién es dueño de qué

| Dato | Abonado ligado a Argos | Abonado solo de Nodo |
| --- | --- | --- |
| Nombre, contacto, dirección y empresa | Argos | Nodo |
| Plan de IPTV (nombre, pantallas y grupos de canales) | Argos (se sincroniza a Nodo, §5) | Nodo |
| Catálogo de canales y grupos de canales | Nodo | Nodo |
| Estado comercial (activo, aviso de mora, corte, baja) | Argos | Nodo |
| Usuario y contraseña de TV | Argos (genera y restablece) | Nodo |
| Facturas, pagos y saldo | Argos | Nodo (fuera de este contrato) |
| Equipos (MAC, modo, entrega) y datos técnicos | Nodo | Nodo |
| Primer ingreso y última conexión | Nodo | Nodo |

- Si un lado necesita cambiar un dato del otro, se lo pide al dueño por su API y aplica lo que el dueño confirme.
- Nodo nunca cambia por su cuenta el estado comercial de un abonado ligado.

## 2. Llave

- La llave de un abonado ligado es **`servicio_id` de Argos**, no el cliente: un cliente puede tener varios servicios, y el estado y el paquete son de cada servicio.
- Cada llamada lleva además `cliente_id` y `empresa_id`. Argos es multiempresa: un NIT por empresa.
- En Nodo, `argos_servicio_id` es nulo en los abonados solo de Nodo.
- Ligar un abonado de Nodo que ya existe a un servicio de Argos se hace con `POST /iptv/vincular` (§4.2). Desde ese momento manda Argos.

## 3. Conexión y seguridad

- **Sentido Argos → Nodo:** token de sistema `Authorization: Bearer`, TLS y lista de IPs.
- **Sentido Nodo → Argos:** token de un usuario de integración de Argos, recortado a los permisos de §4.2. Pasa por el mismo control de permisos y la misma auditoría que una persona. La empresa va en `X-Empresa-Id`.
- **Llamadas y avisos** en los dos sentidos, con el mismo esquema que Iris y Horus:
  - cabeceras `X-Webhook-Id`, `X-Webhook-Timestamp` y `X-Webhook-Signature: v1=<hex HMAC-SHA256 de "timestamp.cuerpo">`;
  - el secreto lo genera el receptor;
  - se rechaza un timestamp con más de 5 min de diferencia;
  - reintentos a 1 min, 5 min, 30 min, 2 h y 12 h.
- Todo lo que cambia algo lleva `Idempotency-Key`. Repetir una llamada nunca duplica nada.
- Errores en RFC 9457 (`application/problem+json`) en los dos lados.
- **Credenciales:**
  - la contraseña de TV viaja **solo** en el sentido Argos → Nodo (§4.1);
  - nunca va en avisos, nunca va hacia Iris y nunca entra en la bitácora: la auditoría muestra `***`;
  - Argos la guarda cifrada, igual que la contraseña PPPoE.

## 4. Operaciones

### 4.1 Argos llama a Nodo

| Operación | Cuándo | Cuerpo mínimo |
| --- | --- | --- |
| `PUT /integracion/abonados/{servicio_id}` | Alta, o cambio de datos o paquete de un servicio `iptv` o `mixto` con IPTV | `servicio_id`, `cliente_id`, `empresa_id`, nombre, contacto, zona, `plan_id` (el paquete en Nodo es el plan de Argos, §5), `estado` (§6), `version`, y `credenciales {usuario, contrasena}` solo en el alta y al restablecer |
| `POST /integracion/abonados/{servicio_id}/estado` | Cada cambio de estado o de la marca de mora | `estado`, `aviso_mora` (bool), `version` |
| `POST /integracion/abonados/{servicio_id}/credenciales` | Restablecer la contraseña (botón en Argos, o a pedido de Nodo §4.2) | `usuario`, `contrasena`, `version` |
| `DELETE /integracion/abonados/{servicio_id}` | Servicio eliminado sin historial en Argos | — |
| `PUT /integracion/paquetes/{plan_id}` | Al crear o cambiar un plan `iptv` o `mixto` con IPTV (§5) | `plan_id`, `empresa_id` (o null = compartido), nombre, `pantallas`, `equipos_max` (o null), `grupos[]` (ids de Nodo), `activo`, `version` (por plan) |
| `GET /integracion/grupos-canales` | Al armar el plan en Argos | — |
| `GET /integracion/abonados/{servicio_id}` | Conciliación, y para leer equipos y primer ingreso | — |

**`version`**
- Es un número de Argos que solo sube, por servicio.
- Nodo descarta una llamada con `version` menor o igual a la última que aplicó y responde `200` sin cambiar nada.
- Así un corte que llega después de una reconexión nunca corta a un cliente que ya pagó.

**Si Nodo no responde**
- Argos reintenta con la cola de arriba.
- Nodo conserva el último estado: nunca corta por falta de comunicación.

### 4.2 Nodo llama a Argos

| Operación | Permiso en Argos | Para qué |
| --- | --- | --- |
| `GET /iptv/abonados?empresa=&cursor=&limit=&actualizado_desde=` | `iptv.ver` | Conciliación: servicios con IPTV con su estado, `aviso_mora`, paquete y `version` |
| `GET /iptv/abonados/{servicio_id}/estado-cuenta` | `iptv.ver` | Pantalla de pago de la TV: saldo, facturas vencidas (número, total, vencimiento), referencia de pago y `enlace_pago` (o null si la empresa no tiene pasarela). Nodo la llama solo al mostrar el recordatorio o la pantalla de pago y la guarda unos minutos. Si Argos no responde, la TV muestra el último dato y el teléfono de soporte. Límite: 1200 por minuto por token y 30 por minuto por servicio; si se pasa, `429` con `Retry-After` |
| `POST /iptv/abonados/{servicio_id}/equipos` | `iptv.reportar` | Decodificador o app habilitado, configurado o revocado: `equipo_id` (el id de Nodo, siempre), `mac` (o null: en teléfonos no hay MAC legible), `serie` (o null), `modo` (`stb` \| `app`), `tipo` (opcional: `android_tv`, `fire_tv`, `webos`, `tizen`, `roku`, `ios`, `android_movil`, `otro`), `accion` (`habilitado` \| `configurado` \| `revocado`), `ocurrido_en`. Argos usa `equipo_id` como llave del equipo (0.3.0) |
| `POST /iptv/abonados/{servicio_id}/primer-ingreso` | `iptv.reportar` | Fecha del primer ingreso, una sola vez (idempotente) |
| `POST /iptv/abonados/{servicio_id}/restablecer-credenciales` | `iptv.solicitar` | Pedir a Argos una contraseña nueva. Argos la genera y la manda por §4.1 |
| `POST /iptv/vincular` | `iptv.solicitar` | Ligar un abonado propio de Nodo a un `servicio_id`: Argos responde con sus datos y desde ahí manda Argos |

Nodo no tiene ruta para dar de alta en Argos ni para cambiar el estado o el paquete.
Un alta hecha en el portal de Nodo queda como abonado solo de Nodo (§0.2), hasta que alguien la vincule.

### 4.3 Avisos de Argos que le sirven a Nodo

Argos ya emite estos eventos y los puede mandar como webhook a Nodo:

- `servicio.creado`, `servicio.estado_cambiado`, `servicio.config_cambiada` (`plan`, `credenciales`) y `servicio.eliminado`;
- `pago.registrado` y `factura.vencida`.

Solo traen ids y nombres de campos. Las llamadas de §4.1 ya llevan el estado completo, así que los avisos son opcionales para Nodo.

## 5. Planes de IPTV (decisión del PM, 17 dic)

- El plan de IPTV se arma en Argos, como cualquier plan:
  - nombre, precio, empresa;
  - `pantallas`: reproducciones a la vez. Un canal de más se rechaza con un mensaje en la TV;
  - `equipos_max` (opcional, 0.3.0): equipos habilitados a la vez (decodificadores y apps). Si viene null, Nodo usa `pantallas + 2`, configurable en Nodo;
  - `grupos[]`: los grupos de canales, elegidos del catálogo de Nodo (`GET /integracion/grupos-canales`).
- Argos lo sincroniza a Nodo con `PUT /integracion/paquetes/{plan_id}` cada vez que se crea o cambia. En Nodo, el paquete se identifica por `argos_plan_id`.
- Los paquetes propios de Nodo (para sus abonados propios, §0.2) siguen siendo de Nodo y Argos no los ve.
- Un plan con IPTV que todavía no se sincronizó no se puede asignar a un servicio: Argos responde `422 iptv_plan_sin_sincronizar`, y la pantalla del plan muestra el estado de la sincronización con «Reintentar».
- Si Nodo cambia o borra un grupo de canales que usa un plan, Nodo responde `409 grupo_en_uso` o avisa a Argos para que el plan se corrija. Nunca deja un plan a medias.

## 6. Estados

El estado lo decide solo `evaluarEstadoServicio` de Argos, con los días de gracia de la plantilla del servicio y las promesas de pago. Nodo no calcula mora.

| Argos | `estado` hacia Nodo | En la TV |
| --- | --- | --- |
| `pendiente_instalacion` | `pendiente` | Sin canales, con mensaje de instalación |
| `activo` sin facturas vencidas | `activo` | Canales |
| `activo` con alguna factura vencida (`aviso_mora: true`) | `activo` | Canales y recordatorio de pago |
| `activo` con `promesa_activa` | `activo` | Canales |
| `suspendido` | `corte` | Pantalla de pago (§4.2 `estado-cuenta`) |
| `retirado` | `baja` | Sin acceso |

En IPTV no existe `limitado`: el servicio pasa de `activo` a `suspendido` (`tipos-servicio.md`).


## 7. Con Iris (activación de la instalación)

- Iris nunca habla con Nodo.
- El alta en Nodo es un paso más de `activar-instalacion` / `aprovisionar` (contrato de Iris §12.2, versión 0.17.0):
  - con causas nuevas `nodo_no_disponible` y `nodo_rechazo`;
  - con un bloque `iptv` en `instalacion.aprovisionada`, que lleva usuario, estado y equipos, **nunca** la contraseña;
  - con el decodificador en `equipos[]`.
- Iris puede reintentar **solo** el paso de Nodo, sin repetir la ONU ni el comodato ya hechos (`equipos[].aprovisionado`, clave de idempotencia por paso).
- **Credenciales desde campo (decisión del PM, 17 dic):**
  - igual que en la instalación de internet, el técnico puede escribir en Iris el usuario y la contraseña de TV y elegir o confirmar el plan de IPTV;
  - Iris los manda en el pedido de activación (`iptv.usuario`, `iptv.contrasena`, opcionales);
  - si no vienen, Argos los genera;
  - en los dos casos Argos los guarda (contraseña cifrada) y se los manda a Nodo (§4.1).
- **Formato** (propuesta; Nodo debe confirmarlo; Argos, Iris y Nodo validan igual):
  - usuario: 4 a 32 caracteres de `[a-z0-9._-]`, **único por Nodo** (0.3.0): el inicio de sesión de la TV y de Xtream no lleva empresa. Argos lo revisa entre todas las empresas cuyo conector apunta al mismo Nodo (misma URL), y Nodo también responde `422 iptv_usuario_ocupado`. Argos trata ese error igual que el suyo. Una empresa con su propio Nodo tiene su propio espacio de usuarios;
  - contraseña: 8 a 64 caracteres ASCII imprimibles sin espacios.
  Si no cumple: `422`, con `errors[]` en el campo `iptv.usuario` o `iptv.contrasena`. Un usuario ya tomado responde `422 iptv_usuario_ocupado`.
- **Reintento con la misma `Idempotency-Key` pero otras credenciales:** `409 clave_reutilizada`, como en el contrato de Iris §3.1. Para cambiar la contraseña se hace un pedido nuevo con clave nueva.
- **La contraseña viaja solo en el pedido de Iris a Argos.** Nunca de regreso, nunca en webhooks ni eventos, y en la auditoría queda como `***`. `instalacion.aprovisionada` lleva el usuario, nunca la contraseña.
- **Envío al cliente: opcional, lo decide el operador** por empresa, con el ajuste `iptv.entrega_credenciales`:
  - `ninguno`: el técnico las entrega en persona;
  - `iris`: Iris las envía por su mensajería. Solo es posible cuando el técnico las escribió en Iris, porque Iris nunca recibe una contraseña generada por Argos;
  - `argos`: notify de Argos las envía por WhatsApp o correo.
- Quien tenga `iptv.ver_credenciales` puede ver la contraseña en la ficha del servicio de Argos, y esa consulta queda auditada.

## 8. Conciliación

- Cada noche, y con el botón «Conciliar ahora» en Argos:
  - Argos recorre sus servicios con IPTV;
  - compara con `GET /integracion/abonados/{servicio_id}` de Nodo;
  - reenvía el estado completo donde haya diferencia.
- Nodo puede hacer lo mismo con `GET /iptv/abonados?actualizado_desde=`.
- Los abonados solo de Nodo no entran.

## 9. Pedidos

### A Argos
| # | Pedido | Dueño |
| --- | --- | --- |
| N-A1 | Conector Nodo por empresa (URL, token, secreto) y cliente HTTP con cola, reintentos y `version` por servicio | A6 |
| N-A2 | Credenciales de TV: generar, guardar cifrada, restablecer, `iptv.ver_credenciales`; `servicio.config_cambiada` con `credenciales` | A1 |
| N-A3 | Plan de IPTV con `pantallas` y `grupos[]`, sincronizado a Nodo; `422 iptv_plan_sin_sincronizar` | A1 |
| N-A4 | Rutas `/iptv/*` de §4.2, permisos `iptv.*` y usuario de integración | A1 (equipos y vincular), A3 (estado de cuenta) |
| N-A5 | Rol de equipo `decodificador` (equipos del cliente e inventario), con `equipo_id` de Nodo | A1 |
| N-A6 | Paso Nodo en el aprovisionamiento (§7), con credenciales opcionales desde Iris y el ajuste `iptv.entrega_credenciales` | A1 (y A6 para el envío por notify) |
| N-A7 | Pantallas: conector, tabla de paquetes, bloque IPTV en la ficha del servicio, conciliación | A4 |

### A Nodo
| # | Pedido |
| --- | --- |
| N-N1 | API de §4.1 con `version`, firma e idempotencia; paquetes por `argos_plan_id` y catálogo de grupos de canales; OpenAPI publicado |
| N-N2 | Abonados solo de Nodo con `argos_servicio_id` nulo, y vinculación |
| N-N3 | Llamadas de §4.2 cuando cambian equipos o hay primer ingreso |
| N-N4 | Pantallas de la TV de §6 (recordatorio y pantalla de pago con `estado-cuenta`) |
| N-N5 | Entorno de prueba y credenciales por canal seguro |

## 10. Preguntas

### Resueltas

- P3 (hoteles): los hoteles no entran en la integración: cada hotel tiene su propia instancia de Nodo, operada por el equipo de Nodo, con abonados solo de Nodo. En Argos el hotel se factura como cliente corporativo sin IPTV ligado. Decisión del PM, 17 dic.

- P1 (pantallas): van en el plan de IPTV de Argos y se sincronizan a Nodo (§5). Decisión del PM, 17 dic.
- P2 (envío de la contraseña): opcional, lo decide el operador, y puede hacerlo Iris (§7). Decisión del PM, 17 dic.
