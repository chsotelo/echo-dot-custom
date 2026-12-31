// Package watch puts on films, series and videos by voice: it understands what was said and
// drives Netflix and YouTube in the user's own browser, through its DevTools port.
package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/devtools"
	"github.com/chsotelo/echo-dot-custom/internal/text"
)

// Browser is what the engine needs from the browser.
type Browser interface {
	Connect(ctx context.Context) error
	Tabs(ctx context.Context) ([]devtools.Tab, error)
	Eval(ctx context.Context, tab, expr string, out any) error
	Navigate(ctx context.Context, tab, url string) error
	Open(ctx context.Context, url string, background bool) (string, error)
	Activate(ctx context.Context, tab string) error
	Fullscreen(ctx context.Context, tab string, on bool) error
}

// Engine answers orders one at a time and remembers what it offered.
type Engine struct {
	Browser Browser
	Brain   Thinker
	Profile string   // Netflix profile to use when it asks who is watching
	Country string   // two letters: where titles and videos are looked up
	Sites   []string // Netflix, YouTube or both; empty: both
	Path    string   // state file
	Logf    func(format string, a ...any)
	OnPlay  func(ctx context.Context) error // optional: gets the screen ready
	// Lookup and Synopsis reach the internet; replaced in tests.
	Lookup   func(ctx context.Context, q string) ([]Item, error)
	Synopsis func(ctx context.Context, id string) string

	order sync.Mutex // one order at a time

	mu     sync.Mutex // guards what follows
	st     state
	turn   int // grows each time something is put on
	asking map[string]chan struct{}

	life context.Context
	end  context.CancelFunc
	work sync.WaitGroup // what goes on behind the answers
}

type state struct {
	Tab       string            `json:"tab,omitempty"`        // the tab in use as the TV
	SearchTab string            `json:"search_tab,omitempty"` // kept on Netflix's search page
	Movie     string            `json:"movie,omitempty"`      // the last thing seen on Netflix
	Results   []Item            `json:"results,omitempty"`    // what was offered, in spoken order
	Index     int               `json:"index"`                // which of them is on; -1: none
	Problem   string            `json:"problem,omitempty"`    // told when asked what is on
	Cache     map[string]cached `json:"cache,omitempty"`
	Synopses  map[string]string `json:"synopses,omitempty"`

	now   string // just put on, while its page still loads
	nowAt time.Time
}

type cached struct {
	At    time.Time `json:"at"`
	Items []Item    `json:"items"`
}

const (
	cacheFor     = 7 * 24 * time.Hour
	maxCached    = 200
	maxSynopses  = 300
	maxRemember  = 5
	understandIn = 4 * time.Second
	chooseIn     = 3500 * time.Millisecond
)

// problem is an expected failure, said as it is.
type problem string

func (p problem) Error() string { return string(p) }

const noBrowser = problem("No puedo controlar el navegador. Ábrelo con el comando edc browser.")

// Open loads the saved state. Call Close when done.
func (e *Engine) Open() {
	e.life, e.end = context.WithCancel(context.Background())
	e.asking = map[string]chan struct{}{}
	e.st.Index = -1
	if b, err := os.ReadFile(e.Path); err == nil {
		_ = json.Unmarshal(b, &e.st)
	}
	if e.st.Cache == nil {
		e.st.Cache = map[string]cached{}
	}
	if e.st.Synopses == nil {
		e.st.Synopses = map[string]string{}
	}
	if e.Logf == nil {
		e.Logf = func(string, ...any) {}
	}
	if e.Lookup == nil {
		e.Lookup = func(ctx context.Context, q string) ([]Item, error) { return searchYouTube(ctx, q, e.Country) }
	}
	if e.Synopsis == nil {
		e.Synopsis = func(ctx context.Context, id string) string { return fetchSynopsis(ctx, id, e.Country) }
	}
}

// Close stops everything and waits for it, so that nothing writes the state afterwards.
func (e *Engine) Close() {
	e.end()
	e.Brain.Close()
	e.work.Wait()
}

