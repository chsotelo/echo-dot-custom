package main

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/watch"
)

// newWizard answers with the given lines, on a computer where everything is in place.
func newWizard(t *testing.T, path string, answers ...string) (*wizard, *strings.Builder) {
	t.Helper()
	t.Setenv("TZ", "America/Lima")
	cfg, err := config.Read(path)
	if err != nil {
		cfg = newConfig()
	}
	out := &strings.Builder{}
	ok := func() error { return nil }
	w := &wizard{in: bufio.NewScanner(strings.NewReader(strings.Join(answers, "\n") + "\n")), out: out, path: path, cfg: cfg,
		claude:  func(string) (string, string, error) { return "/bin/claude", "2.1", nil },
		browser: func(string) (string, error) { return "/bin/brave", nil },
		ngrok:   func() (string, error) { return "/bin/ngrok", nil },
		open:    ok, start: ok, doctor: ok,
		profiles: func() ([]watch.Profile, error) {
			return []watch.Profile{{Name: "Papá", Locked: true}, {Name: "Ana"}, {Name: "Luis"}}, nil
		},
		reach: func(string) error { return nil },
		pair: func() error {
			return config.Edit(path, func(c *config.Config) { c.AllowedUsers = append(c.AllowedUsers, "u1") })
		},
	}
	return w, out
}

const skillID = "amzn1.ask.skill.0a1b-2c"

func TestSetupFromNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	w, out := newWizard(t, path,
		"Alexa", "R2D2", "Coco", // two names Alexa would not take
		"", "4", // Peru, by the time zone; Miguel
		"", "", "n", "n", // no commands, no Claude
		"2", // Luis: the locked one is not offered
		"",
		"", "https://malo", "https://mi-casa.ngrok-free.dev/", "xx", skillID)
	if err := w.run(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Coco" || got.Voice != "Miguel" || got.Watch.Country != "PE" || got.Watch.Accent != "español peruano" ||
		got.Watch.Profile != "Luis" || !slices.Equal(got.Skills, []string{"netflix", "youtube"}) ||
		tunnelDomain(got.Tunnel) != "mi-casa.ngrok-free.dev" || got.SkillID != skillID || !got.Allowed("u1") || got.Claude.Bin != "/bin/claude" {
		t.Errorf("%+v", got)
	}
	if !strings.Contains(out.String(), "Con PIN, no se pueden usar: Papá") {
		t.Error("did not warn about the locked profile")
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "alexa-skill.json")); !strings.Contains(string(b), `"coco"`) {
		t.Error("the skill does not carry the chosen name")
	}
	if i, _ := os.Stat(path); runtime.GOOS != "windows" && i.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", i.Mode())
	}

	// Again, only pressing Enter: nothing changes.
	before, _ := os.ReadFile(path)
	w, out = newWizard(t, path, make([]string, 14)...)
	w.pair = func() error { t.Error("paired again"); return nil }
	if err := w.run(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("changed by pressing Enter:\n%s\n%s", before, after)
	}
}

func TestSetupLooksAgainForWhatIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	w, out := newWizard(t, path, "", "Nina", "", "", "", "", "", "", "", "1", "n", "n")
	tries := 0
	w.claude = func(string) (string, string, error) {
		if tries++; tries == 1 {
			return "", "", &missing{"Claude Code no está instalado", []string{"curl algo"}}
		}
		return "/bin/claude", "2.1", nil
	}
	signedIn := false
	profiles := w.profiles
	w.profiles = func() ([]watch.Profile, error) {
		if !signedIn {
			signedIn = true
			return nil, watch.ErrSignedOut
		}
		return profiles()
	}
	if err := w.run(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"→ curl algo", "Falta entrar a Netflix", "✓ Claude Code 2.1", "✓ Tu cuenta de Netflix está abierta"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if c, err := config.Load(path); err != nil || c.Watch.Profile != "Ana" || len(c.Tunnel) != 0 {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestSetupKeepsWhatWasAnswered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	w, _ := newWizard(t, path, "Coco", "MX", "1")
	if err := w.run(); !errors.Is(err, errStopped) {
		t.Fatalf("err = %v", err)
	}
	if c, err := config.Read(path); err != nil || c.Name != "Coco" || c.Watch.Accent != "español mexicano" {
		t.Errorf("%+v, %v", c, err)
	}
}

func TestSkillsCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := config.Save(path, newConfig()); err != nil {
		t.Fatal(err)
	}
	if err := cmdSkills(path, []string{"youtube", "off"}); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil || c.Has("youtube") || !c.Has("netflix") || !c.Has("claude") {
		t.Errorf("%+v, %v", c.Skills, err)
	}
	if err := cmdSkills(path, []string{"radio", "on"}); err == nil {
		t.Error("took an unknown skill")
	}
}
