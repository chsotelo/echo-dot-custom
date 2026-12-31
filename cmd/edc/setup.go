package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/devtools"
	"github.com/chsotelo/echo-dot-custom/internal/skill"
	"github.com/chsotelo/echo-dot-custom/internal/watch"
)

// wizard sets everything up step by step. It saves after each step and can be run again at
// any time: what is already set becomes the answer to just pressing Enter.
type wizard struct {
	in   *bufio.Scanner
	out  io.Writer
	path string
	cfg  *config.Config

	// What touches the computer; replaced in tests.
	claude   func(bin string) (path, detail string, err error)
	browser  func(preferred string) (string, error)
	ngrok    func() (string, error)
	open     func() error // opens the browser for watching
	profiles func() ([]watch.Profile, error)
	start    func() error // installs and (re)starts the service
	reach    func(domain string) error
	pair     func() error
	doctor   func() error
}

var errStopped = errors.New("se cortó antes de terminar. Lo que ya respondiste quedó guardado: sigue con edc setup")

func cmdSetup(cfgPath string, _ []string) error {
	cfg, err := config.Read(cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		cfg, err = newConfig(), nil
	}
	if err != nil {
		return err
	}
	ctx := context.Background()
	w := &wizard{in: bufio.NewScanner(os.Stdin), out: os.Stdout, path: cfgPath, cfg: cfg,
		claude:  func(bin string) (string, string, error) { return detectClaude(ctx, bin) },
		browser: detectBrowser,
		ngrok:   func() (string, error) { return detectNgrok(ctx) },
		open:    func() error { return cmdBrowser(cfgPath, nil) },
		profiles: func() ([]watch.Profile, error) {
			c := &devtools.Client{Port: port(cfg)}
			defer c.Close()
			return watch.Profiles(ctx, c)
		},
		start:  func() error { return cmdInstall(cfgPath, nil) },
		reach:  func(domain string) error { return waitTunnel(ctx, domain) },
		pair:   func() error { return cmdPair(cfgPath, nil) },
		doctor: func() error { return cmdDoctor(cfgPath, nil) },
	}
	return w.run()
}

func newConfig() *config.Config {
	return &config.Config{
		Listen: "127.0.0.1:7474", SkillID: pendingSkill, AllowedUsers: []string{},
		Commands: []config.Command{{Name: "news", Help: "contar cómo van las tareas", Builtin: "jobs",
			Phrases: []string{"que paso", "novedades", "como va", "resultados"}}},
		Claude: config.Claude{Bin: "claude", Args: []string{"--output-format", "text"}},
	}
}

func port(cfg *config.Config) int {
	if cfg.Watch.BrowserPort != 0 {
		return cfg.Watch.BrowserPort
	}
	return 9222
}

