package router

import (
	"testing"

	"github.com/chsotelo/echo-dot-custom/internal/config"
)

var cmds = []config.Command{
	{Name: "pause", Phrases: []string{"pausa"}},
	{Name: "pause_netflix", Phrases: []string{"pausa netflix", "pausa la película"}},
	{Name: "wake_pc", Phrases: []string{"prende la pc", "enciende la pc"}},
}

func TestFind(t *testing.T) {
	cases := map[string]string{
		"prende la PC":                 "wake_pc",
		"que prenda la pc":             "",
		"Enciende la PC por favor":     "wake_pc",
		"pausa":                        "pause",
		"pausa Netflix":                "pause_netflix",
		"pausa la película":            "pause_netflix",
		"PAUSA LA PELICULA YA":         "pause_netflix",
		"escribe un poema sobre la pc": "",
		"":                             "",
	}
	for in, want := range cases {
		got := ""
		if c := Find(cmds, in); c != nil {
			got = c.Name
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
