package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
)

func TestPrepareJobTempDir(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	ctx, cleanup, err := prepareJobTempDir(context.Background(), "job-123")
	if err != nil {
		t.Fatal(err)
	}
	dir := cliexec.TempDirFrom(ctx)
	if dir != filepath.Join(os.Getenv("PANDORX_HOME"), "tmp", "job-123") {
		t.Fatalf("dir = %q", dir)
	}
	if err := os.WriteFile(filepath.Join(dir, "artifact"), []byte("x"), 0o644); err != nil {
		t.Fatalf("job temp dir is not writable: %v", err)
	}
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("cleanup must remove the job temp dir")
	}
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`} {
		if _, _, err := prepareJobTempDir(context.Background(), bad); err == nil {
			t.Fatalf("job id %q must be rejected", bad)
		}
	}
}

func TestSweepStaleJobTempDirs(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for name, age := range map[string]time.Duration{"old": 48 * time.Hour, "fresh": time.Hour} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := sweepStaleJobTempDirs(root, 24*time.Hour, now)
	if err != nil || removed != 1 {
		t.Fatalf("removed = %d, err = %v; want 1", removed, err)
	}
	if _, err := os.Stat(filepath.Join(root, "fresh")); err != nil {
		t.Fatal("a fresh job temp dir must be kept")
	}
	if n, err := sweepStaleJobTempDirs(filepath.Join(root, "missing"), time.Hour, now); n != 0 || err != nil {
		t.Fatalf("missing root: %d, %v", n, err)
	}
}
