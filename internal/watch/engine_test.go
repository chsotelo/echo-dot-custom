package watch

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/devtools"
)

// tvBrowser is a browser where every page plays at once.
type tvBrowser struct {
	mu     sync.Mutex
	tabs   []devtools.Tab
	opened []string // URLs, in order
	ran    []string
	at     float64
	gate   int
	down   bool
	titles [][2]string
}

func (b *tvBrowser) Connect(context.Context) error { return nil }
func (b *tvBrowser) Tabs(context.Context) ([]devtools.Tab, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.down {
		return nil, devtools.ErrClosed
	}
	return append([]devtools.Tab{}, b.tabs...), nil
}
func (b *tvBrowser) Eval(_ context.Context, _, expr string, out any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ran = append(b.ran, expr)
	switch o := out.(type) {
	case *Info:
		b.at++
		*o = Info{Title: "Bumblebee", About: "Un robot se esconde.", At: b.at, Left: 75}
	case *int:
		*o = 40
		if strings.Contains(expr, "viendo") {
			*o = b.gate
		}
	case *bool:
		*o = true
	case *[][2]string:
		*o = b.titles
	}
	return nil
}
func (b *tvBrowser) Navigate(_ context.Context, tab, url string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, url)
	for i := range b.tabs {
		if b.tabs[i].ID == tab {
			b.tabs[i].URL = url
		}
	}
	return nil
}
func (b *tvBrowser) Open(_ context.Context, url string, _ bool) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := fmt.Sprintf("t%d", len(b.tabs)+1)
	b.tabs = append(b.tabs, devtools.Tab{ID: id, URL: url})
	b.opened = append(b.opened, url)
	return id, nil
}
func (b *tvBrowser) Activate(context.Context, string) error         { return nil }
func (b *tvBrowser) Fullscreen(context.Context, string, bool) error { return nil }
func (b *tvBrowser) last() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.opened) == 0 {
		return ""
	}
	return b.opened[len(b.opened)-1]
}

// script answers in order; nil means that the model did not answer.
type script struct {
	answers []map[string]any
	asked   []string
}

