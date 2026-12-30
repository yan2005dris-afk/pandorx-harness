package delegation

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// WorkerSpawnerExec launches a detached pandorx worker process to consume
// queued background delegation jobs.
type WorkerSpawnerExec struct {
	workspaceDir string
	dbPath       string

	execCommand func(ctx context.Context, name string, args ...string) *exec.Cmd
	startCmd    func(cmdFactory func() *exec.Cmd) (int, error)
}

// Compile-time assertion that WorkerSpawnerExec implements orchdelegation.RunnerStarter.
var _ DelegationRunnerStarter = (*WorkerSpawnerExec)(nil)

// NewWorkerSpawnerExec builds an executor-based worker spawner for the given
// workspace and database path.
func NewWorkerSpawnerExec(workspaceDir, dbPath string) *WorkerSpawnerExec {
	return &WorkerSpawnerExec{
		workspaceDir: workspaceDir,
		dbPath:       dbPath,
		// Note: The worker runs detached as an independent background process.
		// It must survive client disconnection and request completion, so
		// it must not be bound to transient request contexts.
		execCommand: func(_ context.Context, name string, args ...string) *exec.Cmd {
			return exec.Command(name, args...)
		},
		startCmd: startDetachedProcess,
	}
}

// buildArgs formats the fixed arguments for launching the detached worker.
// Nothing from the MCP client (role, task, skills) may reach the arguments.
func (s *WorkerSpawnerExec) buildArgs(concurrency int) []string {
	return []string{"worker", "--once", "--concurrency", strconv.Itoa(concurrency)}
}

// EnsureRunner starts a detached one-shot worker for queued work.
func (s *WorkerSpawnerExec) EnsureRunner(ctx context.Context, queued int) (DelegationRunnerStart, error) {
	if queued <= 0 {
		return DelegationRunnerStart{Started: false}, nil
	}

	if os.Getenv("PANDORX_NO_AUTOSTART") == "1" {
		return DelegationRunnerStart{Started: false}, nil
	}

	executable, err := os.Executable()
	if err != nil {
		return DelegationRunnerStart{Started: false}, fmt.Errorf("resolve executable: %w", err)
	}

	concurrency, err := ResolveWorkerConcurrency(WorkerConcurrencyRequest{Queued: queued, ScaleToQueue: true})
	if err != nil {
		return DelegationRunnerStart{Started: false}, fmt.Errorf("resolve worker concurrency: %w", err)
	}
	args := s.buildArgs(concurrency)

	start, err := s.start(executable, args)
	if err != nil {
		return DelegationRunnerStart{Started: false}, err
	}
	return start, nil
}

// start launches the detached worker with its log attached.
func (s *WorkerSpawnerExec) start(executable string, args []string) (DelegationRunnerStart, error) {
	logDir := filepath.Dir(s.dbPath)
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return DelegationRunnerStart{Started: false}, fmt.Errorf("create worker log dir: %w", err)
	}
	logPath := filepath.Join(logDir, "worker.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return DelegationRunnerStart{Started: false}, fmt.Errorf("open worker log file: %w", err)
	}

	buildCmd := func() *exec.Cmd {
		c := s.execCommand(context.Background(), executable, args...)
		c.Dir = s.workspaceDir
		c.Env = append(os.Environ(),
			"PANDORX_DB="+s.dbPath,
			// The worker resolves its workspace from the flag, then from this
			// variable, then from its working directory. The working
			// directory is set above, but the worker changes it while it
			// runs, and the variable says the same thing without depending
			// on where the process happens to be standing.
			worktree.WorkspaceEnvVar+"="+s.workspaceDir,
		)
		// The worker reads no input. Leaving Stdin unset connects the null
		// device to it, so the child never holds the stdin of the server,
		// which in the stdio transport carries the MCP protocol.
		c.Stdin = nil
		c.Stdout = logFile
		c.Stderr = logFile
		return c
	}

	pid, err := s.startCmd(buildCmd)
	_ = logFile.Close()
	if err != nil {
		return DelegationRunnerStart{Started: false}, fmt.Errorf("start worker: %w", err)
	}

	return DelegationRunnerStart{Started: true, PID: pid}, nil
}
