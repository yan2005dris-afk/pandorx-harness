package cliexec

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestExecutableNamesFollowTheOperatingSystem(t *testing.T) {
	got := ExecutableNames("mcode")

	if runtime.GOOS == "windows" {
		want := []string{"mcode.exe"}
		if len(got) != len(want) {
			t.Fatalf("ExecutableNames = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("ExecutableNames = %v, want %v", got, want)
			}
		}
		return
	}

	if len(got) != 1 || got[0] != "mcode" {
		t.Errorf("ExecutableNames = %v, want [mcode]", got)
	}
}

// TestWindowsDoesNotProbeTheBareName checks that the lookup of a binary in
// Windows does not try the name without extension: a file or a directory
// that carries it would shadow the executable that Windows can run.
func TestWindowsDoesNotProbeTheBareName(t *testing.T) {
	got := ExecutableNamesFor("windows", "mcode")

	for _, name := range got {
		if name == "mcode" {
			t.Errorf("ExecutableNamesFor = %v, want no candidate without the .exe extension", got)
		}
	}
	if len(got) != 1 || got[0] != "mcode.exe" {
		t.Errorf("ExecutableNamesFor = %v, want [mcode.exe]", got)
	}
}

func TestExecutableCandidatesJoinTheDirectoryWithEveryName(t *testing.T) {
	got := ExecutableCandidates(filepath.Join("home", ".minimax-code", "bin"), "mcode")

	want := ExecutableNames("mcode")
	if len(got) != len(want) {
		t.Fatalf("ExecutableCandidates = %v, want %v", got, want)
	}
	for i := range want {
		expected := filepath.Join("home", ".minimax-code", "bin", want[i])
		if got[i] != expected {
			t.Errorf("ExecutableCandidates[%d] = %q, want %q", i, got[i], expected)
		}
	}
}
