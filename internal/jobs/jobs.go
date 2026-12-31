// Package jobs runs long requests in the background and remembers their results, so a
// voice reply can say "on it" and the outcome can be announced or asked for later.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Status string

const (
	Running Status = "running"
	Done    Status = "done"
	Failed  Status = "failed"
)

type Job struct {
	ID       string    `json:"id"`
	Prompt   string    `json:"prompt"`
	Status   Status    `json:"status"`
	Result   string    `json:"result,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	Told     bool      `json:"told"` // the result was already spoken to the user
}

// Store keeps the last jobs in memory and in <dir>/jobs.json.
type Store struct {
	mu   sync.Mutex
	path string
	jobs []*Job
	done map[string]chan struct{}
	seq  int
	keep int
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "jobs.json"), done: map[string]chan struct{}{}, keep: 50}
	b, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(b, &s.jobs)
	}
	for _, j := range s.jobs {
		if j.Status == Running { // the process died while it ran
			j.Status, j.Result = Failed, "Se interrumpió porque el programa se reinició."
		}
	}
	return s, nil
}

// Work runs a job and returns its spoken result.
type Work func(ctx context.Context) (string, error)

// Start runs work in the background. onDone is called once it finishes.
func (s *Store) Start(prompt string, timeout time.Duration, work Work, onDone func(*Job)) *Job {
	s.mu.Lock()
	s.seq++
	j := &Job{ID: fmt.Sprintf("%d-%d", time.Now().UnixNano(), s.seq), Prompt: prompt, Status: Running, Started: time.Now()}
	ch := make(chan struct{})
	s.jobs = append(s.jobs, j)
	s.done[j.ID] = ch
	s.saveLocked()
	s.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := work(ctx)
		s.mu.Lock()
		j.Finished = time.Now()
		if err != nil {
			j.Status = Failed
			if res == "" {
				res = err.Error()
			}
		} else {
			j.Status = Done
		}
		j.Result = res
		s.saveLocked()
		close(ch)
		delete(s.done, j.ID)
		cp := *j
		s.mu.Unlock()
		if onDone != nil {
			onDone(&cp)
		}
	}()
	return j
}

// Wait blocks until the job finishes or d passes, and returns a snapshot of it.
func (s *Store) Wait(id string, d time.Duration) Job {
	s.mu.Lock()
	ch := s.done[id]
	s.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		case <-time.After(d):
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.ID == id {
			return *j
		}
	}
	return Job{}
}

// MarkTold records that a job's result was spoken.
func (s *Store) MarkTold(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.ID == id {
			j.Told = true
		}
	}
	s.saveLocked()
}

// Report returns finished jobs not yet told (marking them told) and running jobs.
func (s *Store) Report() (fresh, running []Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		switch {
		case j.Status == Running:
			running = append(running, *j)
		case !j.Told:
			j.Told = true
			fresh = append(fresh, *j)
		}
	}
	s.saveLocked()
	return fresh, running
}

// List returns a snapshot of all remembered jobs, newest last.
func (s *Store) List() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, len(s.jobs))
	for i, j := range s.jobs {
		out[i] = *j
	}
	return out
}

func (s *Store) saveLocked() {
	if n := len(s.jobs); n > s.keep {
		s.jobs = s.jobs[n-s.keep:]
	}
	b, err := json.MarshalIndent(s.jobs, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}