func (s *script) Ask(_ context.Context, msg string, _ time.Duration) map[string]any {
	s.asked = append(s.asked, msg)
	if len(s.answers) == 0 {
		return nil
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	return a
}
func (s *script) Note(string, string) {}
func (s *script) Close()              {}

func newEngine(t *testing.T, b *tvBrowser, answers ...map[string]any) (*Engine, *script) {
	t.Helper()
	sc := &script{answers: answers}
	e := &Engine{Browser: b, Brain: sc, Profile: "Ana", Path: filepath.Join(t.TempDir(), "state.json"),
		Lookup: func(_ context.Context, q string) ([]Item, error) {
			return []Item{{YouTube, "y1", q + " uno", "1:30:00"}, {YouTube, "y2", q + " dos", "3:00"}}, nil
		},
		Synopsis: func(_ context.Context, id string) string { return "Sinopsis de " + id + "." },
	}
	e.Open()
	t.Cleanup(e.Close)
	return e, sc
}

type j = map[string]any

func say(t *testing.T, e *Engine, order string) string {
	t.Helper()
	s, mine, err := e.Handle(context.Background(), order)
	if err != nil || !mine {
		t.Fatalf("%q: mine=%v err=%v say=%q", order, mine, err, s)
	}
	return s
}

func horror() *tvBrowser {
	return &tvBrowser{titles: [][2]string{{"1", "Krampus"}, {"2", "Sonríe"}, {"3", "Abigail"}, {"4", "Viernes negro"}}}
}

func TestOfferThenPickInSpokenOrder(t *testing.T) {
	b := horror()
	e, _ := newEngine(t, b,
		j{"do": "search", "q": "terror"},
		j{"n": 0.0, "offer": []any{2.0, 3.0}, "say": "Hay dos buenas: Abigail o Sonríe. ¿Cuál te pongo?"})
	if got := say(t, e, "recomiéndame algo que asuste"); !strings.HasSuffix(got, "?") {
		t.Errorf("offer = %q", got)
	}
	if got := say(t, e, "la dos"); got != "Pongo Sonríe." || b.last() != "https://www.netflix.com/watch/2" {
		t.Errorf("pick = %q, opened %s", got, b.last())
	}
	if got := say(t, e, "pon otra"); got != "Pongo Krampus." {
		t.Errorf("next = %q", got)
	}
}

func TestExactTitleSkipsTheSecondQuestion(t *testing.T) {
	b := horror()
	e, sc := newEngine(t, b, j{"do": "watch", "q": "Smile", "alt": "Sonríe", "exact": true})
	if got := say(t, e, "ponme smile"); got != "Va, te pongo Sonríe." || b.last() != "https://www.netflix.com/watch/2" {
		t.Errorf("got %q, opened %s", got, b.last())
	}
	if len(sc.asked) != 1 {
		t.Errorf("asked the model %d times", len(sc.asked))
	}
}

func TestYouTubeAndBackToTheMovie(t *testing.T) {
	b := &tvBrowser{tabs: []devtools.Tab{{ID: "a", URL: "https://www.netflix.com/watch/77?x=1"}}}
	e, _ := newEngine(t, b,
		j{"do": "watch", "q": "cumbia mix", "site": "youtube"},
		j{"n": 1.0, "say": "Va, cumbia."})
	if got := say(t, e, "ponme cumbia para bailar"); got != "Va, cumbia." || b.last() != "https://www.youtube.com/watch?v=y1" {
		t.Errorf("got %q, opened %s", got, b.last())
	}
	if say(t, e, "vuelve a la película"); b.last() != "https://www.netflix.com/watch/77" {
		t.Errorf("back opened %s", b.last())
	}
}

func TestAnotherFilmWithTheScreenReady(t *testing.T) {
	b := horror()
	e, _ := newEngine(t, b, j{"do": "watch", "q": "terror"}, j{"n": 1.0, "say": "Va."})
	e.st.Movie = "1" // Krampus, already on
	ready := make(chan bool, 5)
	e.OnPlay = func(context.Context) error { ready <- true; return nil }
	if say(t, e, "ponme una de miedo"); b.last() != "https://www.netflix.com/watch/2" {
		t.Errorf("opened %s", b.last())
	}
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Error("the screen was not made ready")
	}
}

func TestOnlyYouTube(t *testing.T) {
	b := &tvBrowser{tabs: []devtools.Tab{{ID: "a", URL: "https://www.netflix.com/watch/77"}}}
	e, _ := newEngine(t, b, j{"do": "watch", "q": "terror"}, j{"n": 2.0, "say": "Va."})
	e.Sites = []string{YouTube}
	if got := say(t, e, "pausa"); !strings.Contains(got, "No hay nada puesto") {
		t.Errorf("touched Netflix: %q", got)
	}
	if say(t, e, "ponme algo de terror"); b.last() != "https://www.youtube.com/watch?v=y2" {
		t.Errorf("opened %s", b.last())
	}
}

func TestWithoutModel(t *testing.T) {
	b := horror()
	e, _ := newEngine(t, b)
	if got := say(t, e, "pon la película Abigail"); got != "Pongo Abigail." {
		t.Errorf("got %q", got)
	}
	if got := say(t, e, "busca una película de miedo"); !strings.HasPrefix(got, "Encontré uno, ") {
		t.Errorf("got %q", got)
	}
	if _, mine, _ := e.Handle(context.Background(), "busca vuelos a Cusco"); mine {
		t.Error("took an order that is not about watching")
	}
}

func TestPlayerOrders(t *testing.T) {
	b := &tvBrowser{tabs: []devtools.Tab{{ID: "a", URL: "https://www.netflix.com/watch/77"}}}
	e, sc := newEngine(t, b, j{"do": "about", "n": 0.0}, j{"do": "other"})
	for order, want := range map[string]string{
		"pausa": "Pausado.", "continúa": "Dale.", "adelanta 5 minutos": "Adelantado.", "volumen al 40": "Volumen al 40.",
		"qué estoy viendo": "Bumblebee. Faltan 75 minutos.", "siguiente capítulo": "No hay siguiente capítulo.",
	} {
		if got := say(t, e, order); got != want {
			t.Errorf("%q -> %q, want %q", order, got, want)
		}
	}
	if len(sc.asked) != 0 {
		t.Error("fixed phrases must not wait for the model")
	}
	if got := say(t, e, "y esto de qué va"); got != "Un robot se esconde." {
		t.Errorf("about = %q", got)
	}
	if _, mine, _ := e.Handle(context.Background(), "mándale un correo a Ana"); mine {
		t.Error("mail is not ours")
	}
}

