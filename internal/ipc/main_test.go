package ipc

import (
	"os"
	"testing"
)

// TestMain keeps the project databases created by these tests out of the real
// ~/.pandorx directory: without it every run leaves 001-<hash> projects from
// t.TempDir() behind.
func TestMain(m *testing.M) {
	homeDir, err := os.MkdirTemp("", "pandorx-test-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("PANDORX_HOME", homeDir)
	code := m.Run()
	_ = os.RemoveAll(homeDir)
	os.Exit(code)
}
