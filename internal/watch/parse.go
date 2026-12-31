package watch

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/chsotelo/echo-dot-custom/internal/text"
)

// Where something is watched.
const (
	Netflix = "netflix"
	YouTube = "youtube"
)

// Action is what an order asks for.
type Action struct {
	Do    string // pause play skip volume full what episode next pick back open watch search about chat other
	N     int    // pick, about: option number; skip: seconds; volume: percent, or change when Rel
	Rel   bool   // volume: N is a change
	On    bool   // full
	Q     string // watch, search
	Alt   string // the title's other name
	Site  string // "" when it was not said
	Exact bool   // Q is a title, not a genre or a mood
	Say   string // chat
}

var numbers = map[string]int{
	"un": 1, "uno": 1, "una": 1, "primero": 1, "primera": 1, "primer": 1, "dos": 2, "segundo": 2, "segunda": 2,
	"tres": 3, "tercero": 3, "tercera": 3, "tercer": 3, "cuatro": 4, "cuarto": 4, "cuarta": 4, "cinco": 5, "quinto": 5, "quinta": 5,
	"diez": 10, "quince": 15, "veinte": 20, "treinta": 30, "media": 30, "cuarenta": 40, "cincuenta": 50, "sesenta": 60,
	"setenta": 70, "ochenta": 80, "noventa": 90, "cien": 100,
}

func number(w string) (int, bool) {
	if n, ok := numbers[w]; ok {
		return n, true
	}
	n, err := strconv.Atoi(w)
	return n, err == nil && n >= 0
}

var (
	reFiller  = regexp.MustCompile(`\b(?:por favor|oye|porfa|ahora mismo)\b`)
	rePolite  = regexp.MustCompile(`^(?:que |me |puedes |podrias |quiero que )+`)
	reOnly    = regexp.MustCompile(`^(?:(?:el|la|los|las|de|en|a|lo|eso|esto|con|viendo|netflix|youtube|you tube|peli|pelicula|serie|video|musica|cancion|reproduccion|capitulo|episodio) ?)*$`)
	rePause   = regexp.MustCompile(`^(?:pausa|pausalo|pausala|pausar|pon pausa|pon en pausa|deten|detenlo|detener|para|parale)\b ?(.*)$`)
	rePlay    = regexp.MustCompile(`^(?:sigue|siga|continua|continue|continuar|reanuda|reanudar|dale play|play|pon play|quita la pausa|despausa)\b ?(.*)$`)
	reBack    = regexp.MustCompile(`^(?:vuelve|regresa|regresame|volver) (?:a|con) (?:la |el |mi )?(?:peli|pelicula|serie|netflix)$`)
	reSkip    = regexp.MustCompile(`^(adelanta|adelantar|avanza|avanzar|retrocede|retroceder|regresa|atrasa)\b(.*)$`)
	reABit    = regexp.MustCompile(`\bun poco(?: mas)?\b`)
	reVolTo   = regexp.MustCompile(`^(?:pon |sube |baja )?(?:el )?volumen (?:al?|en) (\w+)`)
	reVolUp   = regexp.MustCompile(`^(?:sube|subele|subir|mas)\b.*\b(?:volumen|sonido)\b|^subele$`)
	reVolDown = regexp.MustCompile(`^(?:baja|bajale|bajar|menos)\b.*\b(?:volumen|sonido)\b|^bajale$`)
	reFullOn  = regexp.MustCompile(`^(?:pon(?:lo|la)? (?:en |a )?|a )?pantalla completa$`)
	reFullOff = regexp.MustCompile(`^(?:quita|sal de|salir de)(?: la)? pantalla completa$`)
	reWhat    = regexp.MustCompile(`^(?:que|cual)?\s*(?:pelicula|serie|video|cancion|estoy viendo|esta sonando|se esta viendo|estamos viendo)(?: (?:es|es esta|es esto|esta puesta|estoy viendo|esta sonando))?$`)
	reThing   = regexp.MustCompile(`^(?:pelicula|serie|video|cancion)$`)
	reEpisode = regexp.MustCompile(`^(?:pon |pasa al? |ponme )?(?:el )?(?:siguiente|proximo) (?:capitulo|episodio)$`)
	reNext    = regexp.MustCompile(`^(?:(?:pon|ponme|pasa a|cambia a|cambia de|cambia la|cambia el|cambia) ?)?(?:la |el |al )?(?:otra|otro|siguiente)?(?: ?(?:peli|pelicula|video|opcion))?$`)
	reNextKey = regexp.MustCompile(`\b(?:otra|otro|siguiente|cambia)\b`)
	rePick    = regexp.MustCompile(`^(?:pon |ponme |reproduce |elige |quiero )?(?:la|el|opcion|numero|la opcion|la numero|el numero) (?:numero )?(\w+)$`)
	reOrder   = regexp.MustCompile(`^(busca|buscar|buscame|encuentra|muestrame|pon|ponme|poner|ponga|reproduce|reproducir|quiero ver|quiero escuchar|quiero oir|ver|veamos|cambia a|cambia por|cambia la pelicula (?:a|por))\b (.+)$`)
	reSearch  = regexp.MustCompile(`^(?:busca|encuentra|muestra)`)
	reOnYT    = regexp.MustCompile(`\b(?:en|de|por) (?:youtube|you tube)\b`)
	reOnNF    = regexp.MustCompile(`\b(?:en|de|por) netflix\b`)
	reOnTV    = regexp.MustCompile(`\b(?:en|de) la (?:laptop|tele|pantalla|computadora|pc)\b`)
	reKind    = regexp.MustCompile(`^(?:una? |el |la |los |las |unos |unas |algun |alguna )?(pelicula|peliculas|peli|series|serie|documental|videos|video|canciones|cancion|musica|tutorial|trailer)\b(?: (?:de|del|sobre|llamada|llamado|que se llama)\b)?(?: |$)`)
	reFilm    = regexp.MustCompile(`^(?:peli|serie|documental)`)
	reKeep    = regexp.MustCompile(`^(?:musica|tutorial|trailer|cancion)`)
	reArticle = regexp.MustCompile(`^(?:una?|el|la|algun|alguna) `)
	reErrand  = regexp.MustCompile(`\b(?:recordatorio|alarma|temporizador|cita|evento|archivo|carpeta|correo|precio|noticias?|clima)\b`)
)

