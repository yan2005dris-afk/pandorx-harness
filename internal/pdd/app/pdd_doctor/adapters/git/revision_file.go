package git

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

const documentLockTimeout = 2 * time.Second

// UpdateRevisionFile rewrites Status and Revision of one living document
// under an exclusive lock, after re-reading it: the CAS check and the write
// happen in one critical section (ADR 0033 D4). On a mismatch nothing is
// written. A no-op (same Status) keeps the revision unchanged.
func UpdateRevisionFile(path string, expected *int64, status string) (revision int64, written bool, err error) {
	err = withDocumentLock(path, func() error {
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		current, err := pdddomain.DocumentRevision(content)
		if err != nil {
			return err
		}
		slug := strings.TrimSuffix(filepath.Base(path), ".md")
		if expected == nil {
			return pdddomain.RevisionRequired(slug, pdddomain.RepresentationMarkdown, current)
		}
		if *expected != current {
			return &pdddomain.RevisionConflictError{Slug: slug, Representation: pdddomain.RepresentationMarkdown, Expected: *expected, Actual: current}
		}
		documentStatus, err := pdddomain.DocumentStatus(content)
		if err != nil {
			return err
		}
		if documentStatus == status {
			revision = current
			return nil
		}
		revision = current + 1
		updated, err := pdddomain.RewriteStatusAndRevision(content, status, revision)
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to update symlink %q", path)
		}
		if err := os.WriteFile(path, updated, info.Mode().Perm()); err != nil {
			return err
		}
		written = true
		return nil
	})
	return revision, written, err
}

// UpdateDocument rewrites one living document under the exclusive lock with
// CAS on its Revision. mutate receives the current content and returns the new
// content plus whether it changed anything: a no-op keeps the revision
// unchanged, and an accepted change writes Revision = expected + 1.
func UpdateDocument(path string, expected int64, mutate func([]byte) ([]byte, bool, error)) (revision int64, err error) {
	err = withDocumentLock(path, func() error {
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		current, err := pdddomain.DocumentRevision(content)
		if err != nil {
			return err
		}
		if expected != current {
			slug := strings.TrimSuffix(filepath.Base(path), ".md")
			return &pdddomain.RevisionConflictError{Slug: slug, Representation: pdddomain.RepresentationMarkdown, Expected: expected, Actual: current}
		}
		updated, changed, err := mutate(content)
		if err != nil {
			return err
		}
		if !changed {
			revision = current
			return nil
		}
		revision = current + 1
		if updated, err = pdddomain.RewriteRevision(updated, revision); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to update symlink %q", path)
		}
		return os.WriteFile(path, updated, info.Mode().Perm())
	})
	return revision, err
}

// withDocumentLock serializes CAS writers of one document with an exclusive
// sibling lock file. A stale lock fails with a timeout instead of corrupting
// the document.
func withDocumentLock(path string, fn func() error) error {
	lock := path + ".lock"
	deadline := time.Now().Add(documentLockTimeout)
	for {
		file, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_ = file.Close()
			defer func() { _ = os.Remove(lock) }()
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("lock %s: %w", lock, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for document lock %s", lock)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
