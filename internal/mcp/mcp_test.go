package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/core"
	"github.com/chsotelo/echo-dot-custom/internal/jobs"
)

func TestServe(t *testing.T) {
	cfg := &config.Config{Commands: []config.Command{
		{Name: "wake_pc", Help: "Wake the PC", Phrases: []string{"prende la pc"}, Run: []string{"dm", "wake", "pc"}, Reply: "PC prendiendo.", TimeoutSec: 5},
	}}
	st, _ := jobs.Open(t.TempDir())
	var ran []string
	c := &core.Core{Cfg: cfg, Jobs: st, Run: func(_ context.Context, argv []string, _ string, _ time.Duration) (string, error) {
		ran = argv
		return "", nil
	}}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"wake_pc","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"nope"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"bogus"}`,
	}, "\n")
	var out bytes.Buffer
	if err := (&Server{Core: c, Version: "t"}).Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("want 5 responses (notification gets none), got %d:\n%s", len(lines), out.String())
	}
	var resp []map[string]any
	for _, l := range lines {
		var m map[string]any
		json.Unmarshal([]byte(l), &m)
		resp = append(resp, m)
	}
	if v := resp[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-11-25" {
		t.Errorf("version %v", v)
	}
	tools := resp[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != "wake_pc" {
		t.Errorf("tools %v", tools)
	}
	res := resp[2]["result"].(map[string]any)
	if res["isError"] != false || strings.Join(ran, " ") != "dm wake pc" {
		t.Errorf("call %v ran %v", res, ran)
	}
	if resp[3]["error"] == nil || resp[4]["error"] == nil {
		t.Errorf("unknown tool/method not errors: %v %v", resp[3], resp[4])
	}
}
