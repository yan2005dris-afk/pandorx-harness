package cliexec

import (
	"path/filepath"
	"runtime"
)

// ExecutableNames returns the names a binary takes in the current operating
// system, in the order they have to be tried.
func ExecutableNames(name string) []string {
	return ExecutableNamesFor(runtime.GOOS, name)
}

// ExecutableNamesFor returns the names a binary takes in the given operating
// system, in the order they have to be tried.
//
// Windows only runs an executable that carries an extension, so the name of
// a binary there is the name with .exe. The bare name is not a candidate:
// probing it first would let a file or a directory that carries it shadow
// the executable that Windows can run.
func ExecutableNamesFor(goos, name string) []string {
	if goos == "windows" {
		return []string{name + ".exe"}
	}
	return []string{name}
}

// ExecutableCandidates returns the paths a binary takes inside dir, in the
// order they have to be tried.
func ExecutableCandidates(dir, name string) []string {
	names := ExecutableNames(name)
	paths := make([]string, 0, len(names))
	for _, candidate := range names {
		paths = append(paths, filepath.Join(dir, candidate))
	}
	return paths
}
