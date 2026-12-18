# Rediseño del panel Nodo: propuesta

Copia del lienzo de diseño «Rediseño del panel Nodo» (archivos `.dc.html` y `canvas.json`), para que sobreviva a la
sesión. Es una propuesta: todavía no está en el código.

## Idea central

El panel se ordena por **tareas de quien lo usa**, no por piezas técnicas. Quien atiende y cobra ve lo suyo primero; lo
técnico sigue ahí, agrupado y fuera del camino.

## Menú

- **Diario (siempre visible):** Inicio · Abonados · Cobrar y renovar · Equipos de TV · Canales.
- **Técnico (abierto para el rol técnico, cerrado para atención):** Señales de entrada, Multicast, Satélite,
  Desencriptado, Estado del servidor, Registro de cambios.
- **Abajo:** Ajustes (usuarios y permisos, servidores, configuración, binarios) y Ayuda.
- **Barra superior:** buscador único (abonado, teléfono, código de TV o canal; Ctrl K), idioma, servidor activo, avisos
  y el perfil.
- **Teléfono:** pestañas abajo (Inicio, Abonados, Cobrar, TV, Más); «Más» lleva el resto agrupado.

## Pantallas

| Artboard | Qué propone |
| --- | --- |
| `Main` | Inicio con 4 acciones grandes y «Para hoy»: lo que vence, lo que está en pausa, las TV por activar, los canales caídos |
| `Abonados` | Filtros por estado con conteo, tabla simple y ficha lateral con la acción principal (Cobrar y reactivar) |
| `Cobrar` | Cobro en 3 pasos (abonado → periodo y forma de pago → listo), con recibo para imprimir o mandar por WhatsApp |
| `Canales` | Pestañas Canales · Categorías · Paquetes · Guía; tarjetas con estado al aire o sin señal |
| `Temas` | 6 temas (Azul Nodo, Ámbar, Verde, Coral, Violeta, Grafito), claro y oscuro |
| `Preferencias` | Mi perfil: idioma del panel (ES, EN, PT), tema, modo, tamaño del texto; fechas y moneda las fija la empresa |
| `MovilInicio`, `MovilAbonado`, `MovilMenu` | Lo mismo en el teléfono |

## Reglas que sigue

- Una acción principal por pantalla, en el color del tema; el resto, botones neutros.
- Los colores de estado (al día, por vencer, en pausa, por activar) son fijos y no cambian con el tema.
- Textos de 15–16 px como base, áreas táctiles de 44 px o más, contraste AA en claro y oscuro.
- Espacio generoso: tarjetas con 24–28 px de margen interior y 24–40 px entre bloques.
- Palabras de la oficina, no del servidor: «En pausa por falta de pago», no «estado: corte».

## Pendiente para llevarlo al código

- «Cobrar» necesita que Nodo guarde los pagos (hoy guarda estado y vencimiento; con Argos, el cobro es de Argos).
- El idioma del panel necesita las traducciones de `src/i18n/es.ts` a inglés y portugués.
- El rol «atención» necesita permisos propios (hoy hay administrador, operador y solo lectura).