func TestSynopsisOfAnOption(t *testing.T) {
	e, _ := newEngine(t, horror(), j{"do": "about", "n": 2.0})
	e.remember([]Item{{Netflix, "1", "Krampus", ""}, {Netflix, "2", "Sonríe", ""}})
	if got := say(t, e, "de qué trata la otra"); got != "Sinopsis de 2. ¿Te la pongo?" {
		t.Errorf("got %q", got)
	}
}

func TestProblemsAreSaid(t *testing.T) {
	e, _ := newEngine(t, &tvBrowser{down: true})
	if got := say(t, e, "pausa"); got != string(noBrowser) {
		t.Errorf("closed browser: %q", got)
	}
	e, _ = newEngine(t, &tvBrowser{})
	if got := say(t, e, "pausa"); !strings.Contains(got, "No hay nada puesto") {
		t.Errorf("nothing on: %q", got)
	}
	e, _ = newEngine(t, &tvBrowser{gate: gateLogin})
	if got := say(t, e, "pon la película Abigail"); !strings.Contains(got, "iniciar sesión") {
		t.Errorf("logged out: %q", got)
	}
}

func TestStateSurvivesARestart(t *testing.T) {
	e, _ := newEngine(t, horror())
	say(t, e, "busca una película de miedo")
	again := &Engine{Browser: e.Browser, Brain: &script{}, Path: e.Path}
	again.Open()
	defer again.Close()
	if n := len(again.snapshot().Results); n != 4 {
		t.Errorf("remembered %d options, want 4", n)
	}
}

func TestClean(t *testing.T) {
	for _, tc := range []struct {
		in   j
		want *Action
	}{
		{nil, nil},
		{j{"do": "rm", "q": "x"}, nil},
		{j{"do": "watch", "q": " "}, nil},
		{j{"do": "pick", "n": 99.0}, &Action{Do: "pick", N: 24}},
		{j{"do": "pick", "n": "2"}, &Action{Do: "pick", N: 2}},
		{j{"do": "volume", "to": 500.0}, &Action{Do: "volume", N: 100}},
		{j{"do": "volume", "by": -15.0}, &Action{Do: "volume", N: -15, Rel: true}},
		{j{"do": "skip", "secs": 1e9}, &Action{Do: "skip", N: 14400}},
		{j{"do": "watch", "q": "terror", "site": "http://x"}, &Action{Do: "watch", Q: "terror", Site: Netflix}},
		{j{"do": "other"}, &Action{Do: "other"}},
	} {
		got := clean(tc.in)
		if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("clean(%v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestParsePages(t *testing.T) {
	page := `x"videoRenderer":{"videoId":"a","title":{"runs":[{"text":"Uno "},{"text":"dos"}]},"lengthText":{"simpleText":"1:02"}},"videoRenderer":{"videoId":"a"},"videoRenderer":{"videoId":"b","title":{"runs":[{"text":"Vivo"}]}}`
	got := parseYouTube(page)
	if len(got) != 2 || got[0] != (Item{YouTube, "a", "Uno dos", "1:02"}) || got[1].Length != "en vivo" {
		t.Errorf("parseYouTube = %+v", got)
	}
	html := `<head><meta data-rh="true" property="og:description" content="Dice &quot;hola&quot; &amp; se va."/>`
	if s := readSynopsis(strings.NewReader(html)); s != `Dice "hola" & se va.` {
		t.Errorf("readSynopsis = %q", s)
	}
}

func TestQuotedInputStaysInsideTheString(t *testing.T) {
	if s := nfType(`x");alert(1)//`); !strings.Contains(s, `"x\");alert(1)//"`) {
		t.Errorf("not quoted: %s", s)
	}
}
