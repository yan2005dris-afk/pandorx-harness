package executable

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestNamesFollowTheOperatingSystem(t *testing.T) {
	got := Names("mcode")

	if runtime.GOOS == "windows" {
		want := []string{"mcode.exe"}
		if len(got) != len(want) {
			t.Fatalf("Names = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("Names = %v, want %v", got, want)
			}
		}
		return
	}

	if len(got) != 1 || got[0] != "mcode" {
		t.Errorf("Names = %v, want [mcode]", got)
	}
}

// TestWindowsDoesNotProbeTheBareName checks that the lookup of a binary in
// Windows does not try the name without extension: a file or a directory
// that carries it would shadow the executable that Windows can run.
func TestWindowsDoesNotProbeTheBareName(t *testing.T) {
	got := NamesFor("windows", "mcode")

	for _, name := range got {
		if name == "mcode" {
			t.Errorf("NamesFor = %v, want no candidate without the .exe extension", got)
		}
	}
	if len(got) != 1 || got[0] != "mcode.exe" {
		t.Errorf("NamesFor = %v, want [mcode.exe]", got)
	}
}

func TestCandidatesJoinTheDirectoryWithEveryName(t *testing.T) {
	got := Candidates(filepath.Join("home", ".minimax-code", "bin"), "mcode")

	want := Names("mcode")
	if len(got) != len(want) {
		t.Fatalf("Candidates = %v, want %v", got, want)
	}
	for i := range want {
		expected := filepath.Join("home", ".minimax-code", "bin", want[i])
		if got[i] != expected {
			t.Errorf("Candidates[%d] = %q, want %q", i, got[i], expected)
		}
	}
}
