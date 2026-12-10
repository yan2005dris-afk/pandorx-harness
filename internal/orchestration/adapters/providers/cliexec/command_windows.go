package cliexec

import "os/exec"

// Windows cancellation is limited to the direct child. Recursively terminating
// descendants requires assigning the command to a Job Object before it can
// spawn children, which os/exec does not expose safely. WaitDelay bounds pipe
// cleanup if a descendant remains alive or detached.
func configureCommand(_ *exec.Cmd) {}
