package text

import "testing"

func TestCaller(t *testing.T) {
	c := NewCaller("Sofía", "Zofia")
	for in, want := range map[string]string{
		"sofia pon una película":               "pon una película",
		"Sofía, ponme una de terror":           "ponme una de terror",
		"oye sofía pausa":                      "pausa",
		"pausa Sofia":                          "pausa",
		"zofia la segunda":                     "la segunda",
		"Sofía":                                "",
		"sofías tiene una serie":               "sofías tiene una serie",
		"mándale un correo a Sofía":            "mándale un correo a Sofía",
		"Sofía mándale un correo a Sofía":      "mándale un correo a Sofía",
		"pon la peli del señor de los anillos": "pon la peli del señor de los anillos",
	} {
		if got := c.Strip(in); got != want {
			t.Errorf("Strip(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NewCaller("Mi Butaca").Strip("mi butaca, pausa"); got != "pausa" {
		t.Errorf("two words: %q", got)
	}
	if got := NewCaller("").Strip(" pausa "); got != "pausa" {
		t.Errorf("no name: %q", got)
	}
}
