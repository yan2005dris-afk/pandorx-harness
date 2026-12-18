package delegate_jobs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// DefaultRecentOutputLines is the number of trailing log lines that
// task_status returns as recent_output for a job.
const DefaultRecentOutputLines = 20

// JobLogDir returns the directory holding per-job log files:
// <storage root>/jobs (default ~/.pandorx/jobs). Each job has one file,
// <job_id>.log, appended by the worker as it runs.
func JobLogDir() string {
	return filepath.Join(storage.DefaultStorageRoot(), "jobs")
}

// JobLogPath returns the log file path for jobID in the default job log dir.
func JobLogPath(jobID string) (string, error) {
	return JobLogPathInDir(JobLogDir(), jobID)
}

// JobLogPathInDir returns the log file path for jobID inside dir.
func JobLogPathInDir(dir, jobID string) (string, error) {
	if err := validateJobID(jobID); err != nil {
		return "", err
	}
	if dir == "" {
		return "", errors.New("delegate_jobs: job log dir is empty")
	}
	return filepath.Join(dir, jobID+".log"), nil
}

// AppendJobLog appends one line to the per-job log in the default dir.
// It is best-effort for the worker: a failure to write the log never
// fails the job itself, so callers may ignore the error.
func AppendJobLog(jobID, line string) error {
	return AppendJobLogInDir(JobLogDir(), jobID, line)
}

// appendJobLogMu serializes in-process appends to the per-job logs: a worker
// runs several Jobs and heartbeats that share this sink, and one line must stay
// one line. O_APPEND remains the cross-process authority; this mutex only makes
// the in-process write whole (Windows does not guarantee atomic appends).
var appendJobLogMu sync.Mutex

// AppendJobLogInDir appends one line to jobID's log inside dir.
func AppendJobLogInDir(dir, jobID, line string) error {
	appendJobLogMu.Lock()
	defer appendJobLogMu.Unlock()
	path, err := JobLogPathInDir(dir, jobID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("delegate_jobs: mkdir job log dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("delegate_jobs: open job log %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if !strings.HasSuffix(line, "\n") {
		line += "\n"
	}
	if _, err := f.WriteString(line); err != nil {
		return fmt.Errorf("delegate_jobs: append job log %q: %w", path, err)
	}
	return nil
}

// TailLog returns up to lines trailing lines of jobID's log from the
// default dir. A missing or unreadable log returns ("", nil) so callers
// (task_status) fall back gracefully without failing the tool. Only an
// invalid jobID is an error.
func TailLog(jobID string, lines int) (string, error) {
	return TailLogInDir(JobLogDir(), jobID, lines)
}

// TailLogInDir returns up to lines trailing lines of jobID's log inside dir.
func TailLogInDir(dir, jobID string, lines int) (string, error) {
	path, err := JobLogPathInDir(dir, jobID)
	if err != nil {
		return "", err
	}
	if lines <= 0 {
		lines = DefaultRecentOutputLines
	}
	content, ok := readTailBytes(path)
	if !ok {
		return "", nil
	}
	return tailLines(content, lines), nil
}

// readTailBytes reads up to the last 256 KiB of path. It returns ok=false
// for any filesystem issue (missing, unreadable, directory, …): tailing
// must never fail because of log I/O.
func readTailBytes(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return "", false
	}
	const maxTailBytes = 256 << 10 // 256 KiB
	if info.Size() > maxTailBytes {
		if _, err := f.Seek(info.Size()-maxTailBytes, io.SeekStart); err != nil {
			return "", false
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// tailLines returns the last n lines of content joined with "\n".
// A trailing newline is stripped; leading partial lines from a bounded
// read are kept as-is (callers show them as the most recent context).
func tailLines(content string, n int) string {
	if content == "" {
		return ""
	}
	trimmed := strings.TrimSuffix(content, "\n")
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) <= n {
		return trimmed
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func validateJobID(jobID string) error {
	if jobID == "" {
		return errors.New("delegate_jobs: job id is empty")
	}
	if jobID == "." || jobID == ".." || strings.Contains(jobID, "/") ||
		strings.Contains(jobID, "\\") || strings.Contains(jobID, "..") {
		return fmt.Errorf("delegate_jobs: invalid job id %q", jobID)
	}
	return nil
}
