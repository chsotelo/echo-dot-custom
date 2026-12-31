// Package runner executes commands with a timeout and returns what they print.
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Run executes argv (no shell) in dir and returns its trimmed output. What it prints as an
// error or a warning is added only when it fails, or when there is nothing else to tell.
func Run(ctx context.Context, argv []string, dir string, timeout time.Duration) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("empty command")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	var out, warn bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &warn
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if err != nil || s == "" {
		s = strings.TrimSpace(s + "\n" + warn.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		return s, fmt.Errorf("%s: timed out after %s", argv[0], timeout)
	}
	if err != nil {
		return s, fmt.Errorf("%s: %w", argv[0], err)
	}
	return s, nil
}
