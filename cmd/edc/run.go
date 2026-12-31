package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/alexa"
	"github.com/chsotelo/echo-dot-custom/internal/browser"
	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/control"
	"github.com/chsotelo/echo-dot-custom/internal/core"
	"github.com/chsotelo/echo-dot-custom/internal/devtools"
	"github.com/chsotelo/echo-dot-custom/internal/jobs"
	"github.com/chsotelo/echo-dot-custom/internal/mcp"
	"github.com/chsotelo/echo-dot-custom/internal/notify"
	"github.com/chsotelo/echo-dot-custom/internal/runner"
	"github.com/chsotelo/echo-dot-custom/internal/server"
	"github.com/chsotelo/echo-dot-custom/internal/service"
	"github.com/chsotelo/echo-dot-custom/internal/skill"
	"github.com/chsotelo/echo-dot-custom/internal/tunnel"
	"github.com/chsotelo/echo-dot-custom/internal/watch"
)

func newCore(cfg *config.Config, logger *log.Logger) (*core.Core, error) {
	st, err := jobs.Open(cfg.StateDir)
	if err != nil {
		return nil, err
	}
	return &core.Core{Cfg: cfg, Jobs: st, Log: logger}, nil
}

func notifier(cfg *config.Config, owner func() string) notify.Announcer {
	if m := cfg.Messaging; m.ClientID != "" && m.ClientSecret != "" {
		return &notify.AlexaReminder{
			Messenger: &alexa.Messenger{ClientID: m.ClientID, ClientSecret: m.ClientSecret, APIEndpoint: m.APIEndpoint},
			UserID:    owner,
		}
	}
	if n := cfg.Notify; n.VoiceMonkeyToken != "" && n.Device != "" {
		return &notify.VoiceMonkey{Token: n.VoiceMonkeyToken, Device: n.Device, Language: n.Language}
	}
	return nil
}

func newEngine(cfg *config.Config, logf func(string, ...any)) *watch.Engine {
	w := cfg.Watch
	e := &watch.Engine{
		Browser: &devtools.Client{Port: w.BrowserPort},
		Brain:   &watch.Brain{Bin: cfg.Claude.Bin, Model: w.Model, Name: cfg.Name, Accent: w.Accent, Dir: filepath.Join(cfg.StateDir, "brain")},
		Profile: w.Profile, Country: w.Country, Sites: sites(cfg),
		Path: filepath.Join(cfg.StateDir, "watch.json"),
		Logf: logf,
	}
	if argv := w.OnPlay; len(argv) > 0 {
		e.OnPlay = func(ctx context.Context) error {
			out, err := runner.Run(ctx, argv, "", 15*time.Second)
			if err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		}
	}
	e.Open()
	return e
}

// sites are the places to watch things that are turned on.
func sites(cfg *config.Config) (out []string) {
	if cfg.Has(config.SkillNetflix) {
		out = append(out, watch.Netflix)
	}
	if cfg.Has(config.SkillYouTube) {
		out = append(out, watch.YouTube)
	}
	return out
}

