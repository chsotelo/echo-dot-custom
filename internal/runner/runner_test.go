package runner

import (
	"context"
	"os"
	"testing"
	"time"
)

// The test program itself plays the command, so that it works on every system.
func TestMain(m *testing.M) {
	switch os.Getenv("RUNNER_TEST") {
	case "warns":
		os.Stderr.WriteString("Warning: renew it")
		os.Stdout.WriteString("the answer\n")
	case "fails":
		os.Stdout.WriteString("half")
		os.Stderr.WriteString("the reason")
		os.Exit(3)
	default:
		os.Exit(m.Run())
	}
}

func TestWarningsAreNotTheAnswer(t *testing.T) {
	for mode, want := range map[string]string{"warns": "the answer", "fails": "half\nthe reason"} {
		t.Setenv("RUNNER_TEST", mode)
		got, err := Run(context.Background(), []string{os.Args[0]}, "", 10*time.Second)
		if got != want || (err != nil) != (mode == "fails") {
			t.Errorf("%s: %q, %v", mode, got, err)
		}
	}
}
