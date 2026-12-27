/** Reference of the address types and their `#options`, shown in the panel's help. Examples are validated by tests. */

/** How the options window edits an option. */
export type OptionControl =
  /** Written without a value (`#no_sync`): a checkbox that adds or removes it. */
  | { type: "flag" }
  /** A checkbox that writes `on`, or `off` when unticked (no `off`: unticking removes it). `defaultOn` is the state when absent. */
  | { type: "toggle"; on: string; off?: string; defaultOn?: boolean }
  | { type: "choice"; choices: string[] }
  /** A whole number in [min, max]. */
  | { type: "number"; min: number; max: number }
  /** Free text; `minLength`/`maxLength` when the agent checks its length. */
  | { type: "text"; secret?: boolean; minLength?: number; maxLength?: number };

export interface AddressOption {
  name: string;
  /** Readable name for the options window. */
  label: string;
  control: OptionControl;
  /** The agent reads it only on this side (on a type that exists on both). */
  only?: "input" | "output";
  /** The agent ignores it while one of these is written (no value: written at all). */
  unusedWith?: Array<{ name: string; value?: string }>;
  /** What it accepts, e.g. "número 20-30000". */
  values: string;
  /** Value used when the option is absent. */
  fallback?: string;
  text: string;
}

export interface AddressKind {
  id: string;
  scheme: string;
  where: "input" | "output" | "both";
  title: string;
  summary: string;
  format: string;
  options: AddressOption[];
  examples: string[];
  notes?: string[];
}

const PNR: AddressOption = {
  name: "pnr",
  label: "Programa (PNR)",
  control: { type: "number", min: 1, max: 65535 },
  only: "input",
  values: "número de programa",
  fallback: "el primero",
  text: "Si la fuente trae varios programas (un transpondedor, un multiplex), sigue solo este número de programa.",
};

export const ADDRESS_RULES: string[] = [
  "Una dirección se escribe tipo://destino#opción=valor. Solo hay un # y va antes de todas las opciones.",
  "Para poner más de una opción se separan con &, sin espacios alrededor: udp://eth0@239.1.1.1:1234#pnr=100&ttl=16.",
  "El orden de las opciones no importa. Una opción que no existe para ese tipo se ignora sin avisar, así que revisa que esté bien escrita.",
  "SRT también acepta las opciones al estilo FFmpeg, después de ?: srt://host:9000?latency=300&mode=caller. Si una opción está en los dos lados, gana la de #.",
  "Los valores no pueden llevar & ni # (cortarían la opción). En las opciones de HLS puedes escribirlos codificados: %26 para &, %23 para #, %7C para |.",
  "Los valores secretos (passphrase, cookies, headers, referer, tokens en la URL) se ocultan con *** en el estado, los eventos y los registros.",
];

