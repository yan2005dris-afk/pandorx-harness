//go:build linux || darwin

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type jobCursorStore struct {
	path string
	mu   sync.Mutex
}

func newJobCursorStore(workspace, dbPath, jobID, protocol, filter string) (*jobCursorStore, error) {
	if workspace == "" || dbPath == "" || jobID == "" || protocol == "" || filter == "" {
		return nil, fmt.Errorf("job cursor scope requires workspace, database, job, protocol, and filter")
	}
	workspace, err := canonicalCursorPath(workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve cursor workspace: %w", err)
	}
	dbPath, err = canonicalCursorPath(dbPath)
	if err != nil {
		return nil, fmt.Errorf("resolve cursor database: %w", err)
	}
	identity, err := json.Marshal([5]string{workspace, dbPath, jobID, protocol, filter})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(identity)
	path := filepath.Join(filepath.Dir(dbPath), "job-cursors", hex.EncodeToString(hash[:])+".cursor")
	return &jobCursorStore{path: path}, nil
}

func canonicalCursorPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	var missing []string
	for candidate := path; ; candidate = filepath.Dir(candidate) {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return "", err
		}
		missing = append(missing, filepath.Base(candidate))
	}
}

func (s *jobCursorStore) load() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *jobCursorStore) loadLocked() (int64, error) {
	dir := filepath.Dir(s.path)
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect cursor directory: %w", err)
	}
	if err := verifyCursorPath(info, true, 0o700); err != nil {
		return 0, err
	}
	info, err = os.Lstat(s.path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect cursor file: %w", err)
	}
	if err := verifyCursorPath(info, false, 0o600); err != nil {
		return 0, err
	}
	if info.Size() < 2 || info.Size() > 21 {
		return 0, fmt.Errorf("invalid cursor file size %d", info.Size())
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return 0, fmt.Errorf("read durable job cursor: %w", err)
	}
	value := strings.TrimSuffix(string(data), "\n")
	cursor, err := strconv.ParseInt(value, 10, 64)
	if err != nil || cursor < 0 || strconv.FormatInt(cursor, 10)+"\n" != string(data) {
		return 0, fmt.Errorf("invalid durable job cursor")
	}
	return cursor, nil
}

func (s *jobCursorStore) save(cursor int64) error {
	if cursor < 0 {
		return fmt.Errorf("job cursor cannot be negative")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.loadLocked()
	if err != nil {
		return err
	}
	if cursor <= current {
		return nil
	}
	dir := filepath.Dir(s.path)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return fmt.Errorf("create cursor directory: %w", err)
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspect cursor directory: %w", err)
	}
	if err := verifyCursorPath(info, true, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".cursor-*")
	if err != nil {
		return fmt.Errorf("create temporary cursor: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure temporary cursor: %w", err)
	}
	if _, err := fmt.Fprintf(tmp, "%d\n", cursor); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temporary cursor: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temporary cursor: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary cursor: %w", err)
	}
	if err := os.Rename(name, s.path); err != nil {
		return fmt.Errorf("replace durable job cursor: %w", err)
	}
	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open cursor directory for sync: %w", err)
	}
	defer dirFile.Close()
	if err := dirFile.Sync(); err != nil {
		return fmt.Errorf("sync cursor directory: %w", err)
	}
	return nil
}

func verifyCursorPath(info os.FileInfo, directory bool, mode os.FileMode) error {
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
