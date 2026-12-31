// Package mcp exposes the voice commands as MCP tools over stdio (JSON-RPC 2.0, one
// message per line), so any MCP client can drive the same actions as the voice skill.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/chsotelo/echo-dot-custom/internal/config"
	"github.com/chsotelo/echo-dot-custom/internal/core"
)

// orderTool cannot clash with a command: their names have no capitals.
const orderTool = "sayOrder"

const protocolVersion = "2025-11-25"

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type Server struct {
	Core    *core.Core
	Version string
	Order   func(ctx context.Context, text string) (string, error) // any order, in plain words
	mu      sync.Mutex
}

// Serve reads requests from r and writes responses to w until r ends.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			s.write(enc, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{-32700, "parse error"}})
			continue
		}
		if len(req.ID) == 0 { // notification
			continue
		}
		res, e := s.handle(ctx, req)
		s.write(enc, rpcResp{JSONRPC: "2.0", ID: req.ID, Result: res, Error: e})
	}
	return sc.Err()
}

func (s *Server) write(enc *json.Encoder, v rpcResp) {
	s.mu.Lock()
	defer s.mu.Unlock()
	enc.Encode(v)
}

func (s *Server) handle(ctx context.Context, req rpcReq) (any, *rpcErr) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(req.Params, &p)
		v := p.ProtocolVersion
		if v == "" {
			v = protocolVersion
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "echo-dot-custom", "version": s.Version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.tools()}, nil
	case "tools/call":
		var p struct {
			Name string `json:"name"`
			Args struct {
				Text string `json:"text"`
			} `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcErr{-32602, "invalid params"}
		}
		if p.Name == orderTool && s.Order != nil {
			out, err := s.Order(ctx, p.Args.Text)
			if err != nil {
				out = err.Error()
			}
			return content(out, err), nil
		}
		return s.call(ctx, p.Name)
	}
	return nil, &rpcErr{-32601, "method not found: " + req.Method}
}

func (s *Server) tools() []tool {
	empty := map[string]any{"type": "object", "properties": map[string]any{}}
	var ts []tool
	if s.Order != nil {
		ts = append(ts, tool{Name: orderTool, Description: "Give an order in plain Spanish, as if spoken: films, videos, player controls, fixed commands.",
			InputSchema: map[string]any{"type": "object", "required": []string{"text"}, "properties": map[string]any{"text": map[string]any{"type": "string"}}}})
	}
	if !s.Core.Cfg.Has(config.SkillCommands) {
		return ts
	}
	for _, c := range s.Core.Cfg.Commands {
		d := c.Help
		if d == "" {
			d = "Voice command: " + c.Phrases[0]
		}
		if c.Confirm {
			d += " (destructive: confirm with the user first)"
		}
		ts = append(ts, tool{Name: c.Name, Description: d, InputSchema: empty})
	}
	return ts
}

func (s *Server) call(ctx context.Context, name string) (any, *rpcErr) {
	cmd := s.Core.Cfg.Find(name)
	if cmd == nil || !s.Core.Cfg.Has(config.SkillCommands) {
		return nil, &rpcErr{-32602, fmt.Sprintf("unknown tool %q", name)}
	}
	out, err := s.Core.Exec(ctx, cmd)
	return content(out, err), nil
}

func content(text string, err error) map[string]any {
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": err != nil}
}
