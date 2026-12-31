# Echo Dot Custom

**Ponle tu propio asistente a tu Echo Dot.** Tú eliges su nombre, su voz y qué puede hacer: poner
Netflix y YouTube en tu computadora, ejecutar tus comandos y resolver lo demás con Claude. Le hablas
en español, como hablas siempre.

No modifica tu Echo: agrega una skill privada que lo conecta con un programa en tu computadora.
Sirve con cualquier Echo en español, y también desde la terminal.

> **Tú:** Alexa, abre Nina\
> **Nina:** Hola, soy Nina. ¿Qué hacemos?\
> **Tú:** Nina, recomiéndame una de terror, pero que dé miedo de verdad\
> **Nina:** Te propongo Sonríe, La sustancia o Viernes negro. ¿Cuál te suena?\
> **Tú:** ¿De qué trata la segunda?\
> **Nina:** *(te cuenta la sinopsis de Netflix)* ¿Te la pongo?\
> **Tú:** Ya, ponla

*In short: your own Spanish-speaking assistant for an Amazon Echo Dot. A single binary on your
computer drives Netflix and YouTube, runs your commands and hands the rest to Claude; it also works
from a terminal or any MCP client. The docs are in Spanish; the
code and its comments are in English.*

- **Tú eliges su nombre.** "Nina" es solo un ejemplo: ponle el que quieras, y también su voz y
  su acento.
- **Tú eliges qué puede hacer.** Netflix, YouTube, tus comandos y Claude se activan por separado.
- **Se configura guiándote.** Detecta lo que tienes, te dice cómo conseguir lo que falta y
  comprueba cada conexión.
- **Un solo archivo.** Sin instalar Node, Python ni bases de datos.
- **Funciona sin Alexa.** También puedes escribirle las órdenes en una terminal.
- **Tuyo.** No hay un servidor nuestro: corre en tu computadora, con tus cuentas.

## Qué puedes pedirle

| Dices | Hace |
|---|---|
| "ponme una peli de terror en YouTube" | Busca, elige una y la pone en pantalla completa |
| "¿qué me recomiendas para ver con mi mamá?" | Te da dos o tres opciones de tu Netflix |
| "la segunda", "esa", "pon otra" | Elige entre lo que te ofreció |
| "¿de qué trata?", "¿qué estoy viendo?" | Te cuenta |
| "pausa", "síguele", "adelanta diez minutos", "bájale un poco" | Maneja el reproductor |
| "siguiente capítulo", "vuelve a la película" | Cambia lo que está puesto |
| "¿cómo quedó el repo?", "busca vuelos a Cusco" | Se lo pasa a Claude y te lee la respuesta |

## Qué necesitas

No tienes que revisarlo a mano: `edc setup` lo detecta y te dice qué falta.