func (e *Engine) behind(f func()) {
	e.work.Add(1)
	go func() {
		defer e.work.Done()
		f()
	}()
}

// update changes the state and saves it.
func (e *Engine) update(f func(*state)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&e.st)
	b, err := json.Marshal(&e.st)
	if err != nil || os.MkdirAll(filepath.Dir(e.Path), 0o700) != nil {
		return
	}
	tmp := e.Path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, e.Path)
	}
}

func (e *Engine) snapshot() state {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.st
	s.Results = slices.Clone(s.Results)
	s.Cache, s.Synopses = nil, nil // use the accessors
	return s
}

// Warm starts the model, so the first order does not wait for it.
func (e *Engine) Warm() bool {
	e.order.Lock()
	defer e.order.Unlock()
	return e.Brain.Ask(e.life, "ORDEN\nViendo: nada\nDijo: hola", 20*time.Second) != nil
}

// Genres people ask for the most.
var usual = []string{"terror", "comedia", "acción", "ciencia ficción", "suspenso", "romance", "drama", "aventura", "documental", "crimen", "animación", "comedia romántica", "series", "zombies"}

// on says whether a site may be used.
func (e *Engine) on(site string) bool { return len(e.Sites) == 0 || slices.Contains(e.Sites, site) }

// allowed is the site to use when the order asks for, or suggests, this one.
func (e *Engine) allowed(site string) string {
	if site == "" {
		site = Netflix
	}
	if !e.on(site) {
		return other(site)
	}
	return site
}

func other(site string) string {
	if site == YouTube {
		return Netflix
	}
	return YouTube
}

// Prefetch looks up the usual genres, letting any order go first.
func (e *Engine) Prefetch() {
	if !e.on(Netflix) {
		return
	}
	for _, g := range usual {
		e.order.Lock()
		_, err := e.searchNetflix(e.life, g)
		e.order.Unlock()
		if err != nil || !e.pause(e.life, 1500*time.Millisecond) {
			return
		}
	}
}

func (e *Engine) pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// until repeats f until it says it is done or time runs out.
func (e *Engine) until(ctx context.Context, limit, step time.Duration, f func() bool) bool {
	end := time.Now().Add(limit)
	for !f() {
		if time.Now().After(end) || !e.pause(ctx, step) {
			return false
		}
	}
	return true
}

// Handle carries out an order and returns what to say. mine is false when it was not about
// watching something.
func (e *Engine) Handle(ctx context.Context, order string) (say string, mine bool, err error) {
	e.order.Lock()
	defer e.order.Unlock()
	t := time.Now()
	say, mine, err = e.handle(ctx, order)
	var p problem
	switch {
	case errors.As(err, &p):
		say, err = string(p), nil
	case errors.Is(err, devtools.ErrClosed):
		say, err = string(noBrowser), nil
	case err != nil:
		e.Logf("watch: %q: %v", order, err)
		say = "No pude hacerlo; el reproductor no respondió."
	}
	if mine {
		e.Brain.Note("Persona", order)
		e.Brain.Note("Tú", say)
	}
	e.Logf("watch: %d ms, mine=%v, %q", time.Since(t).Milliseconds(), mine, order)
	return say, mine, err
}

var quick = map[string]bool{"pause": true, "play": true, "skip": true, "volume": true, "full": true, "what": true, "episode": true, "pick": true, "back": true}

func (e *Engine) handle(ctx context.Context, order string) (string, bool, error) {
	fixed := Parse(order)
	if fixed != nil && quick[fixed.Do] && (fixed.Do != "pick" || fixed.N <= len(e.snapshot().Results)) {
		say, err := e.act(ctx, *fixed)
		return say, true, err
	}
	a := clean(e.Brain.Ask(ctx, e.describe(ctx, order), understandIn))
	if a == nil { // no model: the usual phrases still work
		if fixed == nil {
			return "", false, nil
		}
		say, err := e.act(ctx, *fixed)
		return say, true, err
	}
	var say string
	var err error
	switch a.Do {
	case "other":
		return "", false, nil
	case "chat":
		say = a.Say
	case "about":
		say, err = e.about(ctx, a.N)
	case "watch", "search":
		say, err = e.browse(ctx, *a, order)
	default:
		say, err = e.act(ctx, *a)
	}
	return say, true, err
}

