package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/jobs"
)

type watcher func(string) (string, bool, error)

func (w watcher) Handle(_ context.Context, o string) (string, bool, error) { return w(o) }

func TestWatchThenClaude(t *testing.T) {
	st, err := jobs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{Jobs: st, Cfg: &config.Config{Name: "Nina", Claude: config.Claude{Bin: "claude", TimeoutMin: 1, SyncWaitSec: 2}}}
	c.Run = func(_ context.Context, argv []string, _ string, _ time.Duration) (string, error) {
		return "Claude: " + argv[2], nil
	}
	c.Watcher = watcher(func(o string) (string, bool, error) {
		switch o {
		case "pon Bumblebee":
			return "Pongo Bumblebee.", true, nil
		case "busca una de terror":
			return "Hay dos. ¿Cuál pongo?", true, nil
		case "pon algo":
			return "No pude hacerlo.", true, errors.New("boom")
		}
		return "", false, nil
	})
	for _, tc := range []struct {
		say, want string
		end       bool
	}{
		{"Nina, pon Bumblebee", "Pongo Bumblebee.", true},
		{"busca una de terror", "Hay dos. ¿Cuál pongo?", false},
		{"busca vuelos; rm -rf x", "Claude: busca vuelos; rm -rf x", false},
		{"pon algo", "No pude hacerlo.", true},
		{"nina", "Dime.", false},
	} {
		if got := c.Handle(tc.say); got.Speech != tc.want || got.End != tc.end {
			t.Errorf("%q -> %+v, want %q end=%v", tc.say, got, tc.want, tc.end)
		}
	}
}

func TestSkillsTurnedOff(t *testing.T) {
	st, err := jobs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{Jobs: st, Cfg: &config.Config{Name: "Nina", Skills: []string{config.SkillYouTube},
		Commands: []config.Command{{Name: "off", Phrases: []string{"apaga la luz"}, Run: []string{"luz"}}},
		Claude:   config.Claude{Bin: "claude", TimeoutMin: 1, SyncWaitSec: 2}}}
	c.Run = func(_ context.Context, argv []string, _ string, _ time.Duration) (string, error) {
		t.Errorf("ran %q", argv)
		return "", nil
	}
	for _, order := range []string{"apaga la luz", "cuánto es dos más dos"} {
		if got := c.Handle(order); got.Speech != "Eso no lo tengo activado." {
			t.Errorf("%q -> %q", order, got.Speech)
		}
	}
}