func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// Parse understands the usual phrases without a model: at once, and also when the model is
// not available. It returns nil when it is not sure that the order is about watching something.
func Parse(order string) *Action {
	s := reFiller.ReplaceAllString(text.Normalize(order), " ")
	s = squeeze(rePolite.ReplaceAllString(squeeze(s)+" ", ""))
	if s == "" {
		return nil
	}
	if m := rePause.FindStringSubmatch(s); m != nil && reOnly.MatchString(m[1]) {
		return &Action{Do: "pause"}
	}
	if m := rePlay.FindStringSubmatch(s); m != nil && reOnly.MatchString(m[1]) {
		return &Action{Do: "play"}
	}
	if reBack.MatchString(s) {
		return &Action{Do: "back"}
	}
	if m := reSkip.FindStringSubmatch(s); m != nil {
		return parseSkip(m[1], m[2])
	}
	if m := reVolTo.FindStringSubmatch(s); m != nil {
		if n, ok := number(m[1]); ok {
			return &Action{Do: "volume", N: min(100, n)}
		}
	}
	switch {
	case reVolUp.MatchString(s):
		return &Action{Do: "volume", N: 15, Rel: true}
	case reVolDown.MatchString(s):
		return &Action{Do: "volume", N: -15, Rel: true}
	case reFullOn.MatchString(s):
		return &Action{Do: "full", On: true}
	case reFullOff.MatchString(s):
		return &Action{Do: "full"}
	case reWhat.MatchString(s) && !reThing.MatchString(s):
		return &Action{Do: "what"}
	case reEpisode.MatchString(s):
		return &Action{Do: "episode"}
	case reNext.MatchString(s) && reNextKey.MatchString(s):
		return &Action{Do: "next"}
	}
	if m := rePick.FindStringSubmatch(s); m != nil {
		if n, ok := number(m[1]); ok && n >= 1 && n <= 5 {
			return &Action{Do: "pick", N: n}
		}
	}
	return parseTitle(s)
}

