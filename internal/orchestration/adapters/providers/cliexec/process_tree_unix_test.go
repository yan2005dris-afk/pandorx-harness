//go:build unix

package cliexec_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
)

const (
	processTreeRoleEnv = "PANDORX_CLIEXEC_PROCESS_TREE_ROLE"
	processTreeDirEnv  = "PANDORX_CLIEXEC_PROCESS_TREE_DIR"
)

func TestRunCancellationStopsManagedProcessTree(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	runResult := make(chan error, 1)
	go func() {
		_, err := cliexec.Run(ctx, cliexec.Spec{
			Bin:  os.Args[0],
			Args: []string{"-test.run=^TestCliexecProcessTreeHelper$"},
			Env:  []string{processTreeRoleEnv + "=parent", processTreeDirEnv + "=" + dir},
		})
		runResult <- err
		close(runDone)
	}()

	stopFile := filepath.Join(dir, "stop")
	t.Cleanup(func() {
		cancel()
		if err := os.WriteFile(stopFile, []byte("stop"), 0o600); err != nil {
			t.Errorf("stop the controlled child during cleanup: %v", err)
		}
		select {
		case <-runDone:
		case <-time.After(4 * time.Second):
			t.Error("cliexec.Run did not return during cleanup")
		}
		if _, err := os.Stat(filepath.Join(dir, "child.heartbeat")); err == nil {
			waitForHeartbeatToStop(t, filepath.Join(dir, "child.heartbeat"), time.Second)
		}
	})

	parentHeartbeat := filepath.Join(dir, "parent.heartbeat")
	childHeartbeat := filepath.Join(dir, "child.heartbeat")
	waitForFile(t, filepath.Join(dir, "parent.pid"), 5*time.Second)
	waitForFile(t, filepath.Join(dir, "child.pid"), 5*time.Second)
	waitForHeartbeatChange(t, parentHeartbeat)
	waitForHeartbeatChange(t, childHeartbeat)

	cancel()
	select {
	case err := <-runResult:
		if err == nil {
			t.Fatal("expected cancellation error, got nil")
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) || runErr.Kind != cliexec.KindCanceled {
			t.Fatalf("expected canceled RunError, got %T: %v", err, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cliexec.Run remained blocked after cancellation while a descendant held its pipes")
	}

	assertHeartbeatStable(t, parentHeartbeat, 100*time.Millisecond)
	assertHeartbeatStable(t, childHeartbeat, 100*time.Millisecond)
}

func TestRunBoundsWaitForDetachedDescendant(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	runResult := make(chan error, 1)
	go func() {
		_, err := cliexec.Run(ctx, cliexec.Spec{
			Bin:  os.Args[0],
			Args: []string{"-test.run=^TestCliexecProcessTreeHelper$"},
			Env:  []string{processTreeRoleEnv + "=detached-parent", processTreeDirEnv + "=" + dir},
		})
		runResult <- err
		close(runDone)
	}()

	t.Cleanup(func() {
		cancel()
		if err := os.WriteFile(filepath.Join(dir, "stop"), []byte("stop"), 0o600); err != nil {
			t.Errorf("stop the controlled detached child during cleanup: %v", err)
		}
		select {
		case <-runDone:
		case <-time.After(4 * time.Second):
			t.Error("cliexec.Run did not return during cleanup")
		}
		if _, err := os.Stat(filepath.Join(dir, "child.heartbeat")); err == nil {
			waitForHeartbeatToStop(t, filepath.Join(dir, "child.heartbeat"), time.Second)
		}
	})

	parentHeartbeat := filepath.Join(dir, "parent.heartbeat")
	childHeartbeat := filepath.Join(dir, "child.heartbeat")
	waitForFile(t, filepath.Join(dir, "parent.pid"), 5*time.Second)
	waitForFile(t, filepath.Join(dir, "child.pid"), 5*time.Second)
	waitForHeartbeatChange(t, parentHeartbeat)
	waitForHeartbeatChange(t, childHeartbeat)

	cancel()
	select {
	case err := <-runResult:
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) || runErr.Kind != cliexec.KindCanceled {
			t.Fatalf("expected canceled RunError, got %T: %v", err, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cliexec.Run remained blocked by a detached descendant holding its pipes")
	}

	waitForHeartbeatChange(t, childHeartbeat)
	assertHeartbeatStable(t, parentHeartbeat, 100*time.Millisecond)
}

func TestCliexecProcessTreeHelper(t *testing.T) {
	role := os.Getenv(processTreeRoleEnv)
	if role == "" {
		return
	}
	dir := os.Getenv(processTreeDirEnv)
	switch role {
	case "parent", "detached-parent":
		child := exec.Command(os.Args[0], "-test.run=^TestCliexecProcessTreeHelper$")
		childRole := "child"
		if role == "detached-parent" {
			childRole = "detached-child"
			child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		}
		child.Env = append(os.Environ(), processTreeRoleEnv+"="+childRole, processTreeDirEnv+"="+dir)
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			t.Fatalf("start controlled child: %v", err)
		}
		defer func() {
			_ = os.WriteFile(filepath.Join(dir, "stop"), []byte("stop"), 0o600)
			_ = child.Wait()
		}()
		waitForFile(t, filepath.Join(dir, "child.pid"), 5*time.Second)
		runProcessHeartbeat(t, dir, "parent")
	case "child", "detached-child":
		runProcessHeartbeat(t, dir, "child")
	default:
		t.Fatalf("unknown process tree helper role %q", role)
	}
}

func runProcessHeartbeat(t *testing.T, dir, name string) {
	if err := os.WriteFile(filepath.Join(dir, name+".pid"), []byte(fmt.Sprint(os.Getpid())), 0o600); err != nil {
		t.Fatalf("write %s readiness: %v", name, err)
	}
	for count := 0; ; count++ {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		if err := os.WriteFile(filepath.Join(dir, name+".heartbeat"), []byte(fmt.Sprint(count)), 0o600); err != nil {
			t.Fatalf("write %s heartbeat: %v", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for readiness file %s", path)
}

func waitForHeartbeatChange(t *testing.T, path string) {
	t.Helper()
	initial := readHeartbeat(t, path)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if current := readHeartbeat(t, path); current != initial {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("heartbeat %s did not advance", path)
}

func assertHeartbeatStable(t *testing.T, path string, duration time.Duration) {
	t.Helper()
	initial := readHeartbeat(t, path)
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		if current := readHeartbeat(t, path); current != initial {
			t.Fatalf("managed process continued after cancellation: %s changed from %q to %q", path, initial, current)
		}
	}
}

func waitForHeartbeatToStop(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		initial := readHeartbeat(t, path)
		time.Sleep(50 * time.Millisecond)
		if current := readHeartbeat(t, path); current == initial {
			return
		}
	}
	t.Errorf("controlled child heartbeat %s did not stop during cleanup", path)
}

func readHeartbeat(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read heartbeat %s: %v", path, err)
	}
	return string(data)
}
