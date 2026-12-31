package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(s), 0o600)
	return p
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(write(t, `{"skill_id":"x","commands":[{"name":"a","phrases":["hola"],"run":["true"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:7474" || c.Claude.Bin != "claude" || c.Commands[0].TimeoutSec != 30 || c.Claude.SyncWaitSec != 7 {
		t.Errorf("defaults not filled: %+v", c)
	}
}

func TestValidate(t *testing.T) {
	bad := map[string]string{
		"no skill id":     `{"commands":[]}`,
		"bad name":        `{"skill_id":"x","commands":[{"name":"Bad Name","phrases":["a"],"run":["true"]}]}`,
		"duplicate":       `{"skill_id":"x","commands":[{"name":"a","phrases":["a"],"run":["true"]},{"name":"a","phrases":["b"],"run":["true"]}]}`,
		"no phrases":      `{"skill_id":"x","commands":[{"name":"a","run":["true"]}]}`,
		"run and builtin": `{"skill_id":"x","commands":[{"name":"a","phrases":["a"],"run":["true"],"builtin":"jobs"}]}`,
		"neither":         `{"skill_id":"x","commands":[{"name":"a","phrases":["a"]}]}`,
		"unknown builtin": `{"skill_id":"x","commands":[{"name":"a","phrases":["a"],"builtin":"rm"}]}`,
	}
	for name, js := range bad {
		if _, err := Load(write(t, js)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Load(write(t, `{"skip_verify":true,"commands":[]}`)); err != nil {
		t.Errorf("skip_verify without skill id: %v", err)
	}
	if _, err := Load(write(t, `{`)); err == nil || !strings.Contains(err.Error(), "c.json") {
		t.Errorf("bad json error: %v", err)
	}
}
