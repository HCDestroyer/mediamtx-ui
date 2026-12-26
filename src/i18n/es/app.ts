/** UI text: app shell, sign-in, navigation and connection states. Composed into `es` by src/i18n/es.ts. */

export const app = { name: "Nodo" } as const;

export const home = {
  morning: "Buenos días",
  afternoon: "Buenas tardes",
  evening: "Buenas noches",
  hello: "{greeting}, {name}",
  subtitle: "Lo importante de hoy, en un vistazo.",
  actions: "Accesos rápidos",
  subscribers: "Abonados",
  subscribersText: "Buscar, dar de alta, renovar o pausar.",
  devices: "Equipos de TV",
  devicesText: "Activar televisores y ver quién está conectado.",
  lineup: "Canales y paquetes",
  lineupText: "Qué canales ve cada plan, y en qué orden.",
  services: "Servicios",
  servicesText: "Señales de entrada y salidas del servidor.",
  radio: "Emisoras de radio",
  radioText: "Qué está al aire, con qué cabina y cuántos escuchan.",
  channels: "Rutas",
  channelsText: "Las señales que entran y la dirección para ver cada una.",
  today: "Para hoy",
  clear: "Todo en orden: nada pendiente por ahora.",
  todo: {
    overdue: "abonados con el pago vencido",
    cut: "abonados en pausa por falta de pago",
    devices: "televisores esperando activación",
    zonesWorse: "zonas con más TV con problemas que de costumbre",
    channelsDown: "canales sin señal",
    stationsDown: "emisoras de radio sin cabina al aire",
  },
  numbers: "En números",
  n: { active: "Abonados activos", subscribers: "Abonados en total", watching: "Viendo ahora", live: "Canales con señal" },
} as const;

export const appearance = {
  title: "Apariencia",
  help: "Cómo se ve el panel en este equipo. Cada persona elige el suyo.",
  theme: "Tema",
  accents: { lima: "Lima Nodo", azul: "Azul", ambar: "Ámbar", verde: "Verde", coral: "Coral", violeta: "Violeta", grafito: "Grafito" },
  mode: "Modo",
  modeAuto: "Automático",
  size: "Tamaño del texto",
  sizeNormal: "Normal",
  sizeBig: "Grande",
} as const;

export const crash = {
  title: "Esta pantalla tuvo un problema",
  text: "El resto del panel sigue funcionando. Puede reintentar o recargar el panel; si se repite, avísenos con el texto de abajo.",
  updatedTitle: "El panel se actualizó",
  updatedText: "El agente tiene una versión nueva del panel. Recárguelo para seguir.",
  retry: "Reintentar",
  reload: "Recargar el panel",
  slow: "Está tardando más de lo normal. Puede que el agente esté ocupado o que se haya cortado la conexión.",
} as const;

export const signIn = {
  title: "Hay que volver a entrar",
  message: "«{server}» ya no acepta el usuario y la contraseña guardados: quizá se cambiaron. Mientras tanto el menú solo muestra lo que se puede usar.",
  action: "Escribir la contraseña",
} as const;

export const states = {
  loading: "Cargando…",
  slow: "Está tardando más de lo normal. Si sigue así, revisa la conexión con el servidor.",
  retry: "Reintentar",
  auto: "Lo intentamos de nuevo solos en {n} s",
  why: {
    offline: "No hay respuesta del servidor. Puede estar reiniciándose o sin red.",
    forbidden: "Tu usuario no tiene permiso para ver esto. Pídeselo a un administrador.",
    session: "El servidor ya no acepta la contraseña guardada (quizá se cambió). Vuelve a entrar desde el aviso de arriba.",
    error: "El servidor respondió con un error.",
  },
} as const;

export const common = {
  needsAttention: "Hay algo que corregir",
  on: "Activado",
  off: "Desactivado",
  applying: "Aplicando…",
  noChanges: "No hay cambios que guardar.",
  busy: "Espera: hay otra operación en curso.",
} as const;

