# ADR-0001 · Los módulos se enchufan por interfaz y el núcleo nunca los importa

- **Estado:** Aceptada
- **Fecha:** hito M0 del plan (v0.6.0)
- **Quién decidió:** dueño del proyecto

## Contexto

Nodo tiene ediciones con distinto alcance (Full, Site, TV, Servicio) y partes opcionales: DVB, descrambling (softcam),
pasarela multicast→HTTP, plan multicast e IPTV. Un nodo pequeño no debe cargar código, rutas ni puertos que no usa.

## Decisión

Cada parte opcional es un paquete bajo `agent/modules/` que implementa `module.Module` (`Name`, `Setup`, `Routes`) y se
registra desde `init()`. Cada edición (`agent/cmd/*`) decide qué módulos lleva con un `import`. El núcleo (`agent/internal/`)
nunca importa un módulo: solo conoce lo que `internal/module` le entrega (el `Host` al arrancar y el `Router` al armar la API).
Capacidades extra se piden con interfaces opcionales (`Starter`, `Closer`, `AstraImporter`, `configbundle.Extension`,
`GuideSource`…), que el núcleo descubre con una aserción de tipo.

## Consecuencias

- Un módulo que no se importa no está en el binario: sin código, sin rutas, sin listeners.
- Agregar un módulo no toca el núcleo; las ediciones difieren solo en sus `import`.
- Un módulo no puede llamar al núcleo salvo por lo que `internal/module` expone; si necesita algo más, se amplía la interfaz.
- Se verifica por compilación: si el núcleo importa un módulo, hay un ciclo de importación y no compila.

## Alternativas descartadas

Un binario único con interruptores de configuración (carga código muerto y abre superficie); procesos separados por módulo
(más piezas que operar en un nodo pequeño).
