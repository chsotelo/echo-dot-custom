// Command butaca puts films and videos on your computer by voice, runs your own commands and
// hands everything else to Claude Code. Alexa, a terminal or any MCP client can give the orders.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/chsotelo/butaca/internal/config"
)

var version = "" // set by the release build

const usage = `butaca: tu computadora y tus películas, por voz.

Para empezar
  butaca setup             detecta lo que falta y configura todo, paso a paso
  butaca doctor            revisa que todo esté listo y dice cómo arreglar lo que falte

Uso diario
  butaca say "<orden>"     da una orden escrita, igual que si la dijeras
  butaca browser           abre el navegador donde ves Netflix y YouTube
  butaca skills            muestra qué puede hacer; "butaca skills youtube off" lo apaga
  butaca install           arranca con tu sesión, siempre encendida, o la reinicia
  butaca uninstall         deja de arrancar solo (no borra tu configuración)
  butaca jobs              muestra las tareas y sus resultados

Avanzado
  butaca serve             corre en primer plano
  butaca pair              deja entrar a otra cuenta de Alexa
  butaca skill             imprime el modelo de la skill de Alexa
  butaca mcp               servidor MCP por la entrada estándar
  butaca announce "<…>"    hace que el Echo diga un texto
  butaca version

  -config <ruta>           por defecto: $BUTACA_CONFIG o la carpeta de configuración del sistema
`

type command func(cfgPath string, args []string) error

var commands = map[string]command{
	"setup":     cmdSetup,
	"browser":   cmdBrowser,
	"doctor":    cmdDoctor,
	"pair":      cmdPair,
	"say":       cmdSay,
	"install":   cmdInstall,
	"uninstall": cmdUninstall,
	"jobs":      cmdJobs,
	"serve":     cmdServe,
	"skill":     cmdSkill,
	"skills":    cmdSkills,
	"mcp":       cmdMCP,
	"announce":  cmdAnnounce,
	"version":   func(string, []string) error { fmt.Println(buildVersion()); return nil },
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	name := strings.TrimLeft(os.Args[1], "-")
	if name == "help" || name == "h" {
		fmt.Print(usage)
		return
	}
	run, ok := commands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "butaca: no conozco %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet("butaca", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	cfgPath := fs.String("config", config.DefaultPath(), "")
	fs.Parse(os.Args[2:])
	if err := run(*cfgPath, fs.Args()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%w\nCrea la configuración con: butaca setup", err)
		}
		fmt.Fprintln(os.Stderr, "butaca:", err)
		os.Exit(1)
	}
}

func buildVersion() string {
	if version != "" {
		return version
	}
	if i, ok := debug.ReadBuildInfo(); ok && i.Main.Version != "" {
		return i.Main.Version
	}
	return "(devel)"
}
