package watch

import "testing"

func TestParse(t *testing.T) {
	for order, want := range map[string]*Action{
		"pausa":                          {Do: "pause"},
		"pausa la película":              {Do: "pause"},
		"pausa el deploy":                nil,
		"para":                           {Do: "pause"},
		"continúa":                       {Do: "play"},
		"sigue con el informe":           nil,
		"adelanta 5 minutos":             {Do: "skip", N: 300},
		"retrocede treinta segundos":     {Do: "skip", N: -30},
		"adelanta un poco":               {Do: "skip", N: 30},
		"adelanta la reunión":            nil,
		"adelanta la reunión 2 días":     nil,
		"sube el volumen":                {Do: "volume", N: 15, Rel: true},
		"bájale":                         {Do: "volume", N: -15, Rel: true},
		"volumen al 40":                  {Do: "volume", N: 40},
		"pon el volumen al cincuenta":    {Do: "volume", N: 50},
		"pon Interestelar":               {Do: "watch", Q: "interestelar"},
		"ponme la película El Hoyo":      {Do: "watch", Q: "el hoyo", Site: Netflix},
		"pon videos de gatos":            {Do: "watch", Q: "gatos", Site: YouTube},
		"pon música para dormir":         {Do: "watch", Q: "musica para dormir", Site: YouTube},
		"busca una película de robots":   {Do: "search", Q: "robots", Site: Netflix},
		"busca Dross en YouTube":         {Do: "search", Q: "dross", Site: YouTube},
		"busca vuelos a Cusco":           nil,
		"pon un recordatorio mañana":     nil,
		"la dos":                         {Do: "pick", N: 2},
		"pon la segunda":                 {Do: "pick", N: 2},
		"el número tres":                 {Do: "pick", N: 3},
		"pon otra":                       {Do: "next"},
		"cambia de película":             {Do: "next"},
		"siguiente capítulo":             {Do: "episode"},
		"cambia a Bumblebee":             {Do: "watch", Q: "bumblebee"},
		"vuelve a la película":           {Do: "back"},
		"pantalla completa":              {Do: "full", On: true},
		"quita la pantalla completa":     {Do: "full"},
		"qué estoy viendo":               {Do: "what"},
		"qué película es":                {Do: "what"},
		"cómo están las máquinas":        nil,
		"prende la pc":                   nil,
		"abre youtube":                   nil,
		"pon youtube":                    {Do: "open", Site: YouTube},
		"por favor ponme la peli El Rey": {Do: "watch", Q: "el rey", Site: Netflix},
		"":                               nil,
	} {
		got := Parse(order)
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("Parse(%q) = %+v, want %+v", order, got, want)
		}
	}
}

func TestScore(t *testing.T) {
	for _, tc := range []struct {
		q, title string
		lo, hi   float64
	}{
		{"bumblebee", "Bumblebee", 1, 1},
		{"interestelar", "Interstellar", 0.6, 0.99},
		{"el hoyo", "El hoyo 2", 0.6, 0.99},
		{"titanic", "Bumblebee", 0, 0.4},
		{"", "Bumblebee", 0, 0},
	} {
		if s := Score(tc.q, tc.title); s < tc.lo || s > tc.hi {
			t.Errorf("Score(%q, %q) = %.2f, want %.2f-%.2f", tc.q, tc.title, s, tc.lo, tc.hi)
		}
	}
}
