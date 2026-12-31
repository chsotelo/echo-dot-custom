// Package core decides what an utterance means and does it: a fixed command, a builtin,
// or a free-form request handed to Claude. Alexa, the CLI and MCP all go through it.
package core

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/jobs"
	"github.com/chsotelo/echo-dot-custom/internal/machines"
	"github.com/chsotelo/echo-dot-custom/internal/notify"
	"github.com/chsotelo/echo-dot-custom/internal/router"
	"github.com/chsotelo/echo-dot-custom/internal/runner"
	"github.com/chsotelo/echo-dot-custom/internal/text"
)

// RunFunc executes argv; replaced in tests.
type RunFunc func(ctx context.Context, argv []string, dir string, timeout time.Duration) (string, error)

// Watcher takes the orders about watching something.
type Watcher interface {
	// Handle returns what to say; mine is false when the order is about something else.
	Handle(ctx context.Context, order string) (say string, mine bool, err error)
}

type Core struct {
	Cfg      *config.Config
	Jobs     *jobs.Store
	Notifier notify.Announcer // nil: results wait until asked for
	Log      *log.Logger
	Run      RunFunc
	Watcher  Watcher // nil: everything free-form goes to Claude

	once   sync.Once
	caller *text.Caller

	mu    sync.Mutex
	state map[string]string // job id -> "waiting" | "sync" | "deferred"
}

// Reply is what to say; Confirm is set when the command needs a yes first.
type Reply struct {
	Speech   string
	Confirm  *config.Command
	Deferred bool // still running; the result comes later
	End      bool // nothing was asked back: close the session, so a movie is not taken for orders
}

func (c *Core) run() RunFunc {
	if c.Run != nil {
		return c.Run
	}
	return runner.Run
}

func (c *Core) logf(f string, a ...any) {
	if c.Log != nil {
		c.Log.Printf(f, a...)
	}
}

// Handle interprets one utterance.
func (c *Core) Handle(utterance string) Reply {
	c.once.Do(func() { c.caller = text.NewCaller(append([]string{c.Cfg.Name}, c.Cfg.Aliases...)...) })
	u := c.caller.Strip(utterance)
	if u == "" && strings.TrimSpace(utterance) != "" {
		return Reply{Speech: "Dime."} // just the name
	}
	if u == "" {
		return Reply{Speech: "No escuché la orden. Intenta de nuevo."}
	}
	if cmd := router.Find(c.Cfg.Commands, u); cmd != nil && c.Cfg.Has(config.SkillCommands) {
		c.logf("command %s <- %q", cmd.Name, u)
		if cmd.Confirm {
			return Reply{Speech: fmt.Sprintf("¿Seguro que quieres %s? Di sí o no.", describe(cmd)), Confirm: cmd}
		}
		return c.Do(cmd)
	}
	if c.Watcher != nil {
		return c.Watch(u)
	}
	c.logf("claude <- %q", u)
	return c.Delegate(u)
}

// Watch offers the order to the watcher, and to Claude if it is about something else.
func (c *Core) Watch(u string) Reply {
	var mine atomic.Bool
	rep := c.async(u, time.Duration(c.Cfg.Claude.TimeoutMin)*time.Minute, func(ctx context.Context) (string, error) {
		wctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		say, ok, err := c.Watcher.Handle(wctx, u)
		cancel()
		if !ok && err == nil {
			c.logf("claude <- %q", u)
			return c.ask(ctx, u)
		}
		mine.Store(true)
		return text.Speakable(say, 400), err
	})
	rep.End = mine.Load() && !rep.Deferred && !strings.HasSuffix(rep.Speech, "?")
	return rep
}

func describe(cmd *config.Command) string {
	if cmd.Help != "" {
		return strings.TrimSuffix(cmd.Help, ".")
	}
	return cmd.Phrases[0]
}

// Do runs a command, answering in time for Alexa; slow ones finish in the background.
func (c *Core) Do(cmd *config.Command) Reply {
	if cmd.Builtin == "jobs" {
		return Reply{Speech: c.JobsSpeech()}
	}
	label := "comando: " + describe(cmd)
	return c.async(label, time.Duration(cmd.TimeoutSec)*time.Second, func(ctx context.Context) (string, error) {
		return c.Exec(ctx, cmd)
	})
}

