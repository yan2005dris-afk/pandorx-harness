// Package executable resolves the names a CLI binary takes in the current
// operating system.
//
// Windows gives its executables the .exe extension, so a binary installed as
// `mcode.exe` is not found under the name `mcode`. A lookup that only tries
// the bare name reports the CLI as absent on a Windows machine.
package executable

import (
	"path/filepath"
	"runtime"
)

// Names returns the names a binary takes in the current operating system, in
// the order they have to be tried.
func Names(name string) []string {
	return NamesFor(runtime.GOOS, name)
}

// NamesFor returns the names a binary takes in the given operating system,
// in the order they have to be tried.
//
// Windows only runs an executable that carries an extension, so the name of
// a binary there is the name with .exe. The bare name is not a candidate:
// probing it first would let a file or a directory that carries it shadow
// the executable that Windows can run.
func NamesFor(goos, name string) []string {
	if goos == "windows" {
		return []string{name + ".exe"}
	}
	return []string{name}
}

// Candidates returns the paths a binary takes inside dir, in the order they
// have to be tried.
func Candidates(dir, name string) []string {
	names := Names(name)
	paths := make([]string, 0, len(names))
	for _, candidate := range names {
		paths = append(paths, filepath.Join(dir, candidate))
	}
	return paths
}