// describe tells the model what is on and what was offered.
func (e *Engine) describe(ctx context.Context, order string) string {
	now := "nada"
	if t, site, err := e.tv(ctx); err == nil && site != "" {
		var i Info
		if e.Browser.Eval(ctx, t.ID, players[site].info, &i) == nil {
			paused, about := "", ""
			if i.Paused {
				paused = ", en pausa"
			}
			if i.About != "" {
				about = " [Sinopsis: " + i.About + "]"
			}
			now = fmt.Sprintf("%s (%s%s, faltan %.0f minutos)%s", i.Title, siteName(site), paused, i.Left, about)
		}
	}
	s := e.snapshot()
	if s.now != "" && time.Since(s.nowAt) < 30*time.Second {
		now = short(s.now) + " (la acabas de poner)"
	}
	var opts []string
	for i, r := range s.Results {
		o := fmt.Sprintf("%d. %s", i+1, short(r.Title))
		if syn := e.known(r.ID); syn != "" {
			o += " [Sinopsis: " + syn + "]"
		}
		opts = append(opts, o)
	}
	offered := "ninguna"
	if len(opts) > 0 {
		offered = strings.Join(opts, "; ")
	}
	return "ORDEN\nViendo: " + now + "\nOpciones ya ofrecidas: " + offered + "\nDijo: " + order
}

// tv finds the tab in use as the TV: the one opened by voice, or else whatever is on.
func (e *Engine) tv(ctx context.Context) (devtools.Tab, string, error) {
	tabs, err := e.Browser.Tabs(ctx)
	if err != nil {
		return devtools.Tab{}, "", err
	}
	mine := e.snapshot().Tab
	for _, want := range []func(devtools.Tab) bool{
		func(t devtools.Tab) bool { return t.ID == mine && siteOf(t.URL) != "" && e.on(siteOf(t.URL)) },
		func(t devtools.Tab) bool { return siteOf(t.URL) == Netflix && e.on(Netflix) },
		func(t devtools.Tab) bool { return siteOf(t.URL) == YouTube && e.on(YouTube) },
	} {
		for _, t := range tabs {
			if want(t) {
				return t, siteOf(t.URL), nil
			}
		}
	}
	return devtools.Tab{}, "", nil
}

func (e *Engine) act(ctx context.Context, a Action) (string, error) {
	s := e.snapshot()
	switch a.Do {
	case "watch", "search":
		return e.plain(ctx, a)
	case "pick":
		if a.N < 1 || a.N > len(s.Results) {
			return "", problem("No tengo esa opción. Pídeme que busque algo primero.")
		}
		return e.putResult(ctx, a.N-1)
	case "next":
		if s.Index+1 >= len(s.Results) {
			return "", problem("No tengo más opciones. Dime qué quieres ver.")
		}
		return e.putResult(ctx, s.Index+1)
	case "back":
		if s.Movie == "" {
			return "", problem("No recuerdo qué película estabas viendo.")
		}
		return "Vuelvo a tu película.", e.put(ctx, Item{Site: Netflix, ID: s.Movie})
	case "open":
		if a.Site == "" {
			return "", problem("¿Qué quieres ver?")
		}
		return "", problem("¿Qué quieres ver en " + siteName(a.Site) + "?")
	}

	t, site, err := e.tv(ctx)
	if err != nil {
		return "", err
	}
	if site == "" {
		return "", problem("No hay nada puesto. Dime qué quieres ver.")
	}
	p := players[site]
	run := func(expr string, out any) error { return e.Browser.Eval(ctx, t.ID, expr, out) }
	switch a.Do {
	case "pause":
		return "Pausado.", run(p.pause, nil)
	case "play":
		e.ready()
		return "Dale.", run(p.play, nil)
	case "skip":
		if err := run(p.skip(a.N), nil); err != nil {
			return "", err
		}
		if site == YouTube {
			e.behind(func() { e.unstick(t.ID) })
		}
		if a.N < 0 {
			return "Listo, atrás.", nil
		}
		return "Adelantado.", nil
	case "volume":
		var v int
		if err := run(p.volume(a), &v); err != nil {
			return "", err
		}
		return fmt.Sprintf("Volumen al %d.", v), nil
	case "full":
		return "Listo.", e.Browser.Fullscreen(ctx, t.ID, a.On)
	case "what":
		if s.Problem != "" {
			e.update(func(s *state) { s.Problem = "" })
			return "", problem(s.Problem)
		}
		var i Info
		if err := run(p.info, &i); err != nil {
			return "", err
		}
		say := short(i.Title) + "."
		if i.Paused {
			say = "En pausa: " + say
		}
		if i.Left > 0 {
			say += fmt.Sprintf(" Faltan %.0f minutos.", max(1, i.Left))
		}
		return say, nil
	case "episode":
		if site != Netflix {
			return e.act(ctx, Action{Do: "next"})
		}
		var i Info
		if err := run(p.info, &i); err != nil {
			return "", err
		}
		if i.Next == 0 {
			return "", problem("No hay siguiente capítulo.")
		}
		return "Pongo el siguiente capítulo.", e.put(ctx, Item{Site: Netflix, ID: fmt.Sprint(i.Next)})
	}
	return "", fmt.Errorf("unknown action %q", a.Do)
}

