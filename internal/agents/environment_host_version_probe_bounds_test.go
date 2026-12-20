package agents

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// TestFileVersionBoundsOutput proves the probe's memory is bounded by the
// output cap and not by the size of the agent binary's stdout.
//
// Covers S3 "bounded timeout and bounded output".
func TestFileVersionBoundsOutput(t *testing.T) {
	dir := t.TempDir()
	// 8 MiB of stdout with no newline, so the whole output is one line.
	script := testfake.Install(t, dir, "chatty", testfake.Spec{
		Stdout:       "A",
		StdoutRepeat: 8 * 1024 * 1024,
	})

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	env := NewEnvironmentHost()
	got, err := env.FileVersion(context.Background(), script)
	if err != nil {
		t.Fatalf("FileVersion: %v", err)
	}

	runtime.ReadMemStats(&after)

	// The host adapter caps the version at 200 bytes; the constant is
	// unexported, so the bound is spelled here.
	const maxVersionLength = 200
	if len(got) > maxVersionLength {
		t.Errorf("version length = %d, want at most %d", len(got), maxVersionLength)
	}
	if !strings.HasPrefix(got, "AAAA") {
		t.Errorf("version = %q, want it to keep the first bytes of the output", got)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 16<<20 {
		t.Errorf("the probe allocated %d bytes for an 8MiB flood; the output is not bounded", allocated)
	}
}

// TestFileVersionBoundsWaitWithDescendant proves a descendant that inherits
// the stdout pipe cannot keep the probe blocked past its deadline.
//
// Covers S3 "bounded timeout" and the "bounded wait" guarantee.
func TestFileVersionBoundsWaitWithDescendant(t *testing.T) {
	dir := t.TempDir()
	// The descendant inherits stdout and keeps it open after the fake exits,
	// so a read-to-EOF would block even after the direct child is gone.
	script := testfake.Install(t, dir, "hanger", testfake.Spec{
		Stdout:            "1.0.0\n",
		HoldStdoutSeconds: 10,
	})

	env := &EnvironmentHost{timeout: 300 * time.Millisecond}

	done := make(chan error, 1)
	start := time.Now()
	go func() {
		_, err := env.FileVersion(context.Background(), script)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error: the probe could not read a complete version")
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("the probe stayed blocked for %s; the wait is not bounded", elapsed)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("FileVersion never returned: a descendant holding the stdout pipe keeps the probe blocked")
	}
}

// TestFileVersionAttributesTimeout proves a timed-out probe says it timed
// out, instead of surfacing an opaque exec error such as "signal: killed".
//
// Covers S3 "a failing, missing or hanging version command degrades the
// report".
func TestFileVersionAttributesTimeout(t *testing.T) {
	dir := t.TempDir()
	// The fake is the process that holds stdout, so the killed process is the
	// one holding it.
	script := testfake.Install(t, dir, "slow", testfake.Spec{SleepSeconds: 30})

	env := &EnvironmentHost{timeout: 300 * time.Millisecond}
	_, err := env.FileVersion(context.Background(), script)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error = %q, want it to report the timeout", err.Error())
	}
	if strings.Contains(err.Error(), "signal: killed") {
		t.Errorf("error = %q, want the opaque exec error to be replaced", err.Error())
	}
}
