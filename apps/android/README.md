# Nodo TV para Android

App nativa de Nodo para **teléfonos, tabletas, Android TV, Google TV, cajas Android (STB) y Fire TV**: un solo APK, desde
Android 5 (API 21). Kotlin, Jetpack Compose y Media3 (ExoPlayer). Habla la **Lineup API** de Nodo
(`agent/modules/iptv/device_openapi.yaml`) en el puerto de abonados; no usa M3U, Xtream ni URLs de terceros.

A diferencia de los lanzadores de LG y Samsung (`tv-apps/`), que abren la Nodo TV web del servidor, esta app reproduce
con su propio reproductor y por eso puede usar **multicast**: es la app de los STB del FTTH.

## Cómo funciona

1. **Servidor.** La primera vez pide la dirección (`10.0.0.1:8080`), salvo que venga grabada de fábrica (`NODO_SERVER`).
2. **Firma.** Pide `GET /nodo/v1/sitio` y verifica la firma Ed25519 con las claves públicas del operador que lleva dentro
   (`NODO_SITE_KEYS`). Si no valida, muestra "Este servidor no es de su proveedor" y no sigue. Una versión de prueba sin
   claves se conecta a cualquier Nodo y lo dice en "Mi cuenta" y en el menú técnico.
3. **Registro.** Se registra con la MAC real cuando el sistema la deja leer (cajas con Android 9 o anterior); si no, con
   un id de instalación. Antes prueba el multicast (el grupo de prueba del sitio), si está en una red de multicast.
4. **Habilitación.** Muestra el código del equipo y espera. Lo habilitan el panel (**IPTV → Equipos por habilitar**),
   el abonado desde el teléfono, o el técnico escribiendo en la TV el usuario y la contraseña del abonado (la
   contraseña no se guarda; tras 5 intentos Nodo bloquea 5 minutos).
5. **Canales.** Abre en el último canal, o en el canal de arranque que fije el operador. Reproduce con la entrega que
   decide el operador y cae sola a la de respaldo si no hay imagen a tiempo: **1,5 s en multicast**, 8 s en HTTP-TS,
   12 s en HLS. El multicast solo se intenta dentro de las redes del canal y con permiso (`multicastPermit`), que la
   app renueva mientras ve y suelta al cambiar a HTTP o salir. Si todas fallan, reintenta sola (3, 6, 12… hasta 30 s).
6. **Cuenta.** Cada 30 s consulta su estado: un cambio de configuración, un corte, un pago registrado o un equipo
   revocado se aplican solos. En corte muestra la pantalla de pago (saldo, cuentas, QR, referencia), con "Ya pagué:
   comprobar" y, si el operador eligió uno, **"Ver <canal del operador>"** con el aviso "Servicio en pausa".
7. **Informe.** Cada 10 minutos manda al panel cuántas veces abrió canales, cuánto tardó, las pausas y las reaperturas.

En **Wi-Fi o enlace inalámbrico** (`link: inalambrico`) guarda un colchón mayor; en multicast por Wi-Fi toma un
`MulticastLock`.

## Control remoto (igual que Nodo TV web)

| Tecla | Hace |
| --- | --- |
| Arriba / Abajo, Canal + / − | Canal siguiente / anterior |
| Números | Marca el canal |
| OK, Derecha, Izquierda, Guía | Lista de canales (‹ › cambian de categoría) |
| Atrás | Vuelve al canal anterior (en el teléfono, dos veces para salir) |
| Menú, Azul, Ajustes | Opciones: audio, subtítulos, formato de pantalla, Mi cuenta |
| Verde / Pista de audio | Siguiente idioma de audio |
| Rojo / Subtítulos | Subtítulos sí o no |

En el teléfono: tocar muestra el banner y los botones **Canales** y **Opciones**; deslizar hacia arriba o abajo cambia de
canal.

## Menú técnico

- En la TV: con la lista abierta, **▼ ▼ ▼ ▼ ▼ OK**. En el teléfono: **7 toques** en la versión, en "Mi cuenta".
- Pide el PIN de la compilación (`NODO_TECH_PIN`); sin PIN, abre directo.
- Muestra servidor, firma, equipo, entrega en uso y configurada, red, contadores y versión.
- **Cambiar servidor** y **Pantalla de inicio: Nodo** (modo operador): Nodo pasa a ser el inicio de la caja y la caja
  abre directo en TV. Con el modo `stb` del operador la app también abre sola al encender.

## Compilar

`bash apps/android/build.sh` en Linux o WSL. Necesita JDK 17, el SDK de Android (plataforma 35) y Gradle; por defecto
los toma de `~/nodo-build` (se instalan sin root), y si no hay Gradle usa el *wrapper*. Deja los APK en
`apps/android/dist/` y corre las pruebas unitarias.

| Variable | Para qué |
| --- | --- |
| `NODO_SITE_KEYS` | Claves públicas del sitio (base64, separadas por coma): panel → IPTV → Ajustes → App de Nodo. **Obligatoria en release.** Varias permiten rotar la clave. |
| `NODO_SERVER` | Servidor grabado de fábrica en las cajas del operador. Vacío: la app lo pregunta. |
| `NODO_TECH_PIN` | PIN del menú técnico. |
| `NODO_KEYSTORE`, `NODO_KEYSTORE_PASS`, `NODO_KEY_ALIAS`, `NODO_KEY_PASS` | Clave de firma del APK de release. Va **fuera del repo** y con copia de seguridad: un APK firmado con otra clave no actualiza al anterior. |

```bash
NODO_SITE_KEYS=... NODO_KEYSTORE=~/claves/nodo.jks NODO_KEYSTORE_PASS=... NODO_KEY_ALIAS=nodo NODO_KEY_PASS=... \
  bash apps/android/build.sh assembleRelease
```

La versión de prueba (`assembleDebug`) se instala junto a la de release (`com.nodo.tv.debug`).

## Instalar

- **Caja Android / Android TV:** activar Opciones de desarrollador → Depuración USB o por red, y `adb connect <ip>`,
  `adb install -r app-release.apk`. O copiar el APK en una memoria USB y abrirlo con un gestor de archivos.
- **Fire TV:** Ajustes → Mi Fire TV → Opciones para desarrolladores → Apps de origen desconocido, y `adb install`.
- **Teléfonos:** el APK firmado desde el portal del operador, o Google Play privado gestionado.

## Pendiente

- Guía completa (hoy: ahora y después en el banner y la lista), favoritos y modo niños.
- Prueba de red con su pantalla, como la de Nodo TV web.
- Actualización propia del APK desde el nodo y modo *device owner* para las cajas del operador.
- Probar en cajas reales: decodificación por hardware, *tunneled playback* y multicast por Ethernet.

## Licencias

AndroidX, Jetpack Compose y Media3: Apache 2.0. ZXing (QR): Apache 2.0. Bouncy Castle (Ed25519): MIT. Sin código GPL.