export const ADDRESS_KINDS: AddressKind[] = [
  {
    id: "udp-in",
    scheme: "udp:// y rtp://",
    where: "input",
    title: "UDP / RTP (entrada)",
    summary: "Recibe un flujo MPEG-TS por UDP, unicast o multicast.",
    format: "udp://[interfaz@]ip:puerto",
    options: [
      PNR,
    ],
    examples: ["udp://enp1s0@239.255.1.1:1234", "udp://@:5000", "udp://239.255.1.1:1234#pnr=100"],
    notes: [
      "La interfaz puede ser el nombre (enp1s0) o su IP. Con multicast, Nodo se une al grupo por esa interfaz; sin ella usa la que le corresponda por ruta.",
      "udp://@:5000 escucha en todas las interfaces. Si no pones puerto, es 1234.",
    ],
  },
  {
    id: "udp-out",
    scheme: "udp:// y rtp://",
    where: "output",
    title: "UDP / RTP (salida)",
    summary: "Envía el servicio por UDP, unicast o multicast, a ritmo constante.",
    format: "udp://[interfaz@]ip:puerto",
    options: [
      { name: "ttl", label: "TTL multicast", control: { type: "number", min: 1, max: 255 }, values: "1-255", fallback: "32", text: "Saltos que puede dar un paquete multicast. Bájalo para que no salga de tu red." },
      { name: "pkt", label: "Paquetes por datagrama", control: { type: "number", min: 1, max: 7 }, values: "1-7", fallback: "7", text: "Paquetes TS por datagrama. 7 (1316 bytes) es lo normal; menos si algún equipo no admite datagramas grandes." },
      { name: "pace", label: "Envío al ritmo del flujo", control: { type: "toggle", on: "1", off: "0", defaultOn: true }, unusedWith: [{ name: "no_sync" }], values: "0 o 1", fallback: "1", text: "1 reparte los datagramas en el tiempo siguiendo el reloj (PCR) del flujo. 0 los envía en cuanto llegan, en ráfagas." },
      { name: "no_sync", label: "Sin alisado (no_sync)", control: { type: "flag" }, values: "(sin valor)", text: "Igual que pace=0. Se mantiene por compatibilidad con Astra." },
      { name: "rate", label: "Tasa de envío (kb/s)", control: { type: "number", min: 1, max: 10000000 }, values: "kb/s", text: "Fija el ritmo de envío en vez de deducirlo del PCR. Útil si el flujo no trae PCR." },
      { name: "delay", label: "Retraso de alisado (ms)", control: { type: "number", min: 50, max: 5000 }, unusedWith: [{ name: "no_sync" }, { name: "pace", value: "0" }], values: "50-5000 ms", fallback: "400", text: "Retraso que se concede para alisar el envío. Más retraso, salida más pareja." },
      { name: "dscp", label: "DSCP", control: { type: "number", min: 0, max: 63 }, values: "0-63", text: "Marca de prioridad de red (por ejemplo 46 = EF para vídeo en directo). No se combina con tos." },
      { name: "tos", label: "TOS", control: { type: "number", min: 0, max: 255 }, values: "0-255", text: "Lo mismo que dscp, pero con el byte TOS completo. Solo IPv4." },
    ],
    examples: ["udp://239.255.10.1:1234#ttl=16", "udp://enp2s0@239.255.10.1:1234#ttl=16&dscp=46", "rtp://239.255.10.2:5004#pkt=7&rate=6000"],
    notes: ["La tasa constante (relleno con paquetes nulos) no se pone aquí, sino en el servicio: Estructura → Tasa constante."],
  },
  {
    id: "srt",
    scheme: "srt://",
    where: "both",
    title: "SRT (entrada y salida)",
    summary: "SRT nativo: como llamador se conecta a un servidor; como escucha espera a que se conecten.",
    format: "srt://host:puerto  ·  srt://@:puerto (escucha)",
    options: [
      { name: "mode", label: "Modo", control: { type: "choice", choices: ["caller", "listener", "auto"] }, values: "caller, listener o auto", fallback: "auto", text: "caller se conecta a host:puerto. listener espera conexiones. auto escucha si el host está vacío, @ o 0.0.0.0, y llama en otro caso." },
      { name: "latency", label: "Latencia (ms)", control: { type: "number", min: 20, max: 30000 }, values: "20-30000 ms", fallback: "120", text: "Cuánto espera el receptor las retransmisiones. Regla práctica: unas 4 veces el RTT del enlace; más si hay pérdidas." },
      { name: "passphrase", label: "Clave de cifrado", control: { type: "text", secret: true, minLength: 10, maxLength: 79 }, values: "10-79 caracteres", text: "Activa el cifrado AES. Los dos extremos deben tener la misma. Evita & y # en ella." },
      { name: "pbkeylen", label: "Largo de la clave", control: { type: "choice", choices: ["16", "24", "32"] }, values: "16, 24 o 32", fallback: "16", text: "Largo de la clave de cifrado en bytes (AES-128, 192 o 256)." },
      { name: "streamid", label: "Stream ID", control: { type: "text", secret: true }, values: "texto", text: "Lo envía el que llama. Una escucha solo acepta a quien presente el mismo. Puede llevar credenciales: no se muestra en el panel." },
      { name: "timeout", label: "Tiempo de conexión (ms)", control: { type: "number", min: 500, max: 60000 }, values: "500-60000 ms", fallback: "3000", text: "Tiempo máximo para establecer la conexión." },
      { name: "delay", label: "Retraso de alisado (ms)", control: { type: "number", min: 50, max: 5000 }, only: "output", unusedWith: [{ name: "no_sync" }], values: "50-5000 ms", fallback: "400", text: "Solo salida: alisa el envío antes de entregarlo a SRT (evita ráfagas)." },
      { name: "no_sync", label: "Sin alisado (no_sync)", control: { type: "flag" }, only: "output", values: "(sin valor)", text: "Solo salida: desactiva ese alisado." },
      { name: "engine", label: "Usar FFmpeg", control: { type: "toggle", on: "ffmpeg" }, values: "ffmpeg", text: "Usa FFmpeg en vez del SRT nativo para esta dirección. Solo si el nativo da problemas con un equipo concreto." },
      PNR,
    ],
    examples: [
      "srt://10.0.0.1:20001#mode=caller&latency=3000",
      "srt://@:9000#mode=listener&latency=500",
      "srt://203.0.113.10:9000#latency=1000&passphrase=0123456789",
      "srt://:9100#mode=listener&latency=200&pbkeylen=32&passphrase=0123456789",
    ],
    notes: [
      "Una escucha de entrada acepta un solo emisor a la vez; una escucha de salida sirve a todos los receptores que se conecten.",
      "Los intentos rechazados (clave incorrecta, streamid distinto…) se ven en Conexiones, en 'Intentos rechazados'.",
    ],
  },
  {
    id: "srtla",
    scheme: "srtla://",
    where: "both",
    title: "SRTLA: varios enlaces a la vez",
    summary: "Una sola señal SRT repartida entre varias conexiones (Wi-Fi, datos móviles, satélite). Como entrada, aquí se juntan y se ordenan los paquetes. Como salida, este servidor la reparte entre sus redes.",
    format: "srtla://:puerto (entrada)  ·  srtla://servidor:puerto (salida)",
    options: [
      { name: "latency", label: "Latencia (ms)", control: { type: "number", min: 20, max: 30000 }, values: "20-30000 ms", fallback: "2000", text: "El tiempo que hay para ordenar los enlaces y recuperar lo perdido. Con satélite geoestacionario, 4000 o más." },
      { name: "passphrase", label: "Clave de cifrado", control: { type: "text", secret: true, minLength: 10, maxLength: 79 }, values: "10-79 caracteres", text: "Activa el cifrado AES. El emisor debe tener la misma. Evita & y # en ella." },
      { name: "streamid", label: "Stream ID", control: { type: "text", secret: true }, values: "texto", text: "Solo se acepta al emisor que presente el mismo." },
      { name: "links", label: "Redes por las que sale", control: { type: "text" }, only: "output", values: "eth0,wan2", text: "Las interfaces del servidor, separadas por comas. Sin esta opción usa todas las que tienen salida." },
      PNR,
    ],
    examples: ["srtla://10.0.0.1:5000#latency=2000", "srtla://10.0.0.1:5000#latency=4000&streamid=movil&passphrase=0123456789"],
    notes: ["Como salida necesita dos o más redes con salida propia en el servidor.", "Como entrada acepta un emisor a la vez, con hasta 16 enlaces. Lo que trae cada enlace se ve en Retransmisión → Recibir."],
  },
  {
    id: "hls",
    scheme: "http:// y https://  (.m3u8)",
    where: "input",
    title: "HLS (entrada)",
    summary: "Lee una lista .m3u8 a través de FFmpeg. Las direcciones http(s) que no son .m3u8 se leen como MPEG-TS directo.",
    format: "https://host/ruta/lista.m3u8",
    options: [
      { name: "ua", label: "User-Agent", control: { type: "text" }, values: "texto", fallback: "un navegador", text: "User-Agent que se envía. Por defecto Nodo se presenta como un navegador, porque muchas CDN rechazan el de FFmpeg. Cámbialo si tu proveedor pide otro." },
      { name: "variant", label: "Calidad (variante)", control: { type: "text" }, values: "best, worst, 720 o <=720", text: "Con una lista maestra, elige la calidad: best la de mayor ancho de banda, worst la menor, o un número para la mejor que no pase de esa altura. Si no se puede leer la lista, se usa la URL tal cual." },
      { name: "referer", label: "Referer", control: { type: "text", secret: true }, values: "URL", text: "Envía la cabecera Referer." },
      { name: "cookies", label: "Cookies", control: { type: "text", secret: true }, values: "a=b; c=d", text: "Envía la cabecera Cookie." },
      { name: "headers", label: "Cabeceras", control: { type: "text", secret: true }, values: "Nombre: valor|Nombre: valor", text: "Más cabeceras, separadas por |. No se puede poner Host, Content-Length, Transfer-Encoding ni Connection." },
      PNR,
    ],
    examples: [
      "https://cdn.example.com/canal/index.m3u8",
      "https://cdn.example.com/canal/master.m3u8#variant=720",
      "https://cdn.example.com/canal/index.m3u8#referer=https://sitio.example.com/&ua=Mozilla/5.0",
      "https://cdn.example.com/canal/index.m3u8#headers=X-Token: abc123|Origin: https://sitio.example.com",
    ],
    notes: [
      "Estas cabeceras van a la lista y a cada segmento. El valor se oculta en el panel y los registros.",
      "Un token caducado en la URL da error 4xx: hay que poner una URL nueva. Nodo no la renueva.",
      "Para canales HLS inestables, mira en el servicio el 'Búfer de continuidad'.",
    ],
  },
  {
    id: "ts-http",
    scheme: "http://",
    where: "both",
    title: "MPEG-TS por HTTP",
    summary: "Entrada: lee un flujo TS por HTTP. Salida: sirve el servicio a quien haga GET (compatible con las salidas http de Astra).",
    format: "http://host/ruta   ·   salida: http://ip:puerto/ruta",
    options: [PNR],
    examples: ["http://192.168.1.20:8000/canal1", "http://0.0.0.0:8100/canal1"],
    notes: [
      "En salida, escucha en esa ip:puerto y sirve cualquier ruta que pidas como flujo (aunque termine en .m3u8: es el flujo, no una lista). Varios servicios pueden compartir ip:puerto con rutas distintas.",
      "No tiene autenticación: usa la IP que alcanza tu servidor IPTV, no una pública.",
    ],
  },
  {
    id: "mediamtx",
    scheme: "mediamtx://",
    where: "both",
    title: "MediaMTX",
    summary: "Entrada: lee una ruta de MediaMTX (que puede traer cualquier protocolo). Salida: publica el servicio en una ruta de MediaMTX.",
    format: "mediamtx://ruta",
    options: [PNR],
    examples: ["mediamtx://canal63", "mediamtx://deportes_hd"],
    notes: ["Necesita MediaMTX instalado y en marcha (Binarios)."],
  },
  {
    id: "ffmpeg-protocols",
    scheme: "rtsp:// rtsps:// rtmp:// rtmps://",
    where: "both",
    title: "RTSP y RTMP",
    summary: "Se leen o publican a través de FFmpeg, sin opciones propias. Con rtmp://:puerto/app/clave el servidor espera a que un programa o un teléfono publique aquí.",
    format: "rtsp://usuario:clave@host:puerto/ruta   ·   rtmp://host/app/clave   ·   rtmp://:1945/live/clave (espera)",
    options: [PNR],
    examples: ["rtsp://192.168.1.50:554/stream1", "rtmp://live.example.com/app/clave"],
    notes: ["Las credenciales dentro de la URL se ocultan en el panel.", "Al esperar por RTMP la clave lleva 6 caracteres o más, y varios canales pueden usar el mismo puerto con claves distintas."],
  },
  {
    id: "dvb",
    scheme: "dvb://",
    where: "input",
    title: "Satélite (DVB)",
    summary: "El transpondedor completo de un receptor configurado en Satélite.",
    format: "dvb://id-del-receptor",
    options: [{ ...PNR, text: "Elige qué programa del transpondedor sale. Sin él, entra el transpondedor entero." }],
    examples: ["dvb://rx1#pnr=1001"],
  },
  {
    id: "file",
    scheme: "file://",
    where: "both",
    title: "Video en bucle o archivo",
    summary: "Entrada: repite un video sin parar. En el editor del canal elige «Video en bucle» y súbelo en cualquier formato: Nodo lo convierte, baja su peso y escribe la dirección. Salida: escribe el servicio en un archivo.",
    format: "file:///ruta/video.ts",
    options: [{ name: "rate", label: "Ritmo de reproducción (kb/s)", control: { type: "number", min: 100, max: 10000000 }, only: "input", values: "kb/s, mínimo 100", fallback: "4000", text: "Solo entrada: ritmo al que se reproduce." }],
    examples: ["file:///var/lib/nodo/prueba.ts#rate=3000"],
    notes: ["Con un archivo .ts tuyo, el ritmo debe ser el del propio archivo; a los videos subidos se les pone solo.", "Un archivo corto de menos de unos 30 s en bucle provoca saltos de PCR en cada vuelta."],
  },
];

