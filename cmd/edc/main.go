// Command edc puts films and videos on your computer by voice, runs your own commands and
// hands everything else to Claude Code. Alexa, a terminal or any MCP client can give the orders.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/chsotelo/echo-dot-custom/internal/config"
)

var version = "" // set by the release build

const usage = `edc (Echo Dot Custom): tu propio asistente, en tu Echo y en tu computadora.

Para empezar
  edc setup             detecta lo que falta y configura todo, paso a paso
  edc doctor            revisa que todo esté listo y dice cómo arreglar lo que falte

Uso diario
  edc say "<orden>"     da una orden escrita, igual que si la dijeras
  edc browser           abre el navegador donde ves Netflix y YouTube
  edc skills            muestra qué puede hacer; "edc skills youtube off" lo apaga
  edc install           arranca con tu sesión, siempre encendido, o lo reinicia
  edc uninstall         deja de arrancar solo (no borra tu configuración)
  edc jobs              muestra las tareas y sus resultados

Avanzado
  edc serve             corre en primer plano
  edc pair              deja entrar a otra cuenta de Alexa
  edc skill             imprime el modelo de la skill de Alexa
  edc mcp               servidor MCP por la entrada estándar
  edc announce "<…>"    hace que el Echo diga un texto
  edc version

  -config <ruta>           por defecto: $EDC_CONFIG o la carpeta de configuración del sistema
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
		fmt.Fprintf(os.Stderr, "edc: no conozco %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	fs := flag.NewFlagSet("edc", flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	cfgPath := fs.String("config", config.DefaultPath(), "")
	fs.Parse(os.Args[2:])
	if err := run(*cfgPath, fs.Args()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%w\nCrea la configuración con: edc setup", err)
		}
		fmt.Fprintln(os.Stderr, "edc:", err)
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
