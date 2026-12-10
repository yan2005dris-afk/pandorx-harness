package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCleanEnvironmentInstall verifies S4: that the module declares a valid resolvable
// path and can be compiled and installed cleanly from a local git/repo source into an
// isolated GOPATH and GOCACHE environment, producing an executable that responds to --version.
func TestCleanEnvironmentInstall(t *testing.T) {
	t.Run("module path in go.mod is resolvable", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
		if err != nil {
			t.Fatalf("could not read go.mod: %v", err)
		}
		lines := strings.Split(string(data), "\n")
		if len(lines) == 0 {
			t.Fatal("go.mod is empty")
		}
		firstLine := strings.TrimSpace(lines[0])
		const expectedModule = "module github.com/yan2005dris-afk/pandorx"
		if firstLine != expectedModule {
			t.Fatalf("go.mod first line = %q; want %q", firstLine, expectedModule)
		}
	})

	t.Run("installs cleanly into isolated GOPATH and responds to version flag", func(t *testing.T) {
		tempDir := t.TempDir()
		gopath := filepath.Join(tempDir, "gopath")
		gocache := filepath.Join(tempDir, "gocache")
		gobin := filepath.Join(gopath, "bin")

		// Root of repo is two levels up from cmd/pandorx
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatalf("failed to determine repo root: %v", err)
		}

		// Run go install github.com/yan2005dris-afk/pandorx/cmd/pandorx within the module checkout
		// Explicitly set GOBIN, GOPATH, GOCACHE, and GOFLAGS=-modcacherw so cache directories are writable for test cleanup.
		cmd := exec.Command("go", "install", "github.com/yan2005dris-afk/pandorx/cmd/pandorx")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(),
			"GOBIN="+gobin,
			"GOPATH="+gopath,
			"GOCACHE="+gocache,
			"GOFLAGS=-modcacherw",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go install failed: %v\nOutput:\n%s", err, string(out))
		}

		installedBinary := filepath.Join(gobin, "pandorx")
		versionCmd := exec.Command(installedBinary, "--version")
		versionOut, err := versionCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("installed binary --version failed: %v\nOutput:\n%s", err, string(versionOut))
		}
		if !strings.Contains(string(versionOut), "pandorx") {
			t.Fatalf("unexpected version output: %q", string(versionOut))
		}
	})
}