// Exec runs a command synchronously and returns what to say about it.
func (c *Core) Exec(ctx context.Context, cmd *config.Command) (string, error) {
	timeout := time.Duration(cmd.TimeoutSec) * time.Second
	switch cmd.Builtin {
	case "machines":
		out, err := c.run()(ctx, []string{"dm", "ls"}, "", timeout)
		if err != nil {
			return "No pude leer el estado de las máquinas.", err
		}
		return machines.Speech(machines.Parse(out)), nil
	case "jobs":
		return c.JobsSpeech(), nil
	}
	out, err := c.run()(ctx, cmd.Run, "", timeout)
	if err != nil {
		c.logf("command %s failed: %v: %s", cmd.Name, err, out)
		detail := out
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Sprintf("Falló %s: %s", describe(cmd), text.Speakable(detail, 200)), err
	}
	if cmd.Reply != "" {
		return cmd.Reply, nil
	}
	if out == "" {
		return "Listo.", nil
	}
	return text.Speakable(out, 300), nil
}

// Delegate hands a free-form request to Claude.
func (c *Core) Delegate(prompt string) Reply {
	return c.async(prompt, time.Duration(c.Cfg.Claude.TimeoutMin)*time.Minute, func(ctx context.Context) (string, error) {
		return c.ask(ctx, prompt)
	})
}

func (c *Core) ask(ctx context.Context, prompt string) (string, error) {
	if !c.Cfg.Has(config.SkillClaude) {
		return "Eso no lo tengo activado.", nil
	}
	cl := c.Cfg.Claude
	argv := append([]string{cl.Bin, "-p", prompt, "--append-system-prompt", cl.SystemPrompt}, cl.Args...)
	out, err := c.run()(ctx, argv, cl.Cwd, time.Duration(cl.TimeoutMin)*time.Minute)
	if err != nil {
		c.logf("claude failed: %v: %s", err, out)
		return "No pude terminar eso: " + text.Speakable(firstNonEmpty(out, err.Error()), 200), err
	}
	if out == "" {
		out = "Listo."
	}
	return text.Speakable(out, 600), nil
}

// async starts work as a job and waits up to sync_wait_sec for it. If it is done, its
// result is the answer; otherwise the answer is "on it" and the result is announced
// (or kept for "¿qué pasó?") when it finishes.
func (c *Core) async(label string, timeout time.Duration, work jobs.Work) Reply {
	c.mu.Lock()
	if c.state == nil {
		c.state = map[string]string{}
	}
	c.mu.Unlock()

	j := c.Jobs.Start(label, timeout, work, c.finished)
	c.mu.Lock()
	if _, done := c.state[j.ID]; !done {
		c.state[j.ID] = "waiting"
	}
	c.mu.Unlock()

	got := c.Jobs.Wait(j.ID, time.Duration(c.Cfg.Claude.SyncWaitSec)*time.Second)

	c.mu.Lock()
	defer c.mu.Unlock()
	if got.Status != jobs.Running {
		delete(c.state, j.ID)
		c.Jobs.MarkTold(j.ID)
		return Reply{Speech: got.Result}
	}
	c.state[j.ID] = "deferred"
	if c.Notifier != nil {
		return Reply{Speech: "En eso estoy. Te aviso cuando termine.", Deferred: true}
	}
	return Reply{Speech: "En eso estoy. En un rato pregúntame qué pasó.", Deferred: true}
}

// finished runs when a job ends; only jobs already answered with "on it" are announced.
func (c *Core) finished(j *jobs.Job) {
	c.mu.Lock()
	st := c.state[j.ID]
	if st != "deferred" {
		// Finished before async decided: async sees it done and answers it directly.
		c.state[j.ID] = "early"
		c.mu.Unlock()
		return
	}
	delete(c.state, j.ID)
	c.mu.Unlock()

	if c.Notifier == nil {
		return
	}
	speech := c.Cfg.Name + ": " + text.Speakable(j.Result, 400)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.Notifier.Announce(ctx, speech); err != nil {
		c.logf("announce failed: %v", err)
		return
	}
	// A notifier that shortens the result leaves it for "¿qué pasó?".
	if m, ok := c.Notifier.(interface{ MaxLen() int }); ok && len([]rune(speech)) > m.MaxLen() {
		return
	}
	c.Jobs.MarkTold(j.ID)
}

// JobsSpeech reports results not heard yet and how many jobs are still running.
func (c *Core) JobsSpeech() string {
	fresh, running := c.Jobs.Report()
	var parts []string
	if n := len(fresh); n > 3 {
		parts = append(parts, fmt.Sprintf("Terminaron %d tareas; te cuento las últimas tres.", n))
		fresh = fresh[n-3:]
	}
	for _, j := range fresh {
		parts = append(parts, fmt.Sprintf("Sobre %s: %s", text.Speakable(j.Prompt, 60), text.Speakable(j.Result, 250)))
	}
	switch len(running) {
	case 0:
	case 1:
		parts = append(parts, "Sigo con una tarea: "+text.Speakable(running[0].Prompt, 60)+".")
	default:
		parts = append(parts, fmt.Sprintf("Sigo con %d tareas.", len(running)))
	}
	if len(parts) == 0 {
		return "No hay novedades."
	}
	return strings.Join(parts, " ")
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
