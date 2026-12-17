package cliexec_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestRun(t *testing.T) {
	t.Run("live writer error is returned when child exits successfully", func(t *testing.T) {
		writeErr := errors.New("live output unavailable")
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{Stdout: "hello world\n"})
		_, err := cliexec.Run(context.Background(), cliexec.Spec{
			Bin:        bin,
			Args:       []string{"-c", "echo hello world"},
			LiveWriter: failingWriter{err: writeErr},
		})
		if err == nil {
			t.Fatal("expected LiveWriter.Write error, got nil")
		}
		if !errors.Is(err, writeErr) {
			t.Errorf("expected error to wrap %v, got %v", writeErr, err)
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) {
			t.Fatalf("expected *cliexec.RunError, got %T: %v", err, err)
		}
		if runErr.Kind != cliexec.KindFailed {
			t.Errorf("expected KindFailed, got %v", runErr.Kind)
		}
		if !runErr.Started || cliexec.RetryableBeforeEffect(err) {
			t.Errorf("started provider failure must not be retryable: %+v", runErr)
		}
		if runErr.Stdout != "hello world\n" {
			t.Errorf("expected captured stdout, got %q", runErr.Stdout)
		}
	})

	t.Run("success returns stdout and duration > 0", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{Stdout: "hello world\n"})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "echo hello world"},
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout != "hello world\n" {
			t.Errorf("expected 'hello world\\n', got %q", res.Stdout)
		}
		if res.Stderr != "" {
			t.Errorf("expected empty stderr, got %q", res.Stderr)
		}
		if res.Duration <= 0 {
			t.Errorf("expected duration > 0, got %v", res.Duration)
		}
	})

	t.Run("failure returns RunError with KindFailed and stderr and stdout", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{
			Stdout:   "some_out\n",
			Stderr:   "some_err\n",
			ExitCode: 2,
		})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "echo some_out; echo some_err >&2; exit 2"},
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) {
			t.Fatalf("expected *cliexec.RunError, got %T: %v", err, err)
		}
		if runErr.Kind != cliexec.KindFailed {
			t.Errorf("expected KindFailed, got %v", runErr.Kind)
		}
		if runErr.Stdout != "some_out\n" {
			t.Errorf("expected stdout 'some_out\\n', got %q", runErr.Stdout)
		}
		if runErr.Stderr != "some_err\n" {
			t.Errorf("expected stderr 'some_err\\n', got %q", runErr.Stderr)
		}
		if runErr.Unwrap() == nil {
			t.Errorf("expected unwrappable underlying error")
		}
		if res.Duration <= 0 {
			t.Errorf("expected duration > 0 on failure, got %v", res.Duration)
		}
	})

	t.Run("timeout returns RunError with KindTimeout", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{SleepSeconds: 1})
		spec := cliexec.Spec{
			Bin:     bin,
			Args:    []string{"-c", "sleep 1"},
			Timeout: 50 * time.Millisecond,
		}
		_, err := cliexec.Run(context.Background(), spec)
		if err == nil {
			t.Fatal("expected timeout error, got nil")
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) {
			t.Fatalf("expected *cliexec.RunError, got %T: %v", err, err)
		}
		if runErr.Kind != cliexec.KindTimeout {
			t.Errorf("expected KindTimeout, got %v", runErr.Kind)
		}
		if runErr.Timeout != 50*time.Millisecond {
			t.Errorf("expected timeout recorded as 50ms, got %v", runErr.Timeout)
		}
		if runErr.Unwrap() == nil {
			t.Errorf("expected unwrappable underlying error")
		}
	})

	t.Run("context cancellation returns RunError with KindCanceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(30 * time.Millisecond)
			cancel()
		}()

		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{SleepSeconds: 1})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "sleep 1"},
		}
		_, err := cliexec.Run(ctx, spec)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) {
			t.Fatalf("expected *cliexec.RunError, got %T: %v", err, err)
		}
		if runErr.Kind != cliexec.KindCanceled {
			t.Errorf("expected KindCanceled, got %v", runErr.Kind)
		}
		if runErr.Unwrap() == nil {
			t.Errorf("expected unwrappable underlying error")
		}
	})

	t.Run("extra env appended when Env != nil", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{
			StdoutEnvVars: []string{"TEST_VAR_123"},
		})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "echo $TEST_VAR_123"},
			Env:  []string{"TEST_VAR_123=magic_value"},
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout != "magic_value\n" {
			t.Errorf("expected 'magic_value\\n', got %q", res.Stdout)
		}
	})

	t.Run("inherits env when Env == nil", func(t *testing.T) {
		t.Setenv("TEST_INHERITED_VAR", "inherited_val")
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{
			StdoutEnvVars: []string{"TEST_INHERITED_VAR"},
		})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "echo $TEST_INHERITED_VAR"},
			Env:  nil,
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout != "inherited_val\n" {
			t.Errorf("expected 'inherited_val\\n', got %q", res.Stdout)
		}
	})

	t.Run("dir respected when non-empty", func(t *testing.T) {
		tmpDir := t.TempDir()
		realTmpDir, err := filepath.EvalSymlinks(tmpDir)
		if err != nil {
			realTmpDir = tmpDir
		}
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{StdoutWorkingDir: true})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "pwd"},
			Dir:  realTmpDir,
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		gotDir, _ := filepath.EvalSymlinks(filepath.Clean(res.Stdout[:len(res.Stdout)-1]))
		if gotDir != realTmpDir {
			t.Errorf("expected dir %q, got %q", realTmpDir, gotDir)
		}
	})

	t.Run("dir empty leaves working directory default", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{StdoutWorkingDir: true})
		spec := cliexec.Spec{
			Bin:  bin,
			Args: []string{"-c", "pwd"},
			Dir:  "",
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		gotDir, _ := filepath.EvalSymlinks(filepath.Clean(res.Stdout[:len(res.Stdout)-1]))
		realCwd, _ := filepath.EvalSymlinks(cwd)
		if gotDir != realCwd {
			t.Errorf("expected dir %q, got %q", realCwd, gotDir)
		}
	})

	t.Run("RunError preserves full output when child fails with live output", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{
			Stdout:   "some_out\n",
			Stderr:   "some_err\n",
			ExitCode: 2,
		})
		var live bytes.Buffer
		liveWriter := demuxer.New(&live)
		spec := cliexec.Spec{
			Bin:        bin,
			Args:       []string{"-c", "echo some_out; echo some_err >&2; exit 2"},
			LiveWriter: liveWriter,
		}
		_, err := cliexec.Run(context.Background(), spec)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var runErr *cliexec.RunError
		if !errors.As(err, &runErr) {
			t.Fatalf("expected *cliexec.RunError, got %T: %v", err, err)
		}
		if runErr.Kind != cliexec.KindFailed {
			t.Errorf("expected KindFailed, got %v", runErr.Kind)
		}
		if runErr.Stdout != "some_out\n" {
			t.Errorf("expected stdout 'some_out\\n', got %q", runErr.Stdout)
		}
		if runErr.Stderr != "some_err\n" {
			t.Errorf("expected stderr 'some_err\\n', got %q", runErr.Stderr)
		}
	})
}

