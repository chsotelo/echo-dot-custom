# Cambios

## Sin publicar

- `watch.on_play`: corre un programa al poner algo, por ejemplo para encender la pantalla.
- "Ponme una película" ya no vuelve a poner la que estás viendo.
- Los avisos internos de un programa ya no se leen en voz alta.

## 0.2.0 (2026-12-31)

- El proyecto ahora se llama Echo Dot Custom y su comando es `edc`. Antes era Butaca (`butaca`).
- Si usabas la 0.1.0: ejecuta `butaca uninstall`, cambia el nombre de tu carpeta de configuración de
  `butaca` a `echo-dot-custom` y ejecuta `edc install`.

## 0.1.0 (2026-12-31)

Primera versión.

- Netflix y YouTube por voz, en español natural: buscar, recomendar, elegir y manejar el reproductor.
- Amazon Echo, terminal y MCP.
- Nombre, voz, acento y funciones a elección de cada persona.
- Instalador guiado: detecta lo que falta, lee los perfiles de Netflix y comprueba el túnel y el Echo.
- Comandos propios, y Claude para lo demás.
- Un solo programa: incluye el túnel, el arranque con la sesión y el diagnóstico.
