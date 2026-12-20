//go:build linux || darwin || windows

package ipc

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

type FileCursorStore struct {
	path string
	mu   sync.Mutex
}

func NewCursorStore(workspace, dbPath, jobID, protocol, filter string) (*FileCursorStore, error) {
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
	return &FileCursorStore{path: path}, nil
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

func (s *FileCursorStore) Load() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *FileCursorStore) loadLocked() (int64, error) {
	data, err := readCursorFile(s.path)
	if os.IsNotExist(err) {
		return 0, nil
	}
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

func (s *FileCursorStore) Save(cursor int64) error {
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
		if err := createCursorDirectory(dir); err != nil {
			return fmt.Errorf("create cursor directory: %w", err)
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspect cursor directory: %w", err)
	}
	if err := verifyCursorPath(dir, info, true, 0o700); err != nil {
		return err
	}
	tmp, err := createCursorTemp(dir)
	if err != nil {
		return fmt.Errorf("create temporary cursor: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := secureCursorTemp(tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("verify temporary cursor security: %w", err)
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
	if err := replaceCursorFile(name, s.path); err != nil {
		return fmt.Errorf("replace durable job cursor: %w", err)
	}
	if err := syncCursorDirectory(dir); err != nil {
		return fmt.Errorf("sync cursor directory: %w", err)
	}
	return nil
}