// plain searches without the model.
func (e *Engine) plain(ctx context.Context, a Action) (string, error) {
	a.Site = e.allowed(a.Site)
	l, err := e.find(ctx, a.Q, a.Site)
	if err != nil {
		return "", err
	}
	if len(l) == 0 {
		return "", problem("No encontré " + a.Q + " en " + siteName(a.Site) + ".")
	}
	if a.Site == Netflix {
		if best, s := closest(l, a.Q, ""); s >= 0.6 {
			l = first(l, best)
		} else if a.Do == "watch" {
			e.remember(l)
			return "No veo " + a.Q + " en Netflix. Lo más parecido: " + listed(l) + ". ¿Cuál pongo?", nil
		}
	}
	e.remember(l)
	if a.Do == "search" {
		return "Encontré " + listed(l) + ". ¿Cuál pongo?", nil
	}
	return e.putResult(ctx, 0)
}

// browse searches and lets the model choose, or choose what to offer.
func (e *Engine) browse(ctx context.Context, a Action, order string) (string, error) {
	a.Site = e.allowed(a.Site)
	l, err := e.find(ctx, a.Q, a.Site)
	if err != nil {
		return "", err
	}
	if on := e.snapshot().Movie; !a.Exact && len(l) > 1 { // "put a film on" means another one
		l = slices.DeleteFunc(slices.Clone(l), func(i Item) bool { return i.Site == Netflix && i.ID == on })
	}
	if a.Exact && a.Alt != "" {
		if _, s := closest(l, a.Q, a.Alt); s < 0.9 {
			more, _ := e.find(ctx, a.Alt, a.Site)
			for _, m := range more {
				if !slices.ContainsFunc(l, func(i Item) bool { return i.ID == m.ID }) {
					l = append(l, m)
				}
			}
		}
	}
	if len(l) == 0 {
		say := fmt.Sprintf("No encontré nada de %s en %s.", a.Q, siteName(a.Site))
		if o := other(a.Site); e.on(o) {
			say += fmt.Sprintf(" ¿Lo busco en %s?", siteName(o))
		}
		return say, nil
	}
	if a.Site == Netflix && a.Exact && a.Do == "watch" {
		if best, s := closest(l, a.Q, a.Alt); s >= 0.9 {
			e.remember(first(l, best))
			_, err := e.putResult(ctx, 0)
			return "Va, te pongo " + short(l[best].Title) + ".", err
		}
	}
	if best, s := closest(l, a.Q, a.Alt); a.Exact && s >= 0.9 {
		l = first(l, best) // what was asked for must be among what the model sees
	}
	l = l[:min(20, len(l))]

	want := "opciones"
	if a.Do == "watch" {
		want = "que pongas algo ya"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "RESULTADOS de %s\nPidió: %s\nQuería: %s\n", siteName(a.Site), order, want)
	for i, r := range l {
		fmt.Fprintf(&b, "%d. %s", i+1, short(r.Title))
		if r.Length != "" {
			fmt.Fprintf(&b, " (%s)", r.Length)
		}
		b.WriteByte('\n')
	}
	b.WriteString("Nombra las opciones sin describirlas ni inventar de qué van.")
	r := e.Brain.Ask(ctx, b.String(), chooseIn)
	say := words(r["say"], 400)

	if n, _ := integer(r["n"], 0, len(l)); a.Do == "watch" && n > 0 {
		e.remember(first(l, n-1))
		plain, err := e.putResult(ctx, 0)
		if say == "" {
			say = plain
		}
		return say, err
	}
	if offer := offered(r["offer"], l, say); say != "" && len(offer) > 0 {
		e.remember(offer)
		return say, nil
	}
	e.remember(l)
	if a.Do == "watch" && !a.Exact {
		return e.putResult(ctx, 0)
	}
	return "Encontré " + listed(l) + ". ¿Cuál pongo?", nil
}

