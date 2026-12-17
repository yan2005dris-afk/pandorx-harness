//go:build windows

package cliexec

import (
	"fmt"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// commandTree owns the Windows Job Object of a started command. The process is
// assigned after Start because os/exec offers no way to create it suspended;
// descendants created afterwards inherit the job, so cancellation can
// terminate the whole tree. Descendants created in the short window before the
// assignment, or that deliberately break away, are outside the guarantee.
type commandTree struct {
	mu       sync.Mutex
	job      windows.Handle
	canceled bool
	fallback func() error
}

// configureCommand replaces the default direct-child cancellation with one
// that can close the Job Object once attach has assigned it.
func configureCommand(cmd *exec.Cmd) *commandTree {
	tree := &commandTree{fallback: cmd.Cancel}
	cmd.Cancel = tree.cancel
	return tree
}

// attach assigns the running command to a private Job Object configured to
// kill its members when the last handle closes. If the host rejects the
// assignment (for example, environments that forbid nested jobs), the command
// keeps the direct-child cancellation and the error is reported to the caller.
func (t *commandTree) attach(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return fmt.Errorf("attach job object: command was not started")
	}
	job, err := newKillOnCloseJob()
	if err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("open provider process for job object: %w", err)
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("assign provider process to job object: %w", err)
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.canceled {
		// Cancellation won the race: it killed the direct child through the
		// fallback, and closing the job now also stops the descendants that
		// inherited it.
		_ = windows.CloseHandle(job)
		return nil
	}
	t.job = job
	return nil
}

// cancel terminates the command tree by closing the Job Object handle, whose
// kill-on-close limit terminates every member.
func (t *commandTree) cancel() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.canceled = true
	if t.job == 0 {
		if t.fallback == nil {
			return nil
		}
		return t.fallback()
	}
	err := windows.CloseHandle(t.job)
	t.job = 0
	if err != nil {
		return fmt.Errorf("close job object: %w", err)
	}
	return nil
}

// finish releases the Job Object after Wait. A run that was not canceled keeps
// its descendants alive, matching the Unix process group: the kill-on-close
// limit is cleared before the handle is closed. A canceled run already closed
// the handle in cancel.
func (t *commandTree) finish() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job == 0 {
		return
	}
	clearJobLimits(t.job)
	_ = windows.CloseHandle(t.job)
	t.job = 0
}

func newKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	// KILL_ON_JOB_CLOSE stops the tree when the handle is closed or the worker
	// dies; BREAKAWAY_OK lets deliberately detached workers
	// (CREATE_BREAKAWAY_FROM_JOB) leave the job.
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("configure job object: %w", err)
	}
	return job, nil
}

func clearJobLimits(job windows.Handle) {
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	_, _ = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	)
}
