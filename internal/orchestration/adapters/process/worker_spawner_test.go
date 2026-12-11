package process

import (
	"context"
	"errors"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWorkerSpawnerExecConcurrency(t *testing.T) {
	tests := []struct {
		name        string
		queued      int
		envOverride string
		wantN       int
	}{
		{"queued 0 clamps to 1", 0, "", 1},
		{"queued 1 defaults to 5", 1, "", 5},
		{"queued 2 defaults to 5", 2, "", 5},
		{"queued 5 is 5", 5, "", 5},
		{"queued 9 clamps to 5", 9, "", 5},
		{"env override changes max and base", 9, "7", 7},
		{"env override base concurrency applied", 2, "7", 7},
		{"env override lower max clamps", 5, "2", 2},
		{"env override invalid ignored", 9, "invalid", 5},
		{"env override negative ignored", 9, "-1", 5},
		{"env override zero ignored", 9, "0", 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.envOverride != "" {
				t.Setenv("PANDORX_WORKER_CONCURRENCY", tt.envOverride)
			} else {
				t.Setenv("PANDORX_WORKER_CONCURRENCY", "")
			}
			got, err := delegate.ResolveWorkerConcurrency(delegate.WorkerConcurrencyRequest{ScaleToQueue: true, Queued: tt.queued})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.wantN {
				t.Errorf("ResolveWorkerConcurrency(queue=%d) = %d, want %d", tt.queued, got, tt.wantN)
			}
		})
	}
}

func TestWorkerSpawnerExecTable(t *testing.T) {
	fakeNow := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

	type execCall struct {
		name string
		args []string
		dir  string
		env  []string
	}

	tests := []struct {
		name          string
		queued        int
		noAutostart   string
		advanceClock  time.Duration
		preStart      bool
		execErr       error
		wantStarted   bool
		wantErr       bool
		wantExecCount int
		wantArgs      []string
	}{
		{
			name:          "queued 0 does not start worker",
			queued:        0,
			wantStarted:   false,
			wantExecCount: 0,
		},
		{
			name:          "PANDORX_NO_AUTOSTART=1 disables autostart",
			queued:        2,
			noAutostart:   "1",
			wantStarted:   false,
			wantExecCount: 0,
		},
		{
			name:          "normal start runs worker with fixed args and concurrency",
			queued:        2,
			wantStarted:   true,
			wantExecCount: 1,
			wantArgs:      []string{"worker", "--once", "--concurrency", "5"},
		},
		{
			name:          "rate-limiting throttle within 10s suppresses second start",
			queued:        1,
			preStart:      true,
			advanceClock:  5 * time.Second,
			wantStarted:   false,
			wantExecCount: 0,
		},
		{
			name:          "start allowed after 10s throttle elapsed",
			queued:        1,
			preStart:      true,
			advanceClock:  10 * time.Second,
			wantStarted:   true,
			wantExecCount: 1,
			wantArgs:      []string{"worker", "--once", "--concurrency", "5"},
		},
		{
			name:          "burst exceeding previous concurrency allows extra worker within 10s",
			queued:        6,
			preStart:      true,
			advanceClock:  2 * time.Second,
			wantStarted:   true,
			wantExecCount: 1,
			wantArgs:      []string{"worker", "--once", "--concurrency", "5"},
		},
		{
			name:          "exec start failure returns error",
			queued:        1,
			execErr:       errors.New("spawn failed"),
			wantErr:       true,
			wantExecCount: 1,
			wantArgs:      []string{"worker", "--once", "--concurrency", "5"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, ".pandorx", "pandorx.db")
			if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
				t.Fatalf("mkdir: %v", err)
			}

			if tt.noAutostart != "" {
				t.Setenv("PANDORX_NO_AUTOSTART", tt.noAutostart)
			} else {
				t.Setenv("PANDORX_NO_AUTOSTART", "")
			}
			t.Setenv("PANDORX_WORKER_CONCURRENCY", "")

			var recorded []execCall
			curTime := fakeNow

			spawner := NewWorkerSpawnerExec(dir, dbPath)
			spawner.now = func() time.Time { return curTime }
			spawner.execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
				cmd := exec.CommandContext(ctx, name, args...)
				return cmd
			}
			spawner.startCmd = func(cmdFactory func() *exec.Cmd) (int, error) {
				cmd := cmdFactory()
				recorded = append(recorded, execCall{
					name: cmd.Path,
					args: cmd.Args[1:],
					dir:  cmd.Dir,
					env:  cmd.Env,
				})
				if tt.execErr != nil {
					return 0, tt.execErr
				}
				return 9999, nil
			}

			if tt.preStart {
				_, err := spawner.EnsureRunner(context.Background(), 1)
				if err != nil {
					t.Fatalf("preStart EnsureRunner: %v", err)
				}
				recorded = nil // reset recorded calls
				curTime = curTime.Add(tt.advanceClock)
			}

			res, err := spawner.EnsureRunner(context.Background(), tt.queued)
			if (err != nil) != tt.wantErr {
				t.Fatalf("EnsureRunner err = %v, wantErr = %v", err, tt.wantErr)
			}
			if res.Started != tt.wantStarted {
				t.Errorf("res.Started = %v, want %v", res.Started, tt.wantStarted)
			}
			if tt.wantStarted && res.PID != 9999 {
				t.Errorf("res.PID = %d, want 9999", res.PID)
			}
			if len(recorded) != tt.wantExecCount {
				t.Fatalf("recorded calls = %d, want %d", len(recorded), tt.wantExecCount)
			}

			if tt.wantExecCount > 0 {
				call := recorded[0]
				if !reflect.DeepEqual(call.args, tt.wantArgs) {
					t.Errorf("cmd args = %v, want %v", call.args, tt.wantArgs)
				}
				if call.dir != dir {
					t.Errorf("cmd dir = %q, want %q", call.dir, dir)
				}
				foundDB := false
				for _, e := range call.env {
					if e == "PANDORX_DB="+dbPath {
						foundDB = true
					}
				}
				if !foundDB {
					t.Errorf("PANDORX_DB=%s not found in env: %v", dbPath, call.env)
				}

				// Check worker.log next to dbPath was created with 0600 permissions
				logPath := filepath.Join(filepath.Dir(dbPath), "worker.log")
				info, err := os.Stat(logPath)
				if err != nil {
					t.Errorf("stat worker.log error: %v", err)
				} else {
					perm := info.Mode().Perm()
					if perm != 0600 {
						t.Errorf("worker.log perm = %o, want 0600", perm)
					}
				}
			}
		})
	}
}

