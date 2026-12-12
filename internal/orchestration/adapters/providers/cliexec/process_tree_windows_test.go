//go:build windows

package cliexec_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
)

const (
	windowsTreeRoleEnv = "PANDORX_CLIEXEC_WINDOWS_TREE_ROLE"
	windowsTreeDirEnv  = "PANDORX_CLIEXEC_WINDOWS_TREE_DIR"
)

func TestRunWindowsCancellationStopsDirectChildAndBoundsWait(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		_, runErr = cliexec.Run(ctx, cliexec.Spec{Bin: os.Args[0], Args: []string{"-test.run=^TestCliexecWindowsProcessTreeHelper$"}, Env: []string{windowsTreeRoleEnv + "=parent", windowsTreeDirEnv + "=" + dir}})
		close(done)
	}()
	childHeartbeat := filepath.Join(dir, "child.heartbeat")
	t.Cleanup(func() {
		cancel()
		_ = os.WriteFile(filepath.Join(dir, "stop"), []byte("stop"), 0o600)
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("cliexec.Run did not return during cleanup")
		}
		if _, err := os.Stat(childHeartbeat); err == nil {
			waitWindowsFile(t, filepath.Join(dir, "child.stopped"))
		}
	})
	waitWindowsFile(t, childHeartbeat)
	before := readWindowsHeartbeat(t, childHeartbeat)
	cancel()
	select {
	case <-done:
		typedErr, ok := runErr.(*cliexec.RunError)
		if !ok || typedErr == nil || typedErr.Kind != cliexec.KindCanceled {
			t.Fatalf("cancellation error = %T %v", typedErr, runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("direct child did not stop or WaitDelay did not bound descendant pipes")
	}
	time.Sleep(100 * time.Millisecond)
	if after := readWindowsHeartbeat(t, childHeartbeat); after == before {
		t.Fatalf("descendant heartbeat stopped with direct child: %q", after)
	}
	if err := os.WriteFile(filepath.Join(dir, "stop"), []byte("stop"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCliexecWindowsProcessTreeHelper(t *testing.T) {
	role := os.Getenv(windowsTreeRoleEnv)
	if role == "" {
		return
	}
	dir := os.Getenv(windowsTreeDirEnv)
	if role == "parent" {
		child := exec.Command(os.Args[0], "-test.run=^TestCliexecWindowsProcessTreeHelper$")
		child.Env = append(os.Environ(), windowsTreeRoleEnv+"=descendant", windowsTreeDirEnv+"="+dir)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		select {}
	}
	if role == "descendant" {
		for {
			if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
				_ = os.WriteFile(filepath.Join(dir, "child.stopped"), []byte("stopped"), 0o600)
				return
			}
			if err := os.WriteFile(filepath.Join(dir, "child.heartbeat"), []byte(time.Now().String()), 0o600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("unknown helper role %q", role)
}

func waitWindowsFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func readWindowsHeartbeat(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
