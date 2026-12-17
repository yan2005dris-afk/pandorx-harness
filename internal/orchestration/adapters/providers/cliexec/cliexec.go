// Package cliexec provides a shared runner for CLI-based providers.
package cliexec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

const commandWaitDelay = time.Second

// Kind distinguishes the execution failure mode.
type Kind int

const (
	// KindFailed indicates the command executed and returned a non-zero exit code or I/O failure.
	KindFailed Kind = iota
	// KindTimeout indicates the command execution exceeded its configured deadline.
	KindTimeout
	// KindCanceled indicates the context was canceled before or during command execution.
	KindCanceled
)

func (k Kind) String() string {
	switch k {
	case KindTimeout:
		return "timeout"
	case KindCanceled:
		return "canceled"
	case KindFailed:
		return "failed"
	default:
		return fmt.Sprintf("unknown(%d)", k)
	}
}

// RunError represents a failed CLI execution with captured context.
type RunError struct {
	Kind                  Kind
	Err                   error
	Stdout                string
	Stderr                string
	Timeout               time.Duration
	Started               bool
	RetryableBeforeEffect bool
}

func (e *RunError) Error() string {
	if e == nil {
		return "<nil>"
	}
	switch e.Kind {
	case KindTimeout:
		if e.Timeout > 0 {
			return fmt.Sprintf("command timed out after %s: %v", e.Timeout, e.Err)
		}
		return fmt.Sprintf("command timed out: %v", e.Err)
	case KindCanceled:
		return fmt.Sprintf("command canceled: %v", e.Err)
	default:
		return fmt.Sprintf("command failed: %v", e.Err)
	}
}

// Unwrap returns the underlying error.
func (e *RunError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Spec defines the configuration for a CLI invocation.
type Spec struct {
	Bin        string
	Args       []string
	Stdin      string   // added field
	Env        []string // extra environment variables; appended to os.Environ() when non-nil
	Dir        string   // working directory; empty leaves working directory unchanged
	Timeout    time.Duration
	LiveWriter io.Writer // optional live stream destination; stdout/stderr are teed here
}

// Result holds the outputs and duration of a CLI invocation.
type Result struct {
	Stdout   string
	Stderr   string
	Duration time.Duration
}

// Run executes a CLI binary according to Spec, returning the captured outputs or a *RunError.
// On Unix, cancellation terminates the command's private process group, including
// descendants that remain in it. On Windows, the command runs inside a private Job
// Object and cancellation terminates its descendants too. Detached descendants that
// leave the group or break away from the job are outside that guarantee; WaitDelay
// bounds how long they can keep Run blocked by retaining output pipes.
func Run(ctx context.Context, spec Spec) (Result, error) {
	cmdCtx := ctx
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		cmdCtx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(cmdCtx, spec.Bin, spec.Args...)
	tree := configureCommand(cmd)
	cmd.WaitDelay = commandWaitDelay
	if spec.Dir != "" {
		cmd.Dir = spec.Dir
	}
	// Later entries win in os/exec, so the order is: inherited environment,
	// the job temp dir, then whatever the provider set explicitly.
	if dir := TempDirFrom(ctx); dir != "" {
		cmd.Env = append(append(os.Environ(), tempDirEnv(dir)...), spec.Env...)
	} else if spec.Env != nil {
		cmd.Env = append(os.Environ(), spec.Env...)
	}

	if role := run_flow.DelegatedRoleFrom(ctx); role != "" {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, run_flow.DelegatedRoleEnv+"="+role)
	}

	var stdout, stderr bytes.Buffer
	if spec.LiveWriter != nil {
		// os/exec copies stdout and stderr from separate goroutines; both
		// share one live destination, so its writes must be serialized.
		live := &lockedWriter{w: spec.LiveWriter}
		cmd.Stdout = io.MultiWriter(&stdout, live)
		cmd.Stderr = io.MultiWriter(&stderr, live)
	} else {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}

	if spec.Stdin != "" {
		cmd.Stdin = strings.NewReader(spec.Stdin)
	}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		duration := time.Since(start)
		res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Duration: duration}
		kind := KindFailed
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			kind = KindTimeout
		} else if errors.Is(cmdCtx.Err(), context.Canceled) {
			kind = KindCanceled
		}
		return res, &RunError{
			Kind:                  kind,
			Err:                   err,
			Stdout:                stdout.String(),
			Stderr:                stderr.String(),
			Timeout:               spec.Timeout,
			RetryableBeforeEffect: kind == KindFailed && temporaryStartError(err),
		}
	}
	treeErr := tree.attach(cmd)
	err := cmd.Wait()
	tree.finish()
	duration := time.Since(start)

	res := Result{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: duration,
	}

	if err != nil {
		kind := KindFailed
		if errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			kind = KindTimeout
		} else if errors.Is(cmdCtx.Err(), context.Canceled) {
			kind = KindCanceled
		}
		if treeErr != nil && kind != KindFailed {
			// Record why the platform could not manage the whole tree: the
			// command then fell back to terminating only the direct child.
			err = fmt.Errorf("%w (process tree unavailable: %v)", err, treeErr)
		}

		return res, &RunError{
			Kind:    kind,
			Err:     err,
			Stdout:  stdout.String(),
			Stderr:  stderr.String(),
			Timeout: spec.Timeout,
			Started: true,
		}
	}

	return res, nil
}

// RetryableBeforeEffect reports only a typed temporary process-start failure.
// Failures after Start, including provider errors and timeouts, are ambiguous.
func RetryableBeforeEffect(err error) bool {
	var runErr *RunError
	return errors.As(err, &runErr) && runErr.Kind == KindFailed && !runErr.Started && runErr.RetryableBeforeEffect
}

func temporaryStartError(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) ||
		errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) ||
		errors.Is(err, syscall.ENOMEM) || errors.Is(err, syscall.EBUSY)
}

// ResolveBinary returns the explicit binary path if non-empty; otherwise it looks up name via exec.LookPath.
func ResolveBinary(explicit, name string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	return exec.LookPath(name)
}

// lockedWriter serializes writes to a destination shared by several goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
