//go:build windows

package cliexec_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
)

const (
	windowsTreeRoleEnv = "PANDORX_CLIEXEC_WINDOWS_TREE_ROLE"
	windowsTreeDirEnv  = "PANDORX_CLIEXEC_WINDOWS_TREE_DIR"
)

// TestRunWindowsCancellationTerminatesJobTree starts a parent that spawns a
// descendant and cancels the context. The descendant inherits the Job Object,
// so it must die with the tree instead of surviving as an orphan.
func TestRunWindowsCancellationTerminatesJobTree(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		_, runErr = cliexec.Run(ctx, cliexec.Spec{
			Bin:  os.Args[0],
			Args: []string{"-test.run=^TestCliexecWindowsProcessTreeHelper$"},
			Env:  []string{windowsTreeRoleEnv + "=parent", windowsTreeDirEnv + "=" + dir},
		})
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
	})
	waitWindowsFile(t, childHeartbeat)

	cancel()
	select {
	case <-done:
		typedErr, ok := runErr.(*cliexec.RunError)
		if !ok || typedErr == nil || typedErr.Kind != cliexec.KindCanceled {
			t.Fatalf("cancellation error = %T %v", typedErr, runErr)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("cliexec.Run did not return after cancellation")
	}

	waitWindowsHeartbeatToStop(t, childHeartbeat, 5*time.Second)
}

// TestRunWindowsNormalExitKeepsDescendantsAlive pins the Unix-compatible
// behavior: without cancellation the Job Object is released without killing
// the descendants that outlive the command (for example, detached workers).
func TestRunWindowsNormalExitKeepsDescendantsAlive(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(dir, "stop"), []byte("stop"), 0o600)
	})
	_, err := cliexec.Run(context.Background(), cliexec.Spec{
		Bin:  os.Args[0],
		Args: []string{"-test.run=^TestCliexecWindowsProcessTreeHelper$"},
		Env:  []string{windowsTreeRoleEnv + "=exiting-parent", windowsTreeDirEnv + "=" + dir},
	})
	if err != nil {
		t.Fatalf("unexpected run error: %v", err)
	}

	childHeartbeat := filepath.Join(dir, "child.heartbeat")
	waitWindowsFile(t, childHeartbeat)
	waitWindowsHeartbeatChange(t, childHeartbeat, 2*time.Second)
}

func TestCliexecWindowsProcessTreeHelper(t *testing.T) {
	role := os.Getenv(windowsTreeRoleEnv)
	if role == "" {
		return
	}
	dir := os.Getenv(windowsTreeDirEnv)
	switch role {
	case "parent", "exiting-parent":
		child := exec.Command(os.Args[0], "-test.run=^TestCliexecWindowsProcessTreeHelper$")
		child.Env = windowsTreeEnv(dir, "descendant")
		if role == "parent" {
			// Hold the output pipes so cancellation also exercises the
			// WaitDelay path when the tree is not terminated.
			child.Stdout, child.Stderr = os.Stdout, os.Stderr
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		waitWindowsFile(t, filepath.Join(dir, "child.heartbeat"))
		if role == "exiting-parent" {
			return
		}
		select {}
	case "descendant":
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
	default:
		t.Fatalf("unknown helper role %q", role)
	}
}

// windowsTreeEnv returns the inherited environment without stale helper
// variables plus the role and directory of the child. Windows environment
// names are case-insensitive and duplicate entries resolve unpredictably, so
// the inherited copies must be removed instead of shadowed.
func windowsTreeEnv(dir, role string) []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, windowsTreeRoleEnv) || strings.EqualFold(name, windowsTreeDirEnv) {
			continue
		}
		env = append(env, entry)
	}
	return append(env, windowsTreeRoleEnv+"="+role, windowsTreeDirEnv+"="+dir)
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

// waitWindowsHeartbeatChange waits until a living descendant advances its
// heartbeat file.
func waitWindowsHeartbeatChange(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	initial := readWindowsHeartbeat(t, path)
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); {
		if readWindowsHeartbeat(t, path) != initial {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("descendant heartbeat %s did not advance", path)
}

// waitWindowsHeartbeatToStop waits until the heartbeat file has not changed for
// a stability window: a living descendant rewrites it every few milliseconds.
func waitWindowsHeartbeatToStop(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := readWindowsHeartbeat(t, path)
	stableSince := time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		current := readWindowsHeartbeat(t, path)
		if current != last {
			last = current
			stableSince = time.Now()
			continue
		}
		if time.Since(stableSince) >= 250*time.Millisecond {
			return
		}
	}
	t.Fatalf("descendant heartbeat %s kept advancing after cancellation", path)
}

func readWindowsHeartbeat(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
