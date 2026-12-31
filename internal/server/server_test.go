package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/alexa"
	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/core"
	"github.com/chsotelo/echo-dot-custom/internal/jobs"
)

const skill = "amzn1.ask.skill.test"
const user = "amzn1.ask.account.me"

type fakeRun struct {
	mu    sync.Mutex
	calls [][]string
	delay time.Duration
	out   string
}

func (f *fakeRun) run(ctx context.Context, argv []string, dir string, timeout time.Duration) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, argv)
	f.mu.Unlock()
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if argv[0] == "claude" {
		return "Respuesta de Claude.", nil
	}
	return f.out, nil
}

type fakeNotifier struct {
	mu   sync.Mutex
	said []string
}

func (n *fakeNotifier) Announce(_ context.Context, s string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.said = append(n.said, s)
	return nil
}

func newServer(t *testing.T, f *fakeRun, n *fakeNotifier) *Server {
	t.Helper()
	cfg := &config.Config{
		Name: "Nina", SkillID: skill, AllowedUsers: []string{user}, SkipVerify: true,
		Commands: []config.Command{
			{Name: "wake_pc", Phrases: []string{"prende la pc"}, Run: []string{"dm", "wake", "pc"}, Reply: "PC prendiendo.", TimeoutSec: 5},
			{Name: "sleep_pc", Phrases: []string{"suspende la pc"}, Run: []string{"pc-sleep"}, Confirm: true, Help: "suspender la pc", TimeoutSec: 5},
			{Name: "news", Phrases: []string{"que paso"}, Builtin: "jobs"},
		},
		Claude: config.Claude{Bin: "claude", SystemPrompt: "x", TimeoutMin: 1, SyncWaitSec: 1},
	}
	st, err := jobs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &core.Core{Cfg: cfg, Jobs: st, Run: f.run}
	if n != nil {
		c.Notifier = n
	}
	return &Server{Core: c, Log: log.New(io.Discard, "", 0)}
}

func call(t *testing.T, s *Server, reqType, intent, query string, attrs map[string]any, uid string) alexa.Response {
	t.Helper()
	env := map[string]any{
		"version": "1.0",
		"session": map[string]any{"application": map[string]any{"applicationId": skill}, "user": map[string]any{"userId": uid}, "attributes": attrs},
		"context": map[string]any{"System": map[string]any{"application": map[string]any{"applicationId": skill}, "user": map[string]any{"userId": uid}}},
		"request": map[string]any{"type": reqType, "timestamp": time.Now().UTC().Format(time.RFC3339),
			"intent": map[string]any{"name": intent, "slots": map[string]any{"query": map[string]any{"name": "query", "value": query}}}},
	}
	b, _ := json.Marshal(env)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alexa", strings.NewReader(string(b))))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var r alexa.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func speech(r alexa.Response) string {
	if r.Response.OutputSpeech == nil {
		return ""
	}
	return r.Response.OutputSpeech.Text
}

func TestCommand(t *testing.T) {
	f := &fakeRun{}
	s := newServer(t, f, nil)
	r := call(t, s, "IntentRequest", "CommandIntent", "prende la pc", nil, user)
	if speech(r) != "PC prendiendo." || *r.Response.ShouldEndSession || r.Response.Reprompt != nil {
		t.Errorf("got %+v", r.Response)
	}
	if len(f.calls) != 1 || strings.Join(f.calls[0], " ") != "dm wake pc" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestConfirmFlow(t *testing.T) {
	f := &fakeRun{}
	s := newServer(t, f, nil)
	r := call(t, s, "IntentRequest", "CommandIntent", "suspende la pc", nil, user)
	if *r.Response.ShouldEndSession || r.SessionAttributes["pending"] != "sleep_pc" {
		t.Fatalf("no confirmation asked: %+v", r)
	}
	if len(f.calls) != 0 {
		t.Fatal("ran before confirming")
	}
	call(t, s, "IntentRequest", "AMAZON.NoIntent", "", r.SessionAttributes, user)
	if len(f.calls) != 0 {
		t.Fatal("ran after no")
	}
	call(t, s, "IntentRequest", "AMAZON.YesIntent", "", r.SessionAttributes, user)
	if len(f.calls) != 1 || f.calls[0][0] != "pc-sleep" {
		t.Fatalf("calls %v", f.calls)
	}
	// A yes with nothing pending does nothing.
	call(t, s, "IntentRequest", "AMAZON.YesIntent", "", nil, user)
	if len(f.calls) != 1 {
		t.Fatal("yes without pending ran something")
	}
}

func TestUnknownUser(t *testing.T) {
	f := &fakeRun{}
	s := newServer(t, f, nil)
	r := call(t, s, "IntentRequest", "CommandIntent", "prende la pc", nil, "amzn1.ask.account.stranger")
	if len(f.calls) != 0 || !strings.Contains(speech(r), "no está autorizada") {
		t.Errorf("stranger ran %v: %q", f.calls, speech(r))
	}
}

func TestWrongSkill(t *testing.T) {
	s := newServer(t, &fakeRun{}, nil)
	body := `{"context":{"System":{"application":{"applicationId":"amzn1.ask.skill.other"},"user":{"userId":"` + user + `"}}},"request":{"type":"LaunchRequest"}}`
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alexa", strings.NewReader(body)))
	if rec.Code != http.StatusForbidden {
		t.Errorf("status %d", rec.Code)
	}
}

func TestSignatureRequired(t *testing.T) {
	s := newServer(t, &fakeRun{}, nil)
	s.Core.Cfg.SkipVerify = false
	s.Verifier = &alexa.Verifier{}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alexa", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unsigned request: status %d", rec.Code)
	}
}

