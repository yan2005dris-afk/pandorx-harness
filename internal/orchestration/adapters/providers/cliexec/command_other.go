//go:build !unix && !windows

package cliexec

import "os/exec"

func configureCommand(_ *exec.Cmd) {}
