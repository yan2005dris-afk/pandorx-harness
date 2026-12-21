// Package broker exposes the local job broker to clients outside internal/,
// such as Studio, which runs it in-process for one workspace.
package broker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// EnsureRuntimeDir creates the directory that owns the socket with mode 0700
// and verifies it is private. The broker refuses to listen otherwise.
func EnsureRuntimeDir(socketPath string) (string, error) {
	if socketPath == "" {
		return "", errors.New("broker: socket path is empty")
	}
	dir := filepath.Dir(socketPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("broker: create runtime dir: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("broker: inspect runtime dir: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("broker: runtime path %q is not a directory", dir)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("broker: runtime dir %q must have mode 0700, got %04o", dir, info.Mode().Perm())
	}
	return dir, nil
}
