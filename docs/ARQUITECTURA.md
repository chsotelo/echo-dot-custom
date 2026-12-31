# Cómo está hecho

```
Echo → Amazon (voz a texto) → túnel → server ─┐
terminal (butaca say), MCP → control ─────────┴→ core ─┬─ router   comando fijo → runner
                                                       ├─ watch    Netflix y YouTube
                                                       └─ Claude   todo lo demás
```

Un solo proceso, `butaca serve`, hace todo y mantiene dos hijos: el túnel y un Claude pequeño.

| Paquete | Qué hace |
|---|---|
| `alexa` | Formas de los pedidos, firma de Amazon, recordatorios |
| `server` | Recibe a Alexa, decide quién entra y si el micrófono queda abierto |
| `control` | Socket privado para que la terminal hable con el proceso encendido |
| `core` | Decide quién atiende la orden y qué pasa si tarda |
| `jobs` | Tareas en segundo plano y sus resultados |
| `router`, `runner` | Comandos del usuario: elegir y ejecutar |
| `watch` | Entender, buscar, elegir y manejar los reproductores |
| `devtools` | Conexión con el navegador (DevTools sobre WebSocket) |
| `browser`, `service`, `tunnel` | Abrir el navegador, arrancar con la sesión, mantener el túnel |
| `skill`, `mcp`, `config`, `notify`, `machines`, `text` | Lo que dice su nombre |

## El camino de una orden de ver algo

1. `Parse` reconoce las frases de siempre ("pausa", "la dos") sin modelo: respuesta inmediata.
2. Si no, `Brain` se la pasa a un modelo pequeño junto con lo que está puesto y lo ya ofrecido. El
   modelo devuelve JSON, y `clean` revisa cada campo.
3. `find` busca. En Netflix, dentro del catálogo del usuario, en una pestaña de fondo.
4. El modelo elige entre los resultados reales. Nunca nombra algo que no esté en la lista.
5. `put` abre el video y responde. `start` sigue detrás: perfil, pantalla completa y que de verdad
   se reproduzca.

## Decisiones

- **Ocho segundos.** Es lo que espera Alexa. Por eso el modelo queda encendido, los géneros
  comunes se buscan por adelantado, y lo que tarda más sigue como tarea.
- **DevTools y no clics en la pantalla.** Es más rápido y no mueve el mouse.
- **El reproductor de Netflix, no su `<video>`.** `video.play()` deja la portada congelada.
- **Escribir en la caja de búsqueda de Netflix** toma 1 segundo; cargar la página, unos 5.
- **Las sinopsis salen de Netflix**, no del modelo: hay películas distintas con el mismo título.
- **Tras un salto largo, YouTube puede quedarse cargando.** `unstick` vuelve a abrirlo en ese segundo.
- **El micrófono se cierra al poner algo**, para que la película no dé órdenes.