// offered puts first what the model named, in the order it is heard, so that "la dos" means
// the second one said.
func offered(v any, l []Item, say string) []Item {
	list, _ := v.([]any)
	var out []Item
	taken := map[int]bool{}
	for _, x := range list {
		if n, ok := integer(x, 1, len(l)); ok && !taken[n-1] {
			taken[n-1] = true
			out = append(out, l[n-1])
		}
	}
	if len(out) == 0 {
		return nil
	}
	heard := text.Normalize(say)
	at := func(i Item) int {
		if p := strings.Index(heard, text.Normalize(short(i.Title))); p >= 0 {
			return p
		}
		return len(heard)
	}
	sort.SliceStable(out, func(i, j int) bool { return at(out[i]) < at(out[j]) })
	for i, r := range l {
		if !taken[i] {
			out = append(out, r)
		}
	}
	return out
}

func (e *Engine) about(ctx context.Context, n int) (string, error) {
	if n == 0 {
		t, site, err := e.tv(ctx)
		if err != nil {
			return "", err
		}
		var i Info
		if site != "" && e.Browser.Eval(ctx, t.ID, players[site].info, &i) == nil && i.About != "" {
			return i.About, nil
		}
		return e.act(ctx, Action{Do: "what"})
	}
	s := e.snapshot()
	if n > len(s.Results) || s.Results[n-1].Site != Netflix {
		return "De esa no tengo la sinopsis.", nil
	}
	id := s.Results[n-1].ID
	select {
	case <-e.learn(id):
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
	}
	if syn := e.known(id); syn != "" {
		return syn + " ¿Te la pongo?", nil
	}
	return "Todavía estoy buscando de qué trata. Pregúntame otra vez en un ratito.", nil
}

func (e *Engine) known(id string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.st.Synopses[id]
}

// learn fetches a synopsis once; the channel closes when it is known, or will not be.
func (e *Engine) learn(id string) <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ch := e.asking[id]; ch != nil {
		return ch
	}
	ch := make(chan struct{})
	if e.st.Synopses[id] != "" {
		close(ch)
		return ch
	}
	e.asking[id] = ch
	e.behind(func() {
		syn := e.Synopsis(e.life, id)
		if syn != "" {
			e.update(func(s *state) {
				for old := range s.Synopses {
					if len(s.Synopses) < maxSynopses {
						break
					}
					delete(s.Synopses, old)
				}
				s.Synopses[id] = syn
			})
		}
		e.mu.Lock()
		delete(e.asking, id)
		e.mu.Unlock()
		close(ch)
	})
	return ch
}

func (e *Engine) remember(l []Item) {
	for _, r := range l[:min(3, len(l))] {
		if r.Site == Netflix {
			e.learn(r.ID) // ready before they ask
		}
	}
	e.update(func(s *state) { s.Results, s.Index = slices.Clone(l[:min(maxRemember, len(l))]), -1 })
}

