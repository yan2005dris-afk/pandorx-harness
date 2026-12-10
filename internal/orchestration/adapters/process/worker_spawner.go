package process

import (
	"context"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// WorkerSpawnerExec launches a detached pandorx worker process to consume
// queued background delegation jobs.
type WorkerSpawnerExec struct {
	workspaceDir string
	dbPath       string

	mu              sync.Mutex
	lastStarted     time.Time
	lastConcurrency int
	starting        bool

	now         func() time.Time
	execCommand func(ctx context.Context, name string, args ...string) *exec.Cmd
	startCmd    func(cmdFactory func() *exec.Cmd) (int, error)
}

// Compile-time assertion that WorkerSpawnerExec implements orchdelegation.RunnerStarter.
var _ orchdelegation.RunnerStarter = (*WorkerSpawnerExec)(nil)

// NewWorkerSpawnerExec builds an executor-based worker spawner for the given
// workspace and database path.
func NewWorkerSpawnerExec(workspaceDir, dbPath string) *WorkerSpawnerExec {
	return &WorkerSpawnerExec{
		workspaceDir: workspaceDir,
		dbPath:       dbPath,
		now:          time.Now,
		// Note: The worker runs detached as an independent background process.
		// It must survive client disconnection and request completion, so
		// it must not be bound to transient request contexts.
		execCommand: func(_ context.Context, name string, args ...string) *exec.Cmd {
			return exec.Command(name, args...)
		},
		startCmd: startDetachedProcess,
	}
}

// computeWorkerConcurrency calculates the concurrency N clamped to 1..5 by default,
// or clamped to 1..Max where Max is overridden by PANDORX_WORKER_CONCURRENCY.
// In presence of queued tasks, it assigns at least default base concurrency (default 5)
// up to maxConcurrency, allowing workers to immediately absorb bursts. The worker
// itself also holds new jobs while free RAM is below its reserve.
func computeWorkerConcurrency(queued int) int {
	// One ceiling for the worker, its spawner and the saturation check.
	maxConcurrency := delegate.WorkerConcurrencyCeiling()
	defaultConcurrency := maxConcurrency
	n := queued
	if n < 1 {
		n = 1
	} else if n < defaultConcurrency {
		n = defaultConcurrency
	}
	if n > maxConcurrency {
		n = maxConcurrency
	}
	return n
}

// buildArgs formats the fixed arguments for launching the detached worker.
// Nothing from the MCP client (role, task, skills) may reach the arguments.
func (s *WorkerSpawnerExec) buildArgs(concurrency int) []string {
	return []string{"worker", "--once", "--concurrency", strconv.Itoa(concurrency)}
}

// EnsureRunner starts a detached worker if needed and rate-limiting allows.
func (s *WorkerSpawnerExec) EnsureRunner(ctx context.Context, queued int) (orchdelegation.RunnerStart, error) {
	if queued == 0 {
		return orchdelegation.RunnerStart{Started: false}, nil
	}

	if os.Getenv("PANDORX_NO_AUTOSTART") == "1" {
		return orchdelegation.RunnerStart{Started: false}, nil
	}

	// The decision to start is taken and reserved under the same lock: the
	// server handles requests concurrently, and two background delegations
	// that arrive together must not both start a worker. The reservation is
	// released again if the start fails, so a failure does not throttle the
	// next attempt.
	s.mu.Lock()
	now := s.now()
	if s.starting {
		s.mu.Unlock()
		return orchdelegation.RunnerStart{Started: false}, nil
	}
	if !s.lastStarted.IsZero() && now.Sub(s.lastStarted) < 10*time.Second {
		// If queued tasks exceed the concurrency of the last started worker,
		// allow spawning additional capacity to handle the burst.
		if queued <= s.lastConcurrency {
			s.mu.Unlock()
			return orchdelegation.RunnerStart{Started: false}, nil
		}
	}
	s.starting = true
	s.mu.Unlock()

	executable, err := os.Executable()
	if err != nil {
		s.releaseReservation()
		return orchdelegation.RunnerStart{Started: false}, fmt.Errorf("resolve executable: %w", err)
	}

	concurrency := computeWorkerConcurrency(queued)
	args := s.buildArgs(concurrency)

	start, err := s.start(executable, args)
	if err != nil {
		s.releaseReservation()
		return orchdelegation.RunnerStart{Started: false}, err
	}

	s.mu.Lock()
	s.lastStarted = now
	s.lastConcurrency = concurrency
	s.starting = false
	s.mu.Unlock()

	return start, nil
}

// releaseReservation gives the reservation back after a failed start, so a
// failure does not throttle the next attempt.
func (s *WorkerSpawnerExec) releaseReservation() {
	s.mu.Lock()
	s.starting = false
	s.mu.Unlock()
}

// start launches the detached worker with its log attached.
func (s *WorkerSpawnerExec) start(executable string, args []string) (orchdelegation.RunnerStart, error) {
	logDir := filepath.Dir(s.dbPath)
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return orchdelegation.RunnerStart{Started: false}, fmt.Errorf("create worker log dir: %w", err)
	}
	logPath := filepath.Join(logDir, "worker.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return orchdelegation.RunnerStart{Started: false}, fmt.Errorf("open worker log file: %w", err)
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
			orchdelegation.WorkspaceEnvVar+"="+s.workspaceDir,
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
		return orchdelegation.RunnerStart{Started: false}, fmt.Errorf("start worker: %w", err)
	}

	return orchdelegation.RunnerStart{Started: true, PID: pid}, nil
}