func cmdServe(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)
	alexa.Voice = cfg.Voice
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	c, err := newCore(cfg, logger)
	if err != nil {
		return err
	}
	if cfg.SkipVerify {
		logger.Print("WARNING: skip_verify is on; anyone who reaches this port can run commands")
	}
	srv := &server.Server{Core: c, Verifier: &alexa.Verifier{}, Log: logger}
	srv.Pair = func(uid string) error {
		return config.Edit(cfgPath, func(f *config.Config) { f.AllowedUsers = append(f.AllowedUsers, uid) })
	}
	c.Notifier = notifier(cfg, srv.Owner)
	if srv.Owner() == "" {
		logger.Print("no account is allowed yet: run \"edc pair\"")
	}
	var engine *watch.Engine
	if len(sites(cfg)) > 0 {
		engine = newEngine(cfg, logger.Printf)
		defer engine.Close()
		c.Watcher = engine
	}

	l, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if err := control.Serve(ctx, control.Path(cfg.StateDir), func(r control.Request) control.Response { return handle(srv, r) }); err != nil {
		l.Close()
		return err
	}
	if len(cfg.Tunnel) > 0 {
		go tunnel.Keep(ctx, cfg.Tunnel, logger.Printf)
	}
	if engine != nil {
		go func() {
			if !engine.Warm() {
				logger.Print("the model did not answer; only the usual phrases will work (try: edc doctor)")
			}
			engine.Prefetch()
		}()
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	logger.Printf("edc %s listening on http://%s/alexa", buildVersion(), cfg.Listen)
	if err := hs.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

const pairFor = 3 * time.Minute

// handle answers the command line.
func handle(srv *server.Server, r control.Request) control.Response {
	switch r.Op {
	case "pair":
		srv.OpenPairing(pairFor)
		return control.Response{Text: "ok"}
	case "announce":
		n := srv.Core.Notifier
		if n == nil {
			return control.Response{Error: "no hay avisos configurados (messaging)"}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := n.Announce(ctx, r.Text); err != nil {
			return control.Response{Error: err.Error()}
		}
		return control.Response{Text: "enviado"}
	case "say":
		if r.Yes != "" {
			if cmd := srv.Core.Cfg.Find(r.Yes); cmd != nil {
				return control.Response{Text: srv.Core.Do(cmd).Speech}
			}
			return control.Response{Error: "comando desconocido"}
		}
		rep := srv.Core.Handle(r.Text)
		out := control.Response{Text: rep.Speech}
		if rep.Confirm != nil {
			out.Confirm = rep.Confirm.Name
		}
		return out
	}
	return control.Response{Error: "unknown request " + r.Op}
}

func ask(cfgPath string, r control.Request) (control.Response, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return control.Response{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return control.Call(ctx, control.Path(cfg.StateDir), r)
}

func cmdSay(cfgPath string, args []string) error {
	order := strings.TrimSpace(strings.Join(args, " "))
	if order == "" {
		return errors.New(`escribe la orden: edc say "pon una de terror"`)
	}
	r, err := ask(cfgPath, control.Request{Op: "say", Text: order})
	if err != nil {
		return err
	}
	fmt.Println(r.Text)
	if r.Confirm == "" {
		return nil
	}
	fmt.Print("[sí/no] ")
	a, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if !yes(a, false) {
		fmt.Println("Cancelado.")
		return nil
	}
	if r, err = ask(cfgPath, control.Request{Op: "say", Yes: r.Confirm}); err == nil {
		fmt.Println(r.Text)
	}
	return err
}

func yes(answer string, byDefault bool) bool {
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "" {
		return byDefault
	}
	return strings.HasPrefix(a, "s") || strings.HasPrefix(a, "y")
}

func cmdPair(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if _, err := ask(cfgPath, control.Request{Op: "pair"}); err != nil {
		return err
	}
	fmt.Printf("Tienes %.0f minutos. Dile a tu Echo: \"Alexa, abre %s\".\n", pairFor.Minutes(), strings.ToLower(cfg.Name))
	n := len(cfg.AllowedUsers)
	for end := time.Now().Add(pairFor); time.Now().Before(end); time.Sleep(time.Second) {
		if now, err := config.Load(cfgPath); err == nil && len(now.AllowedUsers) > n {
			fmt.Println("Listo: tu cuenta ya puede dar órdenes.")
			return nil
		}
	}
	return errors.New("nadie llamó en ese tiempo")
}

func cmdAnnounce(cfgPath string, args []string) error {
	r, err := ask(cfgPath, control.Request{Op: "announce", Text: strings.Join(args, " ")})
	if err == nil {
		fmt.Println(r.Text)
	}
	return err
}

func cmdJobs(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	c, err := newCore(cfg, nil)
	if err != nil {
		return err
	}
	for _, j := range c.Jobs.List() {
		fmt.Printf("%s  %-8s %s\n    %s\n", j.Started.Format("01-02 15:04"), j.Status, j.Prompt, j.Result)
	}
	return nil
}

func cmdMCP(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	c, err := newCore(cfg, log.New(os.Stderr, "edc: ", 0))
	if err != nil {
		return err
	}
	order := func(ctx context.Context, text string) (string, error) {
		r, err := control.Call(ctx, control.Path(cfg.StateDir), control.Request{Op: "say", Text: text})
		return r.Text, err
	}
	return (&mcp.Server{Core: c, Version: buildVersion(), Order: order}).Serve(context.Background(), os.Stdin, os.Stdout)
}

func cmdSkill(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	b, err := skill.Model(cfg.Name)
	if err == nil {
		fmt.Println(string(b))
	}
	return err
}

func profileDir() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "echo-dot-custom", "browser"), err
}

func cmdBrowser(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := &devtools.Client{Port: cfg.Watch.BrowserPort}
	if client.Connect(ctx) == nil {
		return nil
	}
	exe, err := detectBrowser(cfg.Watch.Browser)
	if err != nil {
		return err
	}
	dir, err := profileDir()
	if err != nil {
		return err
	}
	if err := browser.Start(exe, cfg.Watch.BrowserPort, dir); err != nil {
		return err
	}
	for client.Connect(ctx) != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("abrí %s, pero no responde en el puerto %d", exe, cfg.Watch.BrowserPort)
		}
		time.Sleep(300 * time.Millisecond)
	}
	fmt.Println("Navegador abierto.")
	return nil
}

func unit(cfgPath string) (service.Unit, error) {
	exe, err := os.Executable()
	if err != nil {
		return service.Unit{}, err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return service.Unit{}, err
	}
	abs, err := filepath.Abs(cfgPath)
	return service.Unit{Exe: exe, Config: abs, Path: os.Getenv("PATH"), Log: filepath.Join(cfg.StateDir, "echo-dot-custom.log")}, err
}

func cmdInstall(cfgPath string, _ []string) error {
	u, err := unit(cfgPath)
	if err != nil {
		return err
	}
	if err := u.Install(); err != nil {
		return err
	}
	fmt.Println("Listo: quedó encendido y arrancará con tu sesión.")
	return nil
}

func cmdUninstall(cfgPath string, _ []string) error {
	if err := (service.Unit{}).Uninstall(); err != nil {
		return err
	}
	fmt.Println("Ya no arranca solo. Tu configuración sigue en", cfgPath)
	return nil
}
