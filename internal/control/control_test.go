package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	dir, err := os.MkdirTemp("", "b") // socket paths must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "c.sock")
	if _, err := Call(context.Background(), path, Request{Op: "say"}); !errors.Is(err, ErrNotRunning) {
		t.Errorf("without a server: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	echo := func(r Request) Response {
		if r.Op == "bad" {
			return Response{Error: "no"}
		}
		return Response{Text: r.Text + "!"}
	}
	if err := Serve(ctx, path, echo); err != nil {
		t.Fatal(err)
	}
	if r, err := Call(ctx, path, Request{Op: "say", Text: "hola"}); err != nil || r.Text != "hola!" {
		t.Errorf("%+v, %v", r, err)
	}
	if _, err := Call(ctx, path, Request{Op: "bad"}); err == nil {
		t.Error("the error was lost")
	}
	if err := Serve(ctx, path, echo); err == nil {
		t.Error("a second server took the socket")
	}
}
