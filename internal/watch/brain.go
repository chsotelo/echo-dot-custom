package watch

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed prompt.txt
var prompt string

// Thinker answers one message with one JSON object, or nil when it could not in time.
type Thinker interface {
	Ask(ctx context.Context, msg string, limit time.Duration) map[string]any
	Note(who, said string)
	Close()
}

// Brain is a small Claude model kept running through the Claude Code CLI, with no tools: it
// only reads what was said and answers with JSON. Keeping it open saves seconds per order.
type Brain struct {
	Bin, Model string
	Name       string // how the assistant is called
	Accent     string // the Spanish it speaks
	Dir        string // an empty working directory

	mu     sync.Mutex
	p      *process
	turns  int
	recent []string
}

type process struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out chan string // closed when the process ends
}

// maxTurns restarts the conversation now and then, so that it stays short and fast.
const maxTurns = 40

func (b *Brain) start() error {
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return err
	}
	dir, err := filepath.Abs(b.Dir)
	if err != nil {
		return err
	}
	system := strings.NewReplacer("{{NAME}}", b.Name, "{{ACCENT}}", b.Accent).Replace(prompt)
	cmd := exec.Command(b.Bin, "-p", "--model", b.Model,
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--tools", "", "--setting-sources", "", "--strict-mcp-config",
		"--disable-slash-commands", "--no-session-persistence", "--system-prompt", system)
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p := &process{cmd: cmd, in: in, out: make(chan string, 1)}
	go func() {
		defer close(p.out)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 8<<20)
		for sc.Scan() {
			var m struct {
				Type    string `json:"type"`
				IsError bool   `json:"is_error"`
				Result  string `json:"result"`
			}
			if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "result" {
				continue
			}
			if m.IsError {
				m.Result = ""
			}
			p.out <- m.Result
		}
		io.Copy(io.Discard, out)
		cmd.Wait()
	}()
	b.p, b.turns = p, 0
	return nil
}

func (b *Brain) stop() {
	if p := b.p; p != nil {
		b.p = nil
		p.cmd.Process.Kill()
		go func() { // let the reader finish
			for range p.out {
			}
		}()
	}
}

// Close ends the model's process.
func (b *Brain) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stop()
}

// Note remembers the last few turns, for when the process has to start again.
func (b *Brain) Note(who, said string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recent = append(b.recent, clip(who+": "+said, 300))
	if n := len(b.recent); n > 8 {
		b.recent = b.recent[n-8:]
	}
}

// Ask sends one message and waits for its JSON answer.
func (b *Brain) Ask(ctx context.Context, msg string, limit time.Duration) map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.p != nil && b.turns >= maxTurns {
		b.stop()
	}
	if b.p == nil {
		if b.start() != nil {
			return nil
		}
		if len(b.recent) > 0 {
			msg = "Antes en la conversación:\n" + strings.Join(b.recent, "\n") + "\n\n" + msg
		}
	}
	b.turns++
	line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": msg}})
	if _, err := b.p.in.Write(append(line, '\n')); err != nil {
		b.stop()
		return nil
	}
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case s, ok := <-b.p.out:
		if !ok {
			b.p = nil
			return nil
		}
		return object(s)
	case <-t.C:
	case <-ctx.Done():
	}
	b.stop() // a late answer must not reply to the next order
	return nil
}

func object(s string) map[string]any {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(s[i:j+1]), &m) != nil {
		return nil
	}
	return m
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
