//go:build !unix && !windows

package cliexec

import "os/exec"

func configureCommand(_ *exec.Cmd) *commandTree { return &commandTree{} }

// commandTree is a no-op on platforms without process-tree management.
type commandTree struct{}

func (*commandTree) attach(*exec.Cmd) error { return nil }

func (*commandTree) finish() {}
