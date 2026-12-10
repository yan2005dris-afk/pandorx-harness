package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
)

var _ detect_agents.Environment = (*EnvironmentHost)(nil)

// versionTimeout bounds how long a version command may run.
const versionTimeout = 10 * time.Second

// versionWaitDelay bounds how long Wait may keep waiting for a process that
// exited while leaving its output pipes open. Without it, a descendant that
// inherits the stdout pipe keeps the probe blocked past its deadline.
const versionWaitDelay = 2 * time.Second

// maxVersionLength bounds the version string kept from a command output.
const maxVersionLength = 200

// maxVersionOutputBytes bounds how much of the command output is buffered.
const maxVersionOutputBytes = 8 * 1024

// Environment is the host implementation of the detection environment port.
type EnvironmentHost struct {
	timeout time.Duration
}

// NewEnvironmentHost builds the host environment.
func NewEnvironmentHost() *EnvironmentHost {
	return &EnvironmentHost{timeout: versionTimeout}
}

// HomeDir returns the current user's home directory.
func (e *EnvironmentHost) HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return home, nil
}

// LookPath resolves a binary name against PATH.
func (e *EnvironmentHost) LookPath(binary string) (string, error) {
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", err
	}
	if isDanglingJunieShim(path) {
		return "", exec.ErrNotFound
	}
	return path, nil
}

// PathExists reports whether a path exists.
func (e *EnvironmentHost) PathExists(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// IsDir reports whether a path is a directory.
func (e *EnvironmentHost) IsDir(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.IsDir(), nil
}

// Env returns the value of an environment variable, or an empty string when
// it is unset.
func (e *EnvironmentHost) Env(name string) string {
	return os.Getenv(name)
}

// FileVersion runs the resolved binary with --version and returns the first
// line of its output.
//
// The probe is bounded on both axes: the deadline kills a hanging binary and
// WaitDelay closes the output pipes a surviving descendant may still hold,
// and the output is buffered into a capped writer so a chatty binary cannot
// grow the probe's memory without limit.
func (e *EnvironmentHost) FileVersion(ctx context.Context, binaryPath string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binaryPath, "--version")
	cmd.WaitDelay = versionWaitDelay
	if dataDir := junieDataDir(binaryPath); dataDir != "" && os.Getenv("JUNIE_DATA") == "" {
		cmd.Env = append(os.Environ(), "JUNIE_DATA="+dataDir)
	}

	out := &cappedBuffer{max: maxVersionOutputBytes}
	cmd.Stdout = out

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("version probe timed out after %s", e.timeout)
		}
		return "", err
	}

	line := extractVersionLine(out.String())
	if line == "" {
		return "", errors.New("agent reported an empty version")
	}
	return truncateUTF8(line, maxVersionLength), nil
}

func junieDataDir(binaryPath string) string {
	var candidates []string
	if envData := strings.TrimSpace(os.Getenv("JUNIE_DATA")); envData != "" {
		candidates = append(candidates, envData)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "junie"))
	}
	if binaryPath != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(filepath.Dir(binaryPath)), "share", "junie"))
	}
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

func isDanglingJunieShim(path string) bool {
	if !strings.HasPrefix(strings.ToLower(filepath.Base(path)), "junie") {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, 512))
	if err != nil || !bytes.Contains(head, []byte("JUNIE_MANAGED_SHIM")) {
		return false
	}
	return junieDataDir(path) == ""
}

func extractVersionLine(raw string) string {
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "Junie ") && strings.Contains(trimmed, "log file:") {
			for _, next := range lines[i+1:] {
				if nextTrimmed := strings.TrimSpace(next); nextTrimmed != "" {
					return nextTrimmed
				}
			}
		}
		return trimmed
	}
	return ""
}

// cappedBuffer collects at most max bytes and discards the rest, so the
// writer always reports a full write and the child never blocks on a full
// pipe.
type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	original := len(p)
	if remaining := c.max - c.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		if _, err := c.buf.Write(p); err != nil {
			return original, err
		}
	}
	return original, nil
}

func (c *cappedBuffer) String() string { return c.buf.String() }

// truncateUTF8 cuts a string to at most max bytes without splitting a rune.
func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := s[:max]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}
