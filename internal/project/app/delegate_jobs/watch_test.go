package delegate_jobs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatchLogStreamsAppendedLines(t *testing.T) {
	dir := t.TempDir()
	jobID := "job-watch-1"
	logPath := filepath.Join(dir, jobID+".log")

	var out bytes.Buffer
	var terminal atomic.Bool

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- WatchLog(ctx, jobID, &out, terminal.Load, WatchOptions{
			LogDir:       dir,
			PollInterval: 10 * time.Millisecond,
		})
	}()

	// Give watcher a moment to wait for file creation
	time.Sleep(30 * time.Millisecond)

	// Append line 1
	if err := AppendJobLogInDir(dir, jobID, "line 1: start"); err != nil {
		t.Fatalf("append line 1: %v", err)
	}

	time.Sleep(30 * time.Millisecond)

	// Append line 2
	if err := AppendJobLogInDir(dir, jobID, "line 2: running"); err != nil {
		t.Fatalf("append line 2: %v", err)
	}

	time.Sleep(30 * time.Millisecond)

	// Append line 3
	if err := AppendJobLogInDir(dir, jobID, "line 3: done"); err != nil {
		t.Fatalf("append line 3: %v", err)
	}

	// Mark terminal
	terminal.Store(true)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("WatchLog returned error: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("WatchLog did not exit after terminal=true")
	}

	got := out.String()
	want := "line 1: start\nline 2: running\nline 3: done\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	_ = os.Remove(logPath)
}

func TestWatchLogExitsOnContextCancellation(t *testing.T) {
	dir := t.TempDir()
	jobID := "job-watch-timeout"

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	var out bytes.Buffer
	err := WatchLog(ctx, jobID, &out, func() bool { return false }, WatchOptions{
		LogDir:       dir,
		PollInterval: 10 * time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("expected context error, got %v", err)
	}
}
