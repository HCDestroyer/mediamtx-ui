# ADR-0004 · El operador decide cómo se entrega cada canal; el usuario no elige

- **Estado:** Aceptada
- **Fecha:** fase 3 del plan (app Android)
- **Quién decidió:** dueño del proyecto

## Contexto

Un mismo canal puede llegar por multicast UDP/RTP (zapping rápido en la red del FTTH), HTTP-TS o HLS (fuera de casa o por
Wi-Fi). Un selector para el abonado produce llamadas de soporte y mala calidad por elecciones equivocadas.

## Decisión

La configuración del equipo, fijada por el operador desde el panel, dice qué entrega usa y cuál es la de respaldo. La app
reproduce con esa y cae sola a la siguiente si no hay imagen a tiempo: 1,5 s en multicast, 8 s en HTTP-TS, 12 s en HLS. El
multicast solo se intenta dentro de las redes del canal y con permiso (`multicastPermit`), que la app renueva mientras ve y
suelta al cambiar o salir. En Wi-Fi o enlace inalámbrico el colchón es mayor y el multicast toma un `MulticastLock`.

## Consecuencias

- La app no tiene selector de entrega para el usuario; el técnico puede ver la entrega en uso en el menú técnico.
- El servidor limita las pantallas simultáneas con el permiso (`pantallas_ocupadas`).
- Un cambio de configuración se aplica solo: la app consulta su estado cada 30 s.

## Alternativas descartadas

Que el abonado elija; que la app detecte sola la mejor (puede oscilar y no conoce la red del operador).
