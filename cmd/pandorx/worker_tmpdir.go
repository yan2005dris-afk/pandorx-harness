package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// staleJobTempAge is how old a job temp dir must be before the worker sweeps
// it at startup: a job that ran that long ago left it behind in a crash.
const staleJobTempAge = 24 * time.Hour

// jobTempRoot is where per-job temp directories live: on disk, under the
// Pandorx storage root, never in /tmp (tmpfs on many systems).
func jobTempRoot() string {
	return filepath.Join(storage.DefaultStorageRoot(), "tmp")
}

// prepareJobTempDir creates the job's temp dir and returns a context that
// hands it to every provider process of the job, plus a cleanup that removes
// it.
func prepareJobTempDir(ctx context.Context, jobID string) (context.Context, func(), error) {
	if jobID == "" || jobID == "." || jobID == ".." || strings.ContainsAny(jobID, `/\`) {
		return ctx, func() {}, fmt.Errorf("job temp dir: invalid job id %q", jobID)
	}
	dir := filepath.Join(jobTempRoot(), jobID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ctx, func() {}, fmt.Errorf("job temp dir: %w", err)
	}
	return cliexec.WithTempDir(ctx, dir), func() { _ = os.RemoveAll(dir) }, nil
}

// sweepStaleJobTempDirs removes job temp dirs under root older than maxAge.
// A missing root is not an error.
func sweepStaleJobTempDirs(root string, maxAge time.Duration, now time.Time) (int, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	removed := 0
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < maxAge {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}