func TestRetryableBeforeEffectRequiresTypedTemporaryPreStartFailure(t *testing.T) {
	if !cliexec.RetryableBeforeEffect(&cliexec.RunError{Kind: cliexec.KindFailed, RetryableBeforeEffect: true}) {
		t.Fatal("typed temporary pre-start failure should be retryable")
	}
	for name, err := range map[string]error{
		"started":  &cliexec.RunError{Kind: cliexec.KindFailed, Started: true, RetryableBeforeEffect: true},
		"timeout":  &cliexec.RunError{Kind: cliexec.KindTimeout, RetryableBeforeEffect: true},
		"canceled": &cliexec.RunError{Kind: cliexec.KindCanceled, RetryableBeforeEffect: true},
		"ordinary": errors.New("provider failed"),
	} {
		t.Run(name, func(t *testing.T) {
			if cliexec.RetryableBeforeEffect(err) {
				t.Fatalf("%T %v must not be retryable", err, err)
			}
		})
	}
}

func TestResolveBinary(t *testing.T) {
	t.Run("explicit path returned as-is when non-empty", func(t *testing.T) {
		got, err := cliexec.ResolveBinary("/custom/bin/mycli", "mycli")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "/custom/bin/mycli" {
			t.Errorf("expected /custom/bin/mycli, got %q", got)
		}
	})

	t.Run("resolves binary in PATH when explicit is empty", func(t *testing.T) {
		tmpDir := t.TempDir()
		fakeBin := testfake.Install(t, tmpDir, "fake-cli", testfake.Spec{Stdout: "ok\n"})
		t.Setenv("PATH", tmpDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		got, err := cliexec.ResolveBinary("", "fake-cli")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != fakeBin {
			t.Errorf("expected %q, got %q", fakeBin, got)
		}
	})

	t.Run("returns error when binary not found in PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir()) // empty PATH
		_, err := cliexec.ResolveBinary("", "non-existent-binary-xyz-123")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("streams live output while capturing complete buffers and duration", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{
			Stdout: "line 1\nline 2\n",
			Stderr: "err line\n",
		})
		var liveBuf bytes.Buffer
		spec := cliexec.Spec{
			Bin:        bin,
			LiveWriter: &liveBuf,
		}
		res, err := cliexec.Run(context.Background(), spec)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Stdout != "line 1\nline 2\n" {
			t.Errorf("expected stdout %q, got %q", "line 1\nline 2\n", res.Stdout)
		}
		if res.Stderr != "err line\n" {
			t.Errorf("expected stderr %q, got %q", "err line\n", res.Stderr)
		}
		liveOutput := liveBuf.String()
		if !strings.Contains(liveOutput, "line 1\nline 2\n") {
			t.Errorf("expected live output to contain stdout, got %q", liveOutput)
		}
		if !strings.Contains(liveOutput, "err line\n") {
			t.Errorf("expected live output to contain stderr, got %q", liveOutput)
		}
		if res.Duration <= 0 {
			t.Errorf("expected non-zero duration, got %v", res.Duration)
		}
	})

	t.Run("a demuxer on the live writer leaves the captured output byte for byte", func(t *testing.T) {
		raw := `{"type":"step_start","part":{"type":"step-start"}}` + "\n" +
			`{"type":"tool_use","part":{"type":"tool","tool":"read","state":{"input":{"path":"/work/go.mod"}}}}` + "\n" +
			`{"type":"step_finish","part":{"type":"step-finish","tokens":{"input":61953,"output":100}}}` + "\n"
		bin := testfake.Install(t, t.TempDir(), "fake-cli", testfake.Spec{Stdout: raw})
		var live bytes.Buffer
		dm := demuxer.New(&live)
		res, err := cliexec.Run(context.Background(), cliexec.Spec{Bin: bin, LiveWriter: dm})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		dm.Flush()
		if res.Stdout != raw {
			t.Errorf("captured stdout must be the raw output\nwant %q\ngot  %q", raw, res.Stdout)
		}
		wantLive := "  → Read /work/go.mod\n● step 1 done · 61.9k in / 100 out\n"
		if live.String() != wantLive {
			t.Errorf("expected live timeline %q, got %q", wantLive, live.String())
		}
	})
}