func (e *Engine) find(ctx context.Context, q, site string) ([]Item, error) {
	if site == YouTube {
		return e.Lookup(ctx, q)
	}
	return e.searchNetflix(ctx, q)
}

func (e *Engine) searchNetflix(ctx context.Context, q string) ([]Item, error) {
	key := text.Normalize(q)
	e.mu.Lock()
	hit, ok := e.st.Cache[key]
	e.mu.Unlock()
	if ok && time.Since(hit.At) < cacheFor {
		return hit.Items, nil
	}
	l, err := e.netflixPage(ctx, q)
	if err != nil || len(l) == 0 {
		return l, err
	}
	e.update(func(s *state) {
		for len(s.Cache) >= maxCached {
			oldest := ""
			for k, c := range s.Cache {
				if oldest == "" || c.At.Before(s.Cache[oldest].At) {
					oldest = k
				}
			}
			delete(s.Cache, oldest)
		}
		s.Cache[key] = cached{At: time.Now(), Items: l}
	})
	return l, nil
}

// netflixPage searches the user's own catalog in a background tab that stays on Netflix's
// search page, because Netflix asks for the profile on every load.
func (e *Engine) netflixPage(ctx context.Context, q string) ([]Item, error) {
	tabs, err := e.Browser.Tabs(ctx)
	if err != nil {
		return nil, err
	}
	tab, mine := "", e.snapshot().SearchTab
	for _, t := range tabs {
		if t.ID == mine && strings.HasPrefix(t.URL, "https://www.netflix.com/search") {
			tab = t.ID
		}
	}
	url := "https://www.netflix.com/search?q=" + queryEscape(q)
	var typed bool
	limit := 14 * time.Second
	switch {
	case tab == "":
		if tab, err = e.Browser.Open(ctx, url, true); err != nil {
			return nil, err
		}
		e.update(func(s *state) { s.SearchTab = tab })
	case e.Browser.Eval(ctx, tab, nfType(q), &typed) == nil && typed:
		limit = 3500 * time.Millisecond
	default:
		if err := e.Browser.Navigate(ctx, tab, url); err != nil {
			return nil, err
		}
	}
	var pairs [][2]string
	gate := gateNone
	e.until(ctx, limit, 120*time.Millisecond, func() bool {
		if e.Browser.Eval(ctx, tab, nfGate(e.Profile), &gate) != nil || gate == gateLogin {
			return gate == gateLogin
		}
		if gate != gateNone { // the first click may come before the page listens
			return false
		}
		return e.Browser.Eval(ctx, tab, nfResults(q), &pairs) == nil && len(pairs) > 0
	})
	switch {
	case gate == gateLogin:
		return nil, problem("Netflix pide iniciar sesión. Entra con tu cuenta en ese navegador.")
	case gate == gateUnknown:
		return nil, problem("Netflix pregunta quién está viendo. Pon el nombre de tu perfil en la configuración.")
	}
	var out []Item
	for _, p := range pairs[:min(24, len(pairs))] {
		out = append(out, Item{Site: Netflix, ID: p[0], Title: p[1]})
	}
	return out, nil
}

func (e *Engine) putResult(ctx context.Context, i int) (string, error) {
	r := e.snapshot().Results[i]
	if err := e.put(ctx, r); err != nil {
		return "", err
	}
	e.update(func(s *state) { s.Index = i })
	return "Pongo " + short(r.Title) + ".", nil
}

// put opens something in the TV tab and returns at once: a player takes longer to start than
// a voice assistant waits.
func (e *Engine) put(ctx context.Context, r Item) error {
	t, site, err := e.tv(ctx)
	if err != nil {
		return err
	}
	tab := t.ID
	if site != "" {
		err = e.Browser.Navigate(ctx, tab, r.url())
	} else {
		tab, err = e.Browser.Open(ctx, r.url(), false)
	}
	if err != nil {
		return err
	}
	e.update(func(s *state) {
		s.now, s.nowAt, s.Tab, s.Problem = r.Title, time.Now(), tab, ""
		if r.Site == Netflix {
			s.Movie = r.ID
		} else if site == Netflix {
			s.Movie = movieID(t.URL)
		}
	})
	e.ready()
	e.behind(func() { e.start(tab, r) })
	return nil
}