| | Para qué | ¿Obligatorio? |
|---|---|---|
| Linux, macOS o Windows | Donde corre | Sí |
| [Claude Code](https://claude.com/claude-code), con tu cuenta | Entenderte. Cada orden gasta un poco de tu uso | Sin él solo entiende frases fijas, como "pausa" |
| Brave, Chrome o Edge | Mostrar Netflix y YouTube | Solo si los usas |
| Cuenta de Netflix | Ver su catálogo | Solo si la usas |
| Amazon Echo en español y cuenta gratis de [ngrok](https://ngrok.com) | Hablarle | No: también le escribes desde la terminal |

Se usa a diario en Linux. En macOS y Windows compila, pero todavía no se ha probado con una
instalación real: [cuéntanos cómo te va](../../issues).

## Instalar

Descarga el archivo de tu sistema desde [Releases](../../releases), dale permiso para ejecutarse y
ponlo en una carpeta de tu `PATH`. Por ejemplo, en Linux:

```sh
install -Dm755 edc-linux-amd64 ~/.local/bin/edc
```

O compílalo tú, con [Go](https://go.dev/dl/) 1.24 o más nuevo:

```sh
make install        # lo deja en ~/.local/bin/edc
```

En macOS, si dice que no puede verificar el archivo:
`xattr -d com.apple.quarantine edc`.

## Empezar

```sh
edc setup
```

Son seis pasos. En cada uno, Enter acepta lo que propone:

1. **Tu computadora.** Busca Claude Code, su sesión y tu navegador. Si falta algo, te muestra cómo
   instalarlo, espera y vuelve a revisar.
2. **Tu asistente.** Nombre, país y voz.
3. **Qué puede hacer.** Eliges entre las cuatro funciones de abajo.
4. **Dónde ves las cosas.** Abre un navegador aparte, espera a que entres a Netflix y te muestra tus
   perfiles para elegir uno. Los que tienen PIN no se pueden usar.
5. **Encenderlo.** Lo deja corriendo, y que arranque con tu sesión.
6. **Tu Echo**, si quieres. Conecta el túnel y comprueba que responda desde internet, crea el
   archivo de tu skill con el nombre que elegiste y espera a que tu Echo la salude.

Puedes salir en cualquier momento: lo respondido queda guardado. Para cambiar algo, ejecútalo otra
vez. Y para revisar todo: `edc doctor`.

Pruébala desde la terminal:

```sh
edc say "recomiéndame una de terror"
```

Después de reiniciar la computadora, abre el navegador con `edc browser`. Va separado del tuyo por
[seguridad](#seguridad).

## Elegir qué puede hacer

| Función | Qué activa |
|---|---|
| `netflix` | Buscar, recomendar y poner películas y series |
| `youtube` | Videos y música |
| `commands` | [Tus propios comandos](#tus-propios-comandos) |
| `claude` | Preguntas y tareas de cualquier otro tema, con acceso a tu computadora |

```sh
edc skills              # qué está activado
edc skills claude off   # apagar una
edc install             # reiniciarlo para que lo tome
```

## Conectar un Echo

`edc setup` te lleva por estos pasos. Se hace una sola vez y toma unos 20 minutos. La skill queda
en modo de desarrollo: funciona en los Echo de tu cuenta, sin publicarla ni pagar.

**1. El túnel** permite que Amazon llegue a tu computadora sin abrir puertos. Necesitas ngrok
conectado con tu cuenta y tu [dominio fijo gratis](https://dashboard.ngrok.com/domains). El programa lo
enciende y lo vuelve a levantar si se cae. Si prefieres otro túnel, ponlo en `tunnel`. Los rápidos de
Cloudflare (`*.trycloudflare.com`) no sirven: Alexa no llega a ellos.

**2. La skill** se crea en la [consola de Alexa](https://developer.amazon.com/alexa/console/ask), con
la **misma cuenta de Amazon de tu Echo**.

1. *Create Skill*. Idioma: **el mismo de tu Echo**. Modelo *Custom*, alojamiento *Provision your own*.
2. *Interaction Model → JSON Editor*: pega el contenido de `alexa-skill.json`, el archivo que creó el
   instalador, y elige *Build skill*.
3. *Endpoint → HTTPS*: `https://TU-DOMINIO/alexa`, con el certificado que menciona *wildcard*.
4. Pestaña *Test*: cambia *Off* por *Development*.
5. Copia el *Skill ID* y pégalo en el instalador.

**3. Tu cuenta.** Cuando te lo pida, di **"Alexa, abre"** y el nombre que elegiste. Desde ahí, solo
esa cuenta puede darle órdenes. Para sumar otra: `edc pair`.

**Para llamarla con otra frase**, como "Alexa, pásame con Nina", crea una rutina en la app de Alexa:
*Cuando dices* esa frase → acción *Personalizada* → `abre nina`.

**Para cambiarle el nombre después**, ejecuta `edc setup`, vuelve a pegar `alexa-skill.json` en la
consola y elige *Build skill*.

## Configuración

`edc setup` la crea por ti. Es un archivo, `config.json`, que solo tú puedes leer:

| Sistema | Dónde está |
|---|---|
| Linux | `~/.config/echo-dot-custom/` |
| macOS | `~/Library/Application Support/echo-dot-custom/` |
| Windows | `%AppData%\echo-dot-custom\` |

Después de cambiarlo, ejecuta `edc install` para reiniciarlo.

| Campo | Para qué |
|---|---|
| `name` | Cómo se llama. Solo letras y espacios |
| `aliases` | Otras formas en que Alexa escribe su nombre, como `["Mina"]` |
| `skills` | Qué puede hacer. Vacío: todo |
| `voice` | Voz de Alexa: `Miguel`, `Lupe`, `Penelope`, `Mia`, `Enrique`, `Lucia` o `Conchita`. Vacío: la de Alexa |
| `watch.netflix_profile` | Tu perfil, tal como aparece. No uses uno con PIN |
| `watch.country` | Dos letras, para buscar lo de tu país |
| `watch.accent` | Cómo habla, por ejemplo `español peruano` |
| `watch.browser` | Ruta de tu navegador, si no lo encuentra |
| `watch.browser_port` | Puerto para manejarlo (9222) |
| `watch.on_play` | Programa que corre al poner algo, por ejemplo para encender la pantalla |
| `claude.args` | Opciones para Claude, como `--model` o `--allowedTools` |
| `claude.cwd` | Carpeta donde trabaja Claude |
| `messaging` | Avisos hablados, [abajo](#avisos-cuando-termina-algo-largo) |

### Tus propios comandos

```json
"commands": [
  { "name": "luz_on", "help": "prender la luz",
    "phrases": ["prende la luz", "enciende la luz"],
    "run": ["/usr/local/bin/luz", "on"],
    "reply": "Listo, luz prendida." },
  { "name": "apagar", "help": "apagar la computadora", "confirm": true,
    "phrases": ["apaga la computadora"],
    "run": ["systemctl", "poweroff"] }
]
```

- Una frase coincide si **todas sus palabras** están en lo que dijiste, en cualquier orden. Gana la
  más larga, así que evita frases de una sola palabra.
- `run` es el programa y sus argumentos. No pasa por una terminal, y lo que dices nunca se agrega.
- Con `confirm`, pregunta antes de hacerlo.
- `"builtin": "jobs"` cuenta cómo van las tareas. `"builtin": "machines"` lee tus equipos de
  devmesh (`dm ls`), si lo usas.

### Avisos cuando termina algo largo

Alexa espera unos 8 segundos. Si Claude tarda más, tu asistente responde "En eso estoy" y luego puedes
preguntar "¿qué pasó?". Para que el Echo te avise solo:

1. En la consola, *Permissions*: activa *Reminders* y copia el `client_id` y el `client_secret` de
   *Alexa Skill Messaging* a `messaging`.
2. En la app de Alexa, abre tu skill y dale permiso de recordatorios.

### Desde otros programas (MCP)

`edc mcp` es un servidor MCP. Por ejemplo, en Claude Code: `claude mcp add echo-dot-custom -- edc mcp`.

## Seguridad

- **Solo entra tu cuenta.** Cada pedido debe traer la firma de Amazon, el ID de tu skill y una
  cuenta autorizada. El programa escucha únicamente dentro de tu computadora.
- **El navegador va aparte.** Quien llegue a su puerto puede actuar con las cuentas abiertas en
  él, y cualquier programa de tu computadora puede llegar. Por eso `edc browser` usa un perfil
  propio: entra ahí solo a Netflix y YouTube, nunca a tu correo ni a tu banco.
- **El modelo que te entiende no tiene herramientas.** Solo puede pedir una lista corta de acciones,
  y cada una se revisa antes de hacerse.
- **Claude sí actúa por ti** con lo que no es de ver u oír, con los permisos que tengas configurados.
  Dale solo los que aceptarías que alguien use hablando en tu sala.
- **Qué sale de tu computadora:** Amazon escucha y transcribe tu voz. Lo que dijiste, el título que
  estás viendo y las opciones van a Claude. Las búsquedas van a Netflix y YouTube.

Para avisar de una falla: [SECURITY.md](SECURITY.md).

## Si algo falla

Empieza por `edc doctor`.

| Pasa esto | Prueba esto |
|---|---|
| "No puedo controlar el navegador" | `edc browser` |
| "Netflix pide iniciar sesión" o "pregunta quién está viendo" | Entra en esa ventana, o elige otro perfil con `edc setup` |
| Alexa dice que la skill no responde | ¿Está encendida la computadora? Mira la línea *Túnel* de `edc doctor` |
| Alexa no conoce la skill | El idioma de la skill debe ser el del Echo, y *Test* debe estar en *Development* |
| "Esta cuenta todavía no está autorizada" | `edc pair` |
| Tarda o no te entiende | Revisa que `claude` funcione en tu terminal |

Registro: en Linux, `journalctl --user -u echo-dot-custom -f`. En macOS, `echo-dot-custom.log` en
`~/Library/Caches/echo-dot-custom`. En Windows, detén la tarea y corre `edc serve` para verlo.

## Límites

- **Netflix y YouTube no ofrecen una forma oficial de hacer esto.** El programa usa sus páginas en tu
  navegador, con tu cuenta. Si las cambian, puede dejar de funcionar. Revisa si sus condiciones te
  permiten usarlo.
- Solo encuentra lo que hay en el catálogo de tu país.
- La computadora debe estar encendida.
- No puedes cambiar "Alexa" por otra palabra para despertar al Echo.

## Desarrollo

Go, sin dependencias externas. `make check` corre el formato, el análisis y las pruebas; ninguna
necesita internet, navegador ni Claude. Cómo está hecho: [docs/ARQUITECTURA.md](docs/ARQUITECTURA.md).
Para colaborar: [CONTRIBUTING.md](CONTRIBUTING.md).

[MIT](LICENSE). Proyecto independiente, sin relación con Amazon, Netflix, YouTube, Anthropic ni
Marvel. Sus nombres son de sus dueños.