export const nav = {
  home: "Inicio",
  subscribers: "Abonados",
  devices: "Equipos de TV",
  lineup: "Canales y paquetes",
  devicesShort: "Equipos",
  lineupShort: "Canales",
  collections: "Cobros",
  messages: "Mensajes a las TV",
  audience: "Audiencia",
  quality: "Calidad de red",
  iptvSettings: "Servidor IPTV",
  svcCatalog: "Catálogo",
  svcLicenses: "Licencias",
  svcNodos: "Equipos Nodo",
  svcUsage: "Uso",
  svcSettings: "Servicio",
  siteContent: "Sitio web",
  sitePlans: "Precios",
  siteDownloads: "Descargas",
  siteLeads: "Solicitudes",
  siteOrders: "Pedidos y pagos",
  siteSettings: "Ajustes del sitio",
  restream: "En vivo",
  restreamReceive: "Recibir",
  restreamDestinations: "Destinos",
  restreamStats: "Estadísticas",
  groupRestream: "Retransmisión",
  groupRestreamHint: "Recibir señales de fuera y enviar canales a plataformas de video y otros servidores.",
  radioStations: "Emisoras",
  radioAudience: "Audiencia",
  radioSettings: "Radio",
  radioSettingsOn: "Ajustes de radio",
  radioListeners: "Oyentes",
  import: "Migrar líneas",
  resellers: "Revendedores",
  myLines: "Mis líneas",
  subChannels: "Canales",
  subCategories: "Categorías",
  subBouquets: "Bouquets",
  unsaved: "Cambios sin guardar",
  subPackages: "Paquetes",
  subLogos: "Logos",
  subRadios: "Radios",
  groupDay: "Día a día",
  groupRadio: "Nodo Radio",
  groupRadioHint: "Las emisoras de este servidor, quién las escucha, y sus ajustes.",
  groupSignal: "Señales",
  groupSignalHint: "De dónde llegan los canales (satélite, rutas) y por dónde salen (servicios, multicast).",
  groupWatch: "Monitoreo",
  groupWatchHint: "Qué se está viendo, quién está conectado y cómo está el servidor.",
  groupAdmin: "Administración",
  groupAdminHint: "Licencias, usuarios del panel, servidores y ajustes.",
  groupAdvanced: "Avanzado",
  groupAdvancedHint: "Archivos de configuración y programas: solo para quien instala el servidor.",
  collapse: "Contraer menú",
  expand: "Expandir menú",
  channels: "Rutas",
  connections: "Conexiones",
  services: "Servicios",
  config: "Configuración",
  binaries: "Binarios",
  play: "Reproducción",
  system: "Sistema",
  audit: "Registro",
  users: "Usuarios",
  licenses: "Licencias",
  satellite: "Satélite",
  iptv: "IPTV",
  multicast: "Multicast",
  softcam: "Softcam",
  profile: "Mi perfil",
  servers: "Servidores",
  settings: "Ajustes",
  groupOperation: "Operación",
  groupManagement: "Gestión",
  more: "Más",
} as const;

export const network = { lan: "LAN", vpn: "VPN", public: "Pública" } as const;

export const connection = {
  resolving: "Conectando…",
  connected: "Conectado",
  online: "{network} · {ms} ms",
  authError: "Credenciales",
  noMediamtx: "sin MediaMTX",
  noMediamtxHint: "Nodo responde, pero no tiene MediaMTX configurado o MediaMTX no contesta. Revíselo en Sistema → MediaMTX.",
  serverError: "error {code}",
  offline: "Sin conexión",
  none: "Sin servidor",
} as const;

export const probeFailure = {
  timeout: "Sin respuesta",
  network: "No se pudo conectar",
  "mixed-content":
    "El navegador bloquea http desde una página https. Usa el panel por http en la LAN/VPN o pon la API detrás de HTTPS.",
  auth: "Usuario o clave incorrectos",
  http: "Respuesta inesperada",
} as const;

export const probeFailureShort = {
  timeout: "Sin respuesta",
  network: "Sin conexión",
  "mixed-content": "Bloqueado",
  auth: "Credenciales",
  http: "Error",
} as const;

export const serverSelector = { label: "Servidor", add: "Agregar servidor", empty: "Sin servidores" } as const;

export const notFound = { title: "Página no encontrada", back: "Ir a Rutas" } as const;
