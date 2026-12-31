// Package runner executes commands with a timeout and returns their combined output.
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

// Run executes argv (no shell) in dir and returns trimmed stdout+stderr.
func Run(ctx context.Context, argv []string, dir string, timeout time.Duration) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("empty command")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	s := strings.TrimSpace(out.String())
	if ctx.Err() == context.DeadlineExceeded {
		return s, fmt.Errorf("%s: timed out after %s", argv[0], timeout)
	}
	if err != nil {
		return s, fmt.Errorf("%s: %w", argv[0], err)
	}
	return s, nil
}
