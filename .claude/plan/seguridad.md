# Seguridad de Nodo

Auditoría del 2026-12-25: agente, TV, revendedores, radio, cabina, landing, servicio de licencias, apps e instalación.
Aquí va lo que rige desde entonces y lo que queda por decidir.

## Reglas para el código nuevo

- **La dirección de quien llama** se toma del último salto de `X-Forwarded-For`, y solo si el proxy es de confianza
  (`clientAddr` en `modules/iptv`, `clientIP` en los demás). Los saltos anteriores los escribe el cliente.
- **Un límite de intentos** cuenta por `auth.NetKey` (un /64 en IPv6), nunca se borra con un acierto de otra cuenta y su
  mapa tiene tope sin soltar a quien está esperando.
- **Un secreto no sale** en una lectura de quien no administra: `api/redact.go` para el núcleo, `getConfig` para IPTV.
- **Lo que entrega el servidor entero** (exportar con secretos, importar, cambiar a otro administrador, su 2FA) pide la
  contraseña otra vez: `confirm.go`. La ficha de API no pasa por ahí, así que los respaldos automáticos siguen igual.
- **Un comando del sistema** solo lo pone un administrador. El operador puede poner el único que arma el panel
  (`api/pathguard.go`); una prueba compara los dos.
- **Una emisión abierta se corta** cuando se retira el acceso: todo lo que dure más de unos segundos se registra
  (`screens.go`, `listeners` en `cuts.go`).
- **Un almacén que llena el público** (pedidos, solicitudes, TVs por activar) tiene tope y no borra lo que alguien espera.
- **Lo que alguien conecta es suyo** (cuentas y destinos de Retransmisión): se comprueba el dueño en cada ruta, no el rol.
  Se presta el destino, nunca la cuenta. Quitar el préstamo o el usuario corta lo que esté al aire (`restream/people.go`).
  Un archivo de configuración no lleva los secretos de otras personas (`ExportFor`).
- **Las páginas** llevan política de contenido (`web.Policy`): solo corren los archivos propios.
- **Las compilaciones** usan el último parche de Go y pasan `govulncheck` con ese mismo Go.

## Propuestas, por orden

1. **Firmar las versiones** con una clave Ed25519 que no esté en GitHub. El agente, el instalador y la cabina la
   comprueban antes de instalar. Hoy la suma SHA-256 viene del mismo sitio que el archivo.
2. **HTTPS para los abonados**: certificado automático en el puerto de abonados y preferencia por https en Nodo Play.
3. **MediaMTX y FFmpeg con un usuario sin privilegios**. Hoy heredan los del agente.
4. **Firma v2 con Argos** que cubra método, ruta y consulta. Pide un cambio del lado de Argos.
5. **Proteger `main` y las etiquetas `v*`** en GitHub y fijar por SHA las acciones que faltan.
6. **Cifrar las contraseñas guardadas** en la app del panel con el almacén de claves de Android.
7. **Avisos de seguridad** por los canales que ya hay: entrada desde una dirección nueva, muchos intentos fallidos,
   administrador nuevo, exportación con secretos.
