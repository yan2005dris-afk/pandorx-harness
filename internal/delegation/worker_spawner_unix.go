//go:build unix

package delegation

import (
	"os/exec"
	"syscall"
)

// startDetachedProcess starts the command detached in its own session on Unix.
func startDetachedProcess(cmdFactory func() *exec.Cmd) (int, error) {
	cmd := cmdFactory()
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