func TestWorkerSpawnerExecImplementsInterface(t *testing.T) {
	var _ orchdelegation.RunnerStarter = (*WorkerSpawnerExec)(nil)
}

// TestWorkerSpawnerExecConcurrentStartsOnlyOneWorker guards the throttle: two
// concurrent calls must not both start a worker. The MCP HTTP server handles
// requests concurrently, so two background delegations can reach EnsureRunner
// at the same time.
func TestWorkerSpawnerExecConcurrentStartsOnlyOneWorker(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "")
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "")

	spawner := NewWorkerSpawnerExec(dir, dbPath)
	spawner.now = func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) }
	spawner.execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, name, args...)
	}

	var mu sync.Mutex
	starts := 0
	release := make(chan struct{})
	spawner.startCmd = func(cmdFactory func() *exec.Cmd) (int, error) {
		mu.Lock()
		starts++
		mu.Unlock()
		// Hold the call inside the start so the other goroutine reaches the
		// throttle while this one is in flight.
		<-release
		return 9999, nil
	}

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = spawner.EnsureRunner(context.Background(), 1)
		}()
	}
	time.Sleep(150 * time.Millisecond)
	close(release)
	wg.Wait()

	mu.Lock()
	got := starts
	mu.Unlock()
	if got != 1 {
		t.Fatalf("concurrent EnsureRunner started %d workers, want 1", got)
	}
}

// TestWorkerSpawnerExecDoesNotInheritStdin checks that the detached worker does
// not inherit the stdin of the server: in the stdio transport that descriptor
// carries the MCP protocol.
func TestWorkerSpawnerExecDoesNotInheritStdin(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "")
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "")

	spawner := NewWorkerSpawnerExec(dir, dbPath)
	spawner.now = func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) }
	spawner.execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, name, args...)
	}

	var stdin io.Reader
	spawner.startCmd = func(cmdFactory func() *exec.Cmd) (int, error) {
		cmd := cmdFactory()
		stdin = cmd.Stdin
		return 9999, nil
	}

	if _, err := spawner.EnsureRunner(context.Background(), 1); err != nil {
		t.Fatalf("EnsureRunner: %v", err)
	}
	if stdin != nil {
		t.Fatal("the detached worker inherits stdin; the MCP stdio transport carries the protocol there")
	}
}

func TestWorkerSpawnerExecNoClientLeak(t *testing.T) {
	// S2: nothing from the MCP client (role, task, skills) may reach arguments or environment.
	spawner := NewWorkerSpawnerExec("/workspace", "/workspace/.pandorx/pandorx.db")
	concurrency, err := delegate.ResolveWorkerConcurrency(delegate.WorkerConcurrencyRequest{ScaleToQueue: true, Queued: 2})
	if err != nil {
		t.Fatal(err)
	}
	args := spawner.buildArgs(concurrency)
	for _, arg := range args {
		for _, forbidden := range []string{"implementer", "reviewer", "task", "skills"} {
			if strings.Contains(strings.ToLower(arg), forbidden) {
				t.Fatalf("forbidden client data in args: %s", arg)
			}
		}
	}
}

// TestTheWorkerSpawnerDeclaresTheWorkspaceToTheWorker proves that the
// detached worker receives the workspace of the server as a declared
// variable. The working directory of a detached process is not a promise about
// where the work belongs, and the worker changes its own directory while it
// runs.
func TestTheWorkerSpawnerDeclaresTheWorkspaceToTheWorker(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "")
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "")

	spawner := NewWorkerSpawnerExec(dir, dbPath)
	spawner.now = func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) }
	spawner.execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, name, args...)
	}

	var env []string
	var workDir string
	spawner.startCmd = func(cmdFactory func() *exec.Cmd) (int, error) {
		cmd := cmdFactory()
		env = cmd.Env
		workDir = cmd.Dir
		return 9999, nil
	}

	if _, err := spawner.EnsureRunner(context.Background(), 1); err != nil {
		t.Fatalf("EnsureRunner: %v", err)
	}

	want := orchdelegation.WorkspaceEnvVar + "=" + dir
	found := false
	for _, entry := range env {
		if entry == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the worker did not receive %q: %v", want, env)
	}
	if workDir != dir {
		t.Fatalf("the worker runs in %q, want the workspace %q", workDir, dir)
	}
}
