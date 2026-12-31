package jobs

import (
	"context"
	"testing"
	"time"
)

// Two processes can share the directory and start in the same second.
func TestIDsAreUniqueAcrossStores(t *testing.T) {
	dir := t.TempDir()
	run := func(result string) Job {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		j := s.Start("x", time.Second, func(context.Context) (string, error) { return result, nil }, nil)
		return s.Wait(j.ID, time.Second)
	}
	if a, b := run("uno"), run("dos"); a.Result != "uno" || b.Result != "dos" || a.ID == b.ID {
		t.Errorf("mixed up: %+v %+v", a, b)
	}
}
