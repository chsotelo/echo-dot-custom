package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/control"
	"github.com/chsotelo/echo-dot-custom/internal/devtools"
	"github.com/chsotelo/echo-dot-custom/internal/watch"
)

func cmdDoctor(cfgPath string, _ []string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	failed := 0
	for _, check := range checks(cfg, cfgPath) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		detail, err := check(ctx)
		cancel()
		if err != nil {
			failed++
			fmt.Printf("  ✗ %s\n", explain(err))
			continue
		}
		fmt.Printf("  ✓ %s\n", detail)
	}
	if failed > 0 {
		return fmt.Errorf("por arreglar: %d", failed)
	}
	fmt.Println("  Todo listo.")
	return nil
}

// checks looks only at what this configuration uses.
func checks(cfg *config.Config, cfgPath string) []func(context.Context) (string, error) {
	list := []func(context.Context) (string, error){
		func(context.Context) (string, error) {
			i, err := os.Stat(cfgPath)
			if err != nil {
				return "", err
			}
			if runtime.GOOS != "windows" && i.Mode().Perm()&0o077 != 0 {
				return "", &missing{"Otras personas de esta computadora pueden leer tu configuración", []string{"chmod 600 " + cfgPath}}
			}
			return "Configuración: " + cfgPath, nil
		},
		func(ctx context.Context) (string, error) {
			_, detail, err := detectClaude(ctx, cfg.Claude.Bin)
			return "Claude Code " + detail, err
		},
	}
	if len(sites(cfg)) > 0 {
		list = append(list, func(ctx context.Context) (string, error) { return browserCheck(ctx, cfg) })
	}
	list = append(list, func(ctx context.Context) (string, error) {
		// An unknown request is answered with an error, which is all we need to know.
		if _, err := control.Call(ctx, control.Path(cfg.StateDir), control.Request{Op: "ping"}); errors.Is(err, control.ErrNotRunning) {
			return "", &missing{"El programa está apagado", []string{"edc install"}}
		}
		return cfg.Name + " responde", nil
	})
	if cfg.SkillID == pendingSkill && len(cfg.Tunnel) == 0 {
		return append(list, func(context.Context) (string, error) {
			return "Sin Echo: le das órdenes con edc say (para conectarlo: edc setup)", nil
		})
	}
	return append(list,
		func(ctx context.Context) (string, error) {
			domain := tunnelDomain(cfg.Tunnel)
			if domain == "" {
				return "Túnel: usas el tuyo, no lo pude revisar", nil
			}
			if err := tunnelWorks(ctx, domain); err != nil {
				return "", err
			}
			return "Túnel: https://" + domain + "/alexa", nil
		},
		func(context.Context) (string, error) {
			switch {
			case cfg.SkillID == pendingSkill:
				return "", &missing{"Falta tu skill de Alexa", []string{"edc setup"}}
			case len(cfg.AllowedUsers) == 0:
				return "", &missing{"Tu cuenta de Alexa todavía no está autorizada", []string{"edc pair"}}
			}
			return "Alexa: skill y cuenta configuradas", nil
		})
}

func browserCheck(ctx context.Context, cfg *config.Config) (string, error) {
	c := &devtools.Client{Port: cfg.Watch.BrowserPort}
	defer c.Close()
	if c.Connect(ctx) != nil {
		return "", &missing{"El navegador está cerrado", []string{"edc browser"}}
	}
	if !cfg.Has(config.SkillNetflix) {
		return "Navegador abierto", nil
	}
	list, err := watch.Profiles(ctx, c)
	if errors.Is(err, watch.ErrSignedOut) {
		return "", &missing{"Netflix no tiene una sesión iniciada", []string{"Entra con tu cuenta en el navegador que abre edc browser"}}
	}
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(list, func(p watch.Profile) bool { return p.Name == cfg.Watch.Profile })
	switch {
	case i < 0:
		return "", &missing{fmt.Sprintf("Netflix no tiene un perfil llamado %q", cfg.Watch.Profile), []string{"Elígelo con: edc setup"}}
	case list[i].Locked:
		return "", &missing{fmt.Sprintf("El perfil %q pide PIN", cfg.Watch.Profile), []string{"Elige otro con: edc setup"}}
	}
	return "Navegador abierto, Netflix con el perfil " + cfg.Watch.Profile, nil
}