// ready gets the screen ready without making the answer wait.
func (e *Engine) ready() {
	if e.OnPlay == nil {
		return
	}
	e.behind(func() {
		if err := e.OnPlay(e.life); err != nil {
			e.Logf("watch: on_play: %v", err)
		}
	})
}

var reMovie = regexp.MustCompile(`/watch/(\d+)`)

func movieID(url string) string {
	if m := reMovie.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

// start sees to it that what was opened really plays, in full screen.
func (e *Engine) start(tab string, r Item) {
	ctx := e.life
	e.mu.Lock()
	e.turn++
	mine := e.turn
	e.mu.Unlock()
	current := func() bool { return e.current(mine) }
	p := players[r.Site]
	info := func() (i Info, ok bool) { return i, e.Browser.Eval(ctx, tab, p.info, &i) == nil }

	_ = e.Browser.Activate(ctx, tab)
	_ = e.Browser.Fullscreen(ctx, tab, true)
	chose := false
	ok := e.until(ctx, 40*time.Second, 700*time.Millisecond, func() bool {
		if !current() {
			return true // something else was put on meanwhile
		}
		if r.Site == Netflix {
			gate := gateNone
			if e.Browser.Eval(ctx, tab, nfGate(e.Profile), &gate) != nil {
				return false
			}
			if gate != gateNone {
				chose = chose || gate == gateClicked
				return false
			}
			var path string
			if chose && e.Browser.Eval(ctx, tab, "location.pathname", &path) == nil && !strings.HasPrefix(path, "/watch/") {
				chose = false
				_ = e.Browser.Navigate(ctx, tab, r.url()) // choosing a profile can lead to the home page
				return false
			}
		}
		i, ok := info()
		if !ok {
			return false
		}
		if i.Paused {
			_ = e.Browser.Eval(ctx, tab, p.play, nil)
			return false
		}
		if r.Site == YouTube {
			_ = e.Browser.Eval(ctx, tab, ytUnmute, nil)
		}
		if !e.pause(ctx, 1200*time.Millisecond) {
			return false
		}
		j, ok := info()
		return ok && j.At > i.At
	})
	if !current() || ctx.Err() != nil {
		return
	}
	if r.Site == YouTube {
		e.until(ctx, 3*time.Second, 250*time.Millisecond, func() bool {
			var done bool
			return e.Browser.Eval(ctx, tab, ytFullscreen, &done) == nil && done
		})
	}
	if !ok {
		e.Logf("watch: %s %s did not start", r.Site, r.ID)
		e.update(func(s *state) { s.Problem = siteName(r.Site) + " no terminó de abrir el video." })
	}
}

func (e *Engine) current(turn int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.turn == turn
}

// unstick helps after a long jump, which can leave YouTube loading forever: opening the video
// at that second works.
func (e *Engine) unstick(tab string) {
	ctx := e.life
	e.mu.Lock()
	mine := e.turn
	e.mu.Unlock()
	var at, again int
	var url string
	if !e.pause(ctx, 2200*time.Millisecond) || e.Browser.Eval(ctx, tab, ytStuck, &at) != nil || at < 0 {
		return
	}
	if !e.pause(ctx, 800*time.Millisecond) || e.Browser.Eval(ctx, tab, ytStuck, &again) != nil || again != at || !e.current(mine) {
		return
	}
	if e.Browser.Eval(ctx, tab, "location.href", &url) != nil {
		return
	}
	id := videoID(url)
	if id == "" || e.Browser.Navigate(ctx, tab, fmt.Sprintf("https://www.youtube.com/watch?v=%s&t=%ds", id, at)) != nil {
		return
	}
	e.Logf("watch: reopened YouTube at %d s", at)
	e.update(func(s *state) { s.Tab = tab })
	e.start(tab, Item{Site: YouTube, ID: id})
}