func waitTunnel(ctx context.Context, domain string) (err error) {
	for range 15 {
		if err = tunnelWorks(ctx, domain); err == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return err
}

// ---- asking ----

func (w *wizard) say(f string, a ...any) { fmt.Fprintf(w.out, f+"\n", a...) }

func (w *wizard) line(prompt string) (string, error) {
	fmt.Fprint(w.out, prompt)
	if !w.in.Scan() {
		fmt.Fprintln(w.out)
		return "", errStopped
	}
	return strings.TrimSpace(w.in.Text()), nil
}

// ask repeats the question until check accepts the answer; Enter takes the default.
func (w *wizard) ask(question, def string, check func(string) error) (string, error) {
	if def != "" {
		question += " [" + def + "]"
	}
	for {
		a, err := w.line("  " + question + ": ")
		if err != nil {
			return "", err
		}
		if a == "" {
			a = def
		}
		if check == nil {
			return a, nil
		}
		if err := check(a); err == nil {
			return a, nil
		} else {
			w.say("    %v", err)
		}
	}
}

func (w *wizard) yes(question string, def bool) (bool, error) {
	hint := " [s/N]: "
	if def {
		hint = " [S/n]: "
	}
	a, err := w.line("  " + question + hint)
	return yes(a, def), err
}

// choose shows a numbered list and returns the position chosen.
func (w *wizard) choose(question string, options []string, def int) (int, error) {
	for i, o := range options {
		w.say("    %d. %s", i+1, o)
	}
	a, err := w.ask(question, strconv.Itoa(def+1), func(s string) error {
		if n, err := strconv.Atoi(s); err != nil || n < 1 || n > len(options) {
			return fmt.Errorf("escribe un número del 1 al %d", len(options))
		}
		return nil
	})
	n, _ := strconv.Atoi(a)
	return n - 1, err
}

// need looks for something and, while it is missing, says how to get it and looks again.
// It returns false when the person goes on without it.
func (w *wizard) need(find func() (string, error)) (bool, error) {
	for {
		detail, err := find()
		if err == nil {
			w.say("  ✓ %s", detail)
			return true, nil
		}
		w.say("  ✗ %s", explain(err))
		a, err := w.line("    Enter para revisar otra vez, o escribe \"seguir\" para dejarlo para después: ")
		if err != nil {
			return false, err
		}
		if strings.HasPrefix(strings.ToLower(a), "s") {
			return false, nil
		}
	}
}

// ---- steps ----

func (w *wizard) run() error {
	w.say("Echo Dot Custom: tu propio asistente, en tu Echo y en tu computadora.\nEnter acepta lo que está entre corchetes. Puedes salir con Ctrl+C y seguir después.")
	for i, s := range []struct {
		title string
		do    func() error
	}{
		{"Lo que hay en tu computadora", w.stepComputer},
		{"Tu asistente", w.stepAssistant},
		{"Qué puede hacer", w.stepSkills},
		{"Dónde ves las cosas", w.stepWatch},
		{"Encenderlo", w.stepStart},
		{"Conectar tu Echo", w.stepAlexa},
	} {
		w.say("\n%d de 6 · %s", i+1, s.title)
		if err := s.do(); err != nil {
			return err
		}
		if err := config.Save(w.path, w.cfg); err != nil {
			return err
		}
	}
	w.say("\nRevisión final")
	if err := w.doctor(); err != nil {
		w.say("\nPuedes arreglarlo cuando quieras y volver a revisar con: edc doctor")
		return nil
	}
	name := w.cfg.Name
	w.say("\nPruébala: edc say \"%s, recomiéndame una de terror\"", strings.ToLower(name))
	return nil
}

func (w *wizard) stepComputer() error {
	_, err := w.need(func() (string, error) {
		p, detail, err := w.claude(w.cfg.Claude.Bin)
		if p != "" {
			w.cfg.Claude.Bin = p
		}
		return "Claude Code " + detail, err
	})
	if err != nil {
		return err
	}
	_, err = w.need(func() (string, error) {
		p, err := w.browser(w.cfg.Watch.Browser)
		return "Navegador: " + p, err
	})
	return err
}

var voices = []struct{ name, about string }{
	{"", "La de tu Alexa"}, {"Lupe", "Mujer, latina"}, {"Penelope", "Mujer, latina"}, {"Miguel", "Hombre, latino"},
	{"Mia", "Mujer, mexicana"}, {"Lucia", "Mujer, de España"}, {"Conchita", "Mujer, de España"}, {"Enrique", "Hombre, de España"},
}

func (w *wizard) stepAssistant() error {
	def := w.cfg.Name
	if def == "" {
		def = config.DefaultName
	}
	w.say("  Ponle el nombre que quieras: así la llamarás. Mejor uno corto y fácil de entender,\n  y que no sea el de alguien de tu casa.")
	name, err := w.ask("Nombre", def, config.CheckName)
	if err != nil {
		return err
	}
	if name != w.cfg.Name {
		w.cfg.Aliases = nil
	}
	w.cfg.Name = name

	country := w.cfg.Watch.Country
	if country == "" {
		country = guessCountry()
	}
	country, err = w.ask("Tu país, en dos letras (PE, MX, ES…)", country, func(s string) error {
		if !regexp.MustCompile(`^[A-Za-z]{2}$`).MatchString(s) {
			return errors.New("escribe dos letras, como PE")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if country = strings.ToUpper(country); country != w.cfg.Watch.Country || w.cfg.Watch.Accent == "" {
		w.cfg.Watch.Country, w.cfg.Watch.Accent = country, accentOf(country)
	}

	w.say("  Voz con la que responde en el Echo:")
	var options []string
	now := 0
	for i, v := range voices {
		o := v.about
		if v.name != "" {
			o = v.name + ": " + o
		}
		options = append(options, o)
		if v.name == w.cfg.Voice {
			now = i
		}
	}
	i, err := w.choose("Voz", options, now)
	if err == nil {
		w.cfg.Voice = voices[i].name
	}
	return err
}

var skillNames = map[string]string{
	config.SkillNetflix:  "Netflix: buscar, recomendar y poner películas y series",
	config.SkillYouTube:  "YouTube: videos y música",
	config.SkillCommands: "Tus comandos: lo que definas en la configuración",
	config.SkillClaude:   "Claude: preguntas y tareas de cualquier otro tema, con acceso a tu computadora",
}

func (w *wizard) stepSkills() error {
	for {
		var on []string
		for _, s := range config.AllSkills {
			ok, err := w.yes(skillNames[s], w.cfg.Has(s))
			if err != nil {
				return err
			}
			if ok {
				on = append(on, s)
			}
		}
		if len(on) > 0 {
			w.cfg.Skills = on
			return nil
		}
		w.say("  Elige al menos una.")
	}
}

func (w *wizard) stepWatch() error {
	if len(sites(w.cfg)) == 0 {
		w.say("  No hace falta: no elegiste Netflix ni YouTube.")
		return nil
	}
	if err := config.Save(w.path, w.cfg); err != nil { // the browser is opened with these settings
		return err
	}
	w.say("  Se abrirá un navegador aparte, solo para ver cosas.")
	ok, err := w.need(func() (string, error) { return "El navegador responde", w.open() })
	if err != nil || !ok || !w.cfg.Has(config.SkillNetflix) {
		return err
	}
	var list []watch.Profile
	ok, err = w.need(func() (string, error) {
		var err error
		list, err = w.profiles()
		if errors.Is(err, watch.ErrSignedOut) {
			err = &missing{"Falta entrar a Netflix", []string{"Inicia sesión en la ventana que se abrió"}}
		}
		return "Tu cuenta de Netflix está abierta", err
	})
	if err != nil || !ok {
		return err
	}
	var free, locked []string
	now := 0
	for _, p := range list {
		if p.Locked {
			locked = append(locked, p.Name)
			continue
		}
		if p.Name == w.cfg.Watch.Profile {
			now = len(free)
		}
		free = append(free, p.Name)
	}
	if len(locked) > 0 {
		w.say("  Con PIN, no se pueden usar: %s", strings.Join(locked, ", "))
	}
	if len(free) == 0 {
		w.say("  Todos tus perfiles tienen PIN. Crea uno sin PIN y repite: edc setup")
		return nil
	}
	w.say("  ¿Con qué perfil?")
	i, err := w.choose("Perfil", free, now)
	if err == nil {
		w.cfg.Watch.Profile = free[i]
	}
	return err
}

func (w *wizard) stepStart() error {
	ok, err := w.yes("¿Lo dejo siempre encendido, y que arranque con tu sesión?", true)
	if err != nil {
		return err
	}
	if !ok {
		w.say("  Enciéndelo cuando quieras con: edc serve")
		return nil
	}
	if err := config.Save(w.path, w.cfg); err != nil {
		return err
	}
	return w.start()
}

var (
	reDomain  = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	reSkillID = regexp.MustCompile(`^amzn1\.ask\.skill\.[0-9a-f-]+$`)
)

func (w *wizard) stepAlexa() error {
	ok, err := w.yes("¿Quieres hablarle desde un Echo? Toma unos 20 minutos, una sola vez", true)
	if err != nil {
		return err
	}
	if !ok {
		w.say("  Sin problema: puedes darle órdenes con edc say. Para conectarlo después: edc setup")
		return nil
	}
	domain := tunnelDomain(w.cfg.Tunnel)
	if len(w.cfg.Tunnel) > 0 && domain == "" {
		w.say("  ✓ Usas tu propio túnel; no lo toco.")
		if domain, err = w.ask("Su dirección pública, sin https", "", domainOK); err != nil {
			return err
		}
	} else {
		var ngrok string
		ok, err := w.need(func() (string, error) {
			var err error
			ngrok, err = w.ngrok()
			return "ngrok, con tu cuenta", err
		})
		if err != nil || !ok {
			return err
		}
		w.say("  Tu dominio fijo gratis está en https://dashboard.ngrok.com/domains")
		if domain, err = w.ask("Dominio", domain, domainOK); err != nil {
			return err
		}
		w.cfg.Tunnel = []string{ngrok, "http", "--url=" + clean(domain), w.cfg.Listen, "--log=stdout", "--log-level=warn"}
	}
	domain = clean(domain)
	w.say("  Para recibir a Alexa tiene que estar encendido: lo enciendo.")
	if err := w.restart(); err != nil {
		return err
	}
	ok, err = w.need(func() (string, error) { return "Tu computadora responde desde internet", w.reach(domain) })
	if err != nil || !ok {
		return err
	}

	model, err := skill.Model(w.cfg.Name)
	if err != nil {
		return err
	}
	file := filepath.Join(filepath.Dir(w.path), "alexa-skill.json")
	if err := os.WriteFile(file, model, 0o600); err != nil {
		return err
	}
	w.say(`
  Ahora crea tu skill, con la misma cuenta de Amazon de tu Echo:
    a. Entra a https://developer.amazon.com/alexa/console/ask y elige Create Skill.
       Idioma: el mismo de tu Echo. Modelo: Custom. Alojamiento: Provision your own.
    b. Interaction Model → JSON Editor: pega el contenido de
       %s
       y elige Build skill.
    c. Endpoint → HTTPS: https://%s/alexa
       Certificado: la opción que habla de "wildcard".
    d. Pestaña Test: cambia Off por Development.
    e. Copia el Skill ID, que está en Endpoint o en la lista de tus skills.
`, file, domain)
	id := w.cfg.SkillID
	if id == pendingSkill {
		id = ""
	}
	id, err = w.ask("Skill ID", id, func(s string) error {
		if !reSkillID.MatchString(s) {
			return errors.New("empieza con amzn1.ask.skill.")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if id != w.cfg.SkillID {
		w.cfg.SkillID, w.cfg.AllowedUsers = id, []string{} // accounts have another id in each skill
	}
	if err := w.restart(); err != nil {
		return err
	}
	if len(w.cfg.AllowedUsers) > 0 {
		w.say("  ✓ Tu cuenta ya estaba autorizada")
		return nil
	}
	ok, err = w.need(func() (string, error) {
		if err := w.pair(); err != nil {
			return "", &missing{err.Error(), []string{"Revisa los pasos a, c y d de la consola"}}
		}
		return "Tu Echo ya está conectado", nil
	})
	if err != nil || !ok {
		return err
	}
	now, err := config.Read(w.path) // the running program added the account
	if err == nil {
		w.cfg.AllowedUsers = now.AllowedUsers
	}
	return err
}

func (w *wizard) restart() error {
	if err := config.Save(w.path, w.cfg); err != nil {
		return err
	}
	return w.start()
}

func clean(domain string) string {
	return strings.Trim(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "https://"), "/")
}

func domainOK(s string) error {
	if !reDomain.MatchString(clean(s)) {
		return errors.New("debe parecerse a mi-nombre.ngrok-free.dev")
	}
	return nil
}

// pendingSkill keeps the settings valid until there is a skill; no request can carry it.
const pendingSkill = "amzn1.ask.skill.PENDIENTE"

// cmdSkills lists what the assistant can do, or turns one thing on or off.
func cmdSkills(cfgPath string, args []string) error {
	cfg, err := config.Read(cfgPath)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		for _, s := range config.AllSkills {
			mark := "✗"
			if cfg.Has(s) {
				mark = "✓"
			}
			fmt.Printf("%s %-9s %s\n", mark, s, skillNames[s])
		}
		return nil
	}
	if len(args) != 2 || !slices.Contains(config.AllSkills, args[0]) || args[1] != "on" && args[1] != "off" {
		return fmt.Errorf("escribe, por ejemplo: edc skills youtube off (hay: %s)", strings.Join(config.AllSkills, ", "))
	}
	var on []string
	for _, s := range config.AllSkills {
		if s == args[0] && args[1] == "on" || s != args[0] && cfg.Has(s) {
			on = append(on, s)
		}
	}
	if len(on) == 0 {
		return errors.New("tiene que quedar al menos una")
	}
	cfg.Skills = on
	if err := config.Save(cfgPath, cfg); err != nil {
		return err
	}
	fmt.Println("Guardado. Para que lo tome: edc install")
	return nil
}