func TestClaudeFast(t *testing.T) {
	f := &fakeRun{}
	s := newServer(t, f, nil)
	r := call(t, s, "IntentRequest", "CommandIntent", "escribe un haiku", nil, user)
	if speech(r) != "Respuesta de Claude." {
		t.Errorf("got %q", speech(r))
	}
	if got := strings.Join(f.calls[0][:3], " "); got != "claude -p escribe un haiku" {
		t.Errorf("argv %v", f.calls[0])
	}
}

func TestClaudeSlowIsAnnounced(t *testing.T) {
	f := &fakeRun{delay: 1500 * time.Millisecond}
	n := &fakeNotifier{}
	s := newServer(t, f, n)
	r := call(t, s, "IntentRequest", "CommandIntent", "revisa los logs", nil, user)
	if !strings.HasPrefix(speech(r), "En eso estoy") {
		t.Fatalf("got %q", speech(r))
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		n.mu.Lock()
		got := len(n.said)
		n.mu.Unlock()
		if got == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(n.said) != 1 || !strings.Contains(n.said[0], "Respuesta de Claude.") {
		t.Fatalf("announced %v", n.said)
	}
	// Already announced, so "qué pasó" has nothing new.
	if r := call(t, s, "IntentRequest", "CommandIntent", "que paso", nil, user); speech(r) != "No hay novedades." {
		t.Errorf("news: %q", speech(r))
	}
}

func TestClaudeSlowWithoutNotifierIsReported(t *testing.T) {
	f := &fakeRun{delay: 1500 * time.Millisecond}
	s := newServer(t, f, nil)
	call(t, s, "IntentRequest", "CommandIntent", "revisa los logs", nil, user)
	time.Sleep(1 * time.Second)
	r := call(t, s, "IntentRequest", "CommandIntent", "que paso", nil, user)
	if !strings.Contains(speech(r), "Respuesta de Claude.") {
		t.Errorf("news: %q", speech(r))
	}
	if r := call(t, s, "IntentRequest", "CommandIntent", "que paso", nil, user); speech(r) != "No hay novedades." {
		t.Errorf("second news: %q", speech(r))
	}
}

func TestLaunchKeepsSessionOpen(t *testing.T) {
	r := call(t, newServer(t, &fakeRun{}, nil), "LaunchRequest", "", "", nil, user)
	if *r.Response.ShouldEndSession {
		t.Error("launch closed the session")
	}
}

func TestFreeIntentAndVoice(t *testing.T) {
	alexa.Voice = "Miguel"
	defer func() { alexa.Voice = "" }()
	f := &fakeRun{}
	s := newServer(t, f, nil)
	r := call(t, s, "IntentRequest", "FreeIntent", "prende la pc & ya", nil, user)
	sp := r.Response.OutputSpeech
	if sp == nil || sp.Type != "SSML" || sp.SSML != `<speak><voice name="Miguel">PC prendiendo.</voice></speak>` {
		t.Fatalf("got %+v", sp)
	}
}

func TestPairing(t *testing.T) {
	const stranger = "amzn1.ask.account.new"
	s := newServer(t, &fakeRun{}, nil)
	now := time.Now()
	var saved []string
	s.Now = func() time.Time { return now }
	s.Pair = func(u string) error { saved = append(saved, u); return nil }
	launch := func() string { return speech(call(t, s, "LaunchRequest", "", "", nil, stranger)) }

	if got := launch(); !strings.Contains(got, "no está autorizada") {
		t.Errorf("let in without pairing: %q", got)
	}
	s.OpenPairing(time.Minute)
	now = now.Add(2 * time.Minute)
	if got := launch(); !strings.Contains(got, "no está autorizada") {
		t.Errorf("let in after the time: %q", got)
	}
	s.OpenPairing(time.Minute)
	if got := launch(); !strings.Contains(got, "ya te conozco") || len(saved) != 1 || saved[0] != stranger {
		t.Errorf("pairing: %q, saved %v", got, saved)
	}
	if got := launch(); !strings.Contains(got, "Hola, soy Nina") {
		t.Errorf("after pairing: %q", got)
	}
	if got := speech(call(t, s, "LaunchRequest", "", "", nil, "amzn1.ask.account.third")); !strings.Contains(got, "no está autorizada") {
		t.Errorf("pairing let in a second account: %q", got)
	}
}

type watcher struct{ mine bool }

func (w watcher) Handle(_ context.Context, order string) (string, bool, error) {
	return "Pongo " + order + ".", w.mine, nil
}

func TestWatchClosesTheSession(t *testing.T) {
	f := &fakeRun{}
	s := newServer(t, f, nil)
	s.Core.Watcher = watcher{mine: true}
	r := call(t, s, "IntentRequest", "FreeIntent", "Nina, Bumblebee", nil, user)
	if speech(r) != "Pongo Bumblebee." || r.Response.ShouldEndSession == nil || !*r.Response.ShouldEndSession {
		t.Errorf("%q, %+v", speech(r), r.Response)
	}
	if r := call(t, s, "IntentRequest", "AMAZON.YesIntent", "", nil, user); speech(r) != "Pongo sí." {
		t.Errorf("yes = %q", speech(r))
	}
	if len(f.calls) != 0 {
		t.Errorf("claude was asked: %v", f.calls)
	}
}
