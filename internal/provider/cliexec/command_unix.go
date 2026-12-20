//go:build unix

package cliexec

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCommand(cmd *exec.Cmd) *commandTree {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return &commandTree{}
}

// commandTree has no post-start work on Unix: the process group is configured
// before Start and termination happens through cmd.Cancel.
type commandTree struct{}

func (*commandTree) attach(*exec.Cmd) error { return nil }

func (*commandTree) finish() {}