/** Options of the service itself (not of an address): where to find them in the editor. */
export const SERVICE_SWITCHES: Array<{ title: string; where: string; text: string }> = [
  { title: "Búfer de continuidad (s)", where: "Entradas", text: "Retrasa el canal ese tiempo y lo entrega a ritmo constante. Si la fuente se corta menos que eso, las salidas no lo notan. Vacío = apagado. Para HLS prueba 8 a 10 s con un timeout de entrada de 12 s." },
  { title: "Calcular la tasa constante automáticamente", where: "Estructura", text: "Nodo mide el canal y rellena con paquetes nulos un 15 % sobre su pico, para que el modulador reciba siempre la misma tasa. Es la mejor opción si tu modulador no permite poner la tasa por canal." },
  { title: "Tasa constante (kb/s)", where: "Estructura", text: "Lo mismo, pero con una tasa fija que pones tú. Debe ser mayor que el pico del canal. Se desactiva si usas la automática." },
  { title: "Cambiar de entrada también por mala calidad", where: "Entradas", text: "Además de cuando se corta, pasa al respaldo si la entrada manda un flujo roto: errores de continuidad, PCR que falla o vídeo y audio que desaparecen." },
  { title: "Pantalla de espera", where: "Entradas", text: "Apagada de fábrica. Si todas las entradas llevan caídas unos segundos (3 a 300, 10 por defecto), Nodo emite una imagen fija con el nombre del canal y un texto, o una imagen o un video tuyo, y vuelve a la señal cuando una entrada lleva unos segundos estable. Nunca entra mientras una entrada funciona. Cada canal puede seguir el ajuste general (Ajustes), tener la suya o no tener ninguna. No funciona con «Pasar tal cual». Necesita FFmpeg con libx264 en el agente." },
  { title: "Avanzado: mapa de PIDs (por entrada)", where: "Entradas, bajo cada entrada", text: "Los IDs (PIDs) de cada entrada se reescriben siempre a los de salida: que una fuente use otros números u otro orden no importa. El mapa solo sirve si a una entrada le falta una pista (por ejemplo no trae audio spa): el estado «Faltan pistas» de la entrada te dice cuáles. Cada regla dice qué pista de esa entrada alimenta un PID de salida: un PID de entrada, o un idioma y una posición (0 es la primera). Se puede poner una regla por PID de salida. No funciona con «Pasar tal cual»." },
  { title: "Avanzado: señal de transmisión (en vivo)", where: "Entradas, bajo cada entrada", text: "Para una entrada que no siempre está (un evento en directo). En cuanto tiene señal limpia durante unos segundos («Tomar el canal tras», 2 por defecto, de 0 a 30), toma el canal, esté donde esté en la lista y sea cual sea el modo de respaldo. Una elección manual («Usar esta») sigue mandando hasta que pulses «Soltar». «Desde» y «Hasta» son opcionales: sin ventana está siempre armada; fuera de ella nunca entra sola. Al cerrarse la ventana o caer la señal sigue al aire unos segundos («Seguir al aire», 5 por defecto) antes de volver al orden normal. Si le faltan pistas solo se avisa. Mientras no hay señal aparece «En espera de señal», no como fallo, y no genera avisos." },
  { title: "Soltar (entrada elegida a mano)", where: "Detalle del servicio", text: "«Usar esta» fija una entrada hasta que falle. «Soltar» devuelve el orden normal de prioridad y la deja en manos del respaldo automático." },
  { title: "Pasar tal cual (sin reestructurar)", where: "Salidas", text: "Reenvía el flujo sin tocar PIDs ni tablas. Gasta menos CPU. El cambio a respaldo no es continuo." },
  { title: "Espera (s) de cada entrada", where: "Entradas", text: "Cuánto sin datos antes de darla por caída. Si usas búfer, ponlo igual o mayor que el búfer." },
];
