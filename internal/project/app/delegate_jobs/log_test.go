package delegate_jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTailLogReturnsTrailingLines verifies TailLog returns the last N lines.
func TestTailLogReturnsTrailingLines(t *testing.T) {
	dir := t.TempDir()
	// Build file with 30 distinct lines line-001..line-030.
	var sb strings.Builder
	for i := 1; i <= 30; i++ {
		sb.WriteString("line-")
		if i < 10 {
			sb.WriteString("00")
		} else if i < 20 {
			sb.WriteString("0")
		} else {
			sb.WriteString("0")
		}
		sb.WriteString(itoa(i))
		sb.WriteString("\n")
	}
	jobID := "job-tail-1"
	path := filepath.Join(dir, jobID+".log")
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		t.Fatalf("write log: %v", err)
	}
	got, err := TailLogInDir(dir, jobID, 20)
	if err != nil {
		t.Fatalf("TailLog: %v", err)
	}
	if got == "" {
		t.Fatal("expected non-empty tail, got empty")
	}
	tailLines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(tailLines) != 20 {
		t.Fatalf("tail lines = %d, want 20; tail=%q", len(tailLines), got)
	}
	if !strings.Contains(tailLines[0], "011") {
		t.Errorf("first tail line = %q, want line-011", tailLines[0])
	}
	if !strings.Contains(tailLines[19], "030") {
		t.Errorf("last tail line = %q, want line-030", tailLines[19])
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := "0123456789"
	s := ""
	for n > 0 {
		s = string(digits[n%10]) + s
		n /= 10
	}
	return s
}

// TestTailLogMissingFileGraceful verifies a missing log returns empty without error.
func TestTailLogMissingFileGraceful(t *testing.T) {
	dir := t.TempDir()
	got, err := TailLogInDir(dir, "no-such-job", 20)
	if err != nil {
		t.Fatalf("TailLog missing: %v", err)
	}
	if got != "" {
		t.Fatalf("got = %q, want empty", got)
	}
}

// TestTailLogInvalidJobID rejects path traversal.
func TestTailLogInvalidJobID(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"", "../escape", "a/b", "..", ".", "/abs"} {
		if _, err := TailLogInDir(dir, id, 20); err == nil {
			t.Errorf("TailLog(%q) expected error, got nil", id)
		}
	}
}

// TestAppendJobLogRoundTrip verifies AppendJobLog + TailLog round trip.
func TestAppendJobLogRoundTrip(t *testing.T) {
	dir := t.TempDir()
	jobID := "job-append-1"
	for i := 0; i < 5; i++ {
		if err := AppendJobLogInDir(dir, jobID, "entry-"+itoa(i)); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	got, err := TailLogInDir(dir, jobID, 3)
	if err != nil {
		t.Fatalf("tail: %v", err)
	}
	if !strings.Contains(got, "entry-2") || !strings.Contains(got, "entry-4") {
		t.Errorf("tail = %q, want entry-2..entry-4", got)
	}
	if strings.Contains(got, "entry-0") {
		t.Errorf("tail = %q, should not contain entry-0 with 3-line tail", got)
	}
}
