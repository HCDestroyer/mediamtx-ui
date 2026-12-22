# ADR-0005 · Cuenta Xtream en la app como única excepción a «solo servidores Nodo»

- **Estado:** Aceptada
- **Fecha:** 2026-12-18
- **Quién decidió:** dueño del proyecto

## Contexto

El ADR-0003 impide que la app abra servidores que no sean Nodo. Pero el operador tiene servidores Xtream en producción y
necesita que sus equipos vean esos canales mientras migra al servidor propio.

## Decisión

La app permite una cuenta Xtream (usuario y contraseña de una línea) para ver los canales en vivo de un servidor Xtream, sin
las funciones de Nodo (pagos, mensajes, guía propia, multicast). Desde 0.10.0 está a la vista con «Usar una cuenta Xtream»
(en 0.5.0 estaba escondida: se entraba con ▲ ▼ ▲ ▼ ▲, desde el menú técnico o escribiendo `xtream` como dirección). Es la
única excepción: sin M3U sueltas ni URLs de terceros.

## Consecuencias

- Los equipos pueden mezclar cuentas guardadas (Nodo y Xtream) y cambiar entre ellas.
- En modo Xtream no hay verificación de firma ni informes al panel de Nodo.
- La excepción puede retirarse cuando termine la migración, sin tocar el resto de la app.
- Revisar esta decisión si aparecen pedidos de más formatos de terceros: la respuesta por defecto es no.

## Alternativas descartadas

Migrar a todos los abonados antes de entregar la app (retrasa el piloto); abrir M3U arbitrarias (rompe el ADR-0003).
