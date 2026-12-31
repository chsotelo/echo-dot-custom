// Package control lets the command line talk to the running server through a private socket,
// so an order typed in a terminal behaves exactly like a spoken one.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Request asks the server for something: "say" with an order, or "pair".
type Request struct {
	Op   string `json:"op"`
	Text string `json:"text,omitempty"`
	Yes  string `json:"yes,omitempty"` // the command being confirmed
}

type Response struct {
	Text    string `json:"text"`
	Confirm string `json:"confirm,omitempty"` // needs a yes: name of the command
	Error   string `json:"error,omitempty"`
}

// ErrNotRunning means that no server is listening.
var ErrNotRunning = errors.New("butaca is not running (start it with: butaca serve)")

// Path is the socket inside the state directory.
func Path(stateDir string) string { return filepath.Join(stateDir, "control.sock") }

// Serve answers requests until ctx ends. Only the owner of the socket file can connect.
func Serve(ctx context.Context, path string, handle func(Request) Response) error {
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return errors.New("another butaca is already running")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600)
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetReadDeadline(time.Now().Add(5 * time.Second))
				var req Request
				if json.NewDecoder(io.LimitReader(c, 64<<10)).Decode(&req) != nil {
					return
				}
				json.NewEncoder(c).Encode(handle(req))
			}()
		}
	}()
	return nil
}

// Call sends one request to the running server.
func Call(ctx context.Context, path string, req Request) (Response, error) {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", path)
	if err != nil {
		return Response{}, ErrNotRunning
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return Response{}, err
	}
	var r Response
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return Response{}, fmt.Errorf("no answer: %w", err)
	}
	if r.Error != "" {
		return r, errors.New(r.Error)
	}
	return r, nil
}