func parseSkip(verb, rest string) *Action {
	sign := -1
	if strings.HasPrefix(verb, "adel") || strings.HasPrefix(verb, "avan") {
		sign = 1
	}
	w := strings.Fields(reABit.ReplaceAllString(rest, " "))
	for i, x := range w {
		n, ok := number(x)
		if !ok {
			continue
		}
		unit := 1
		if i+1 < len(w) {
			switch strings.TrimSuffix(w[i+1], "s") {
			case "segundo":
			case "minuto":
				unit = 60
			case "hora":
				unit = 3600
			default:
				return nil
			}
		}
		return &Action{Do: "skip", N: sign * n * unit}
	}
	if reOnly.MatchString(strings.Join(w, " ")) {
		return &Action{Do: "skip", N: sign * 30}
	}
	return nil
}

func parseTitle(s string) *Action {
	m := reOrder.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	do, q, site := "watch", m[2], ""
	if reSearch.MatchString(m[1]) {
		do = "search"
	}
	switch {
	case reOnYT.MatchString(q):
		site = YouTube
	case reOnNF.MatchString(q):
		site = Netflix
	}
	q = reOnTV.ReplaceAllString(reOnNF.ReplaceAllString(reOnYT.ReplaceAllString(q, " "), " "), " ")
	q = squeeze(q)
	k := reKind.FindStringSubmatch(q) // a kind word strips the filler and tells where to look
	known := site != "" || k != nil
	if k != nil {
		if site == "" {
			site = YouTube
			if reFilm.MatchString(k[1]) {
				site = Netflix
			}
		}
		if rest := strings.TrimSpace(q[len(k[0]):]); reKeep.MatchString(k[1]) || rest == "" {
			q = reArticle.ReplaceAllString(q, "")
		} else {
			q = rest
		}
	}
	if q == YouTube || q == Netflix {
		return &Action{Do: "open", Site: q}
	}
	if q == "" {
		return &Action{Do: "open", Site: site}
	}
	// "busca X" with no hint could be anything (a web search, a reminder): leave it to Claude.
	if !known && (do == "search" || reErrand.MatchString(q)) {
		return nil
	}
	return &Action{Do: do, Q: q, Site: site}
}

var stop = map[string]bool{"el": true, "la": true, "los": true, "las": true, "de": true, "del": true, "the": true, "a": true, "of": true, "y": true, "and": true, "en": true}

// Score says, from 0 to 1, how well a title answers what was said; the speaker may misspell it.
func Score(q, title string) float64 {
	a, b := text.Normalize(q), text.Normalize(title)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	words := func(s string) (out []string) {
		for _, w := range strings.Fields(s) {
			if !stop[w] {
				out = append(out, w)
			}
		}
		return out
	}
	near := func(x, y string) bool {
		if x == y {
			return true
		}
		slack := 1
		if max(len(x), len(y)) > 6 {
			slack = 2
		}
		return min(len(x), len(y)) > 3 && distance(x, y) <= slack
	}
	A, B := words(a), words(b)
	hits := 0
	for _, x := range A {
		for _, y := range B {
			if near(x, y) {
				hits++
				break
			}
		}
	}
	var byWord float64
	if len(A) > 0 {
		byWord = float64(hits) / float64(len(A)) * (0.75 + 0.25*min(1, float64(len(A))/float64(max(1, len(B)))))
	}
	whole := 1 - float64(distance(a, b))/float64(max(len(a), len(b)))
	return min(0.99, max(whole, byWord))
}

func distance(a, b string) int {
	p := make([]int, len(b)+1)
	for j := range p {
		p[j] = j
	}
	for i := 1; i <= len(a); i++ {
		c := make([]int, len(b)+1)
		c[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			c[j] = min(p[j]+1, c[j-1]+1, p[j-1]+cost)
		}
		p = c
	}
	return p[len(b)]
}
