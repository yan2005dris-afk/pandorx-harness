//go:build linux || darwin

package main

import (
	"fmt"
	"os"
)

func createCursorDirectory(path string) error {
	return os.Mkdir(path, 0o700)
}

func createCursorTemp(dir string) (*os.File, error) {
	return os.CreateTemp(dir, ".cursor-*")
}

func secureCursorTemp(file *os.File) error {
	return file.Chmod(0o600)
}

func replaceCursorFile(source, target string) error {
	return os.Rename(source, target)
}

func readCursorFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func syncCursorDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func verifyCursorPath(_ string, info os.FileInfo, directory bool, mode os.FileMode) error {
	if info.Mode()&os.ModeSymlink != 0 || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return fmt.Errorf("cursor path has an unsafe file type")
	}
	if info.Mode().Perm() != mode {
		return fmt.Errorf("cursor path must have mode %04o, got %04o", mode, info.Mode().Perm())
	}
	uid, err := unixFileUID(info)
	if err != nil {
		return err
	}
	if uid != uint32(os.Getuid()) {
		return fmt.Errorf("cursor path is owned by uid %d, want %d", uid, os.Getuid())
	}
	return nil
}
