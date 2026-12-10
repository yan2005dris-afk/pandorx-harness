package cliexec_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
)

func printTempEnv(t *testing.T, ctx context.Context, env []string) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	res, err := cliexec.Run(ctx, cliexec.Spec{
		Bin:  sh,
		Args: []string{"-c", `printf '%s|%s|%s|%s' "$TMPDIR" "$TMP" "$TEMP" "$GOTMPDIR"`},
		Env:  env,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res.Stdout
}

func TestJobTempDirReachesTheProviderProcess(t *testing.T) {
	dir := t.TempDir()
	ctx := cliexec.WithTempDir(context.Background(), dir)
	if got, want := printTempEnv(t, ctx, nil), strings.Repeat(dir+"|", 3)+dir; got != want {
		t.Fatalf("env = %q, want %q", got, want)
	}
}

func TestProviderEnvWinsOverJobTempDir(t *testing.T) {
	ctx := cliexec.WithTempDir(context.Background(), t.TempDir())
	got := printTempEnv(t, ctx, []string{"GOTMPDIR=/provider/choice"})
	if !strings.HasSuffix(got, "|/provider/choice") {
		t.Fatalf("env = %q, want the provider's GOTMPDIR", got)
	}
}

func TestWithoutJobTempDirNothingChanges(t *testing.T) {
	t.Setenv("TMPDIR", "/inherited")
	t.Setenv("GOTMPDIR", "")
	if got := printTempEnv(t, context.Background(), nil); !strings.HasPrefix(got, "/inherited|") {
		t.Fatalf("env = %q, want the inherited TMPDIR", got)
	}
	if cliexec.TempDirFrom(context.Background()) != "" {
		t.Fatal("no temp dir outside a job")
	}
}
