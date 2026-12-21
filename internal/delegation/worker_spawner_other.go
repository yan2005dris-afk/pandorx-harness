//go:build !unix && !windows

package delegation

import (
	"fmt"
	"os/exec"
)

// startDetachedProcess returns an unsupported error on platforms other than Unix and Windows.
func startDetachedProcess(cmdFactory func() *exec.Cmd) (int, error) {
	return 0, fmt.Errorf("worker autostart is unsupported on this platform")
}
