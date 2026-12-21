//go:build windows

package delegation

import (
	"os/exec"
	"syscall"
)

// Windows process creation flags defined locally to avoid external dependencies.
const (
	DETACHED_PROCESS          = 0x00000008
	CREATE_NEW_PROCESS_GROUP  = 0x00000200
	CREATE_BREAKAWAY_FROM_JOB = 0x01000000
)

// startDetachedProcess starts the command detached on Windows.
// It first tries with CREATE_BREAKAWAY_FROM_JOB so the worker survives if the parent
// was running inside a job object. If rejected by the system, it retries with a fresh command without breakaway.
func startDetachedProcess(cmdFactory func() *exec.Cmd) (int, error) {
	cmd := cmdFactory()
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true

	// First attempt with CREATE_BREAKAWAY_FROM_JOB
	cmd.SysProcAttr.CreationFlags = DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP | CREATE_BREAKAWAY_FROM_JOB
	if err := cmd.Start(); err == nil {
		pid := cmd.Process.Pid
		_ = cmd.Process.Release()
		return pid, nil
	}

	// Retry with a clean command without CREATE_BREAKAWAY_FROM_JOB if the system rejected it
	cmdRetry := cmdFactory()
	if cmdRetry.SysProcAttr == nil {
		cmdRetry.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmdRetry.SysProcAttr.HideWindow = true
	cmdRetry.SysProcAttr.CreationFlags = DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	if err := cmdRetry.Start(); err != nil {
		return 0, err
	}
	pid := cmdRetry.Process.Pid
	_ = cmdRetry.Process.Release()
	return pid, nil
}
