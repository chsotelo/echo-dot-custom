// Package tunnel keeps the program that connects Amazon with this computer running.
package tunnel

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"time"
)

// Keep runs argv until ctx ends, starting it again whenever it stops.
func Keep(ctx context.Context, argv []string, logf func(string, ...any)) {
	const lowest, highest = 2 * time.Second, time.Minute
	wait := lowest
	for ctx.Err() == nil {
		began := time.Now()
		err := run(ctx, argv, logf)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > highest {
			wait = lowest // it had been working
		}
		logf("tunnel stopped (%v); starting it again in %s", err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, highest)
	}
}

func run(ctx context.Context, argv []string, logf func(string, ...any)) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = 3 * time.Second
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	go func() {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			logf("tunnel: %s", sc.Text())
		}
		io.Copy(io.Discard, r)
	}()
	defer w.Close()
	return cmd.Run()
}
