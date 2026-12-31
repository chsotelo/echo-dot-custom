package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/browser"
)

// missing is something that is not there, and how to get it.
type missing struct {
	what string
	fix  []string
}

func (m *missing) Error() string { return m.what }

// byOS picks the instructions for this system.
func byOS(linux, mac, windows string) string {
	switch runtime.GOOS {
	case "darwin":
		return mac
	case "windows":
		return windows
	}
	return linux
}

func output(ctx context.Context, argv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, argv[0], argv[1:]...).CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

// lookup finds a program in PATH or where its installer usually leaves it, since a terminal
// that is already open does not see a new PATH.
func lookup(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return filepath.Abs(p)
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin", "/snap/bin"} {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

func detectClaude(ctx context.Context, bin string) (path, detail string, err error) {
	if bin == "" {
		bin = "claude"
	}
	path, err = lookup(bin)
	if err != nil {
		return "", "", &missing{"Claude Code no está instalado", []string{
			byOS("curl -fsSL https://claude.ai/install.sh | bash", "curl -fsSL https://claude.ai/install.sh | bash", "irm https://claude.ai/install.ps1 | iex"),
			"Más formas: https://claude.com/claude-code"}}
	}
	v, err := output(ctx, path, "--version")
	if err != nil {
		return "", "", &missing{"Claude Code está instalado, pero no arranca: " + v, []string{path + " --version"}}
	}
	v = strings.Fields(v + " ?")[0]
	out, err := output(ctx, path, "auth", "status")
	var s struct {
		In *bool `json:"loggedIn"`
	}
	if json.Unmarshal([]byte(out), &s) == nil && s.In != nil && !*s.In {
		return path, "", &missing{"Claude Code no tiene una sesión iniciada", []string{"claude auth login"}}
	}
	if err != nil || s.In == nil { // a version that cannot tell
		return path, v, nil
	}
	return path, v + ", con sesión iniciada", nil
}

func detectBrowser(preferred string) (string, error) {
	p, err := browser.Find(preferred)
	if err != nil {
		return "", &missing{"No encontré Brave, Chrome ni Edge", []string{"Instala uno: https://brave.com/download", "Si ya lo tienes, pon su ruta en watch.browser"}}
	}
	return p, nil
}

func detectNgrok(ctx context.Context) (string, error) {
	p, err := lookup("ngrok")
	if err != nil {
		return "", &missing{"ngrok no está instalado (conecta a Alexa con tu computadora)", []string{
			byOS("Sigue los pasos de https://ngrok.com/download", "brew install ngrok", "winget install ngrok.ngrok"),
			"Crea una cuenta gratis: https://dashboard.ngrok.com/signup"}}
	}
	if _, err := output(ctx, p, "config", "check"); err != nil {
		return p, &missing{"ngrok no está conectado con tu cuenta", []string{
			"Copia tu clave de https://dashboard.ngrok.com/get-started/your-authtoken",
			"ngrok config add-authtoken TU_CLAVE"}}
	}
	return p, nil
}

func tunnelDomain(argv []string) string {
	for _, a := range argv {
		if d, ok := strings.CutPrefix(a, "--url="); ok {
			return strings.TrimPrefix(d, "https://")
		}
	}
	return ""
}

// tunnelWorks asks this same program for its health, going out to the internet and back.
func tunnelWorks(ctx context.Context, domain string) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+domain+"/healthz", nil)
	if err != nil {
		return err
	}
	req.Header.Set("ngrok-skip-browser-warning", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return &missing{fmt.Sprintf("https://%s no responde", domain), []string{"Revisa que el dominio sea el tuyo: https://dashboard.ngrok.com/domains"}}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &missing{fmt.Sprintf("https://%s responde %s", domain, resp.Status), []string{
			"Revisa que el dominio sea el tuyo: https://dashboard.ngrok.com/domains", "Y que el programa esté encendido: edc install"}}
	}
	return nil
}

type place struct{ country, accent string }

var places = map[string]place{
	"AR": {"Argentina", "español argentino"}, "BO": {"Bolivia", "español boliviano"}, "CL": {"Chile", "español chileno"},
	"CO": {"Colombia", "español colombiano"}, "CR": {"Costa Rica", "español costarricense"}, "DO": {"República Dominicana", "español dominicano"},
	"EC": {"Ecuador", "español ecuatoriano"}, "ES": {"España", "español de España"}, "GT": {"Guatemala", "español guatemalteco"},
	"HN": {"Honduras", "español hondureño"}, "MX": {"México", "español mexicano"}, "NI": {"Nicaragua", "español nicaragüense"},
	"PA": {"Panamá", "español panameño"}, "PE": {"Perú", "español peruano"}, "PY": {"Paraguay", "español paraguayo"},
	"SV": {"El Salvador", "español salvadoreño"}, "UY": {"Uruguay", "español uruguayo"}, "VE": {"Venezuela", "español venezolano"},
}

func accentOf(country string) string {
	if p, ok := places[country]; ok {
		return p.accent
	}
	return "español latino"
}

var zones = map[string]string{
	"Buenos_Aires": "AR", "Cordoba": "AR", "La_Paz": "BO", "Santiago": "CL", "Bogota": "CO", "Costa_Rica": "CR", "Santo_Domingo": "DO",
	"Guayaquil": "EC", "Madrid": "ES", "Canary": "ES", "Guatemala": "GT", "Tegucigalpa": "HN", "Mexico_City": "MX", "Monterrey": "MX",
	"Tijuana": "MX", "Cancun": "MX", "Hermosillo": "MX", "Managua": "NI", "Panama": "PA", "Lima": "PE", "Asuncion": "PY",
	"El_Salvador": "SV", "Montevideo": "UY", "Caracas": "VE",
}

// guessCountry goes by the time zone, which says where the person is; the language of the
// system often does not.
func guessCountry() string {
	zone := os.Getenv("TZ")
	if zone == "" {
		zone, _ = os.Readlink("/etc/localtime")
	}
	return zones[zone[strings.LastIndex(zone, "/")+1:]]
}

// explain prints a problem and what to do about it.
func explain(err error) string {
	var m *missing
	if !errors.As(err, &m) {
		return err.Error()
	}
	return m.what + "\n      → " + strings.Join(m.fix, "\n      → ")
}
