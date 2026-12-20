package lineage

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = scrubGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

func scrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}

func initGitRepo(t *testing.T) string {
	t.Helper()
	clearGitEnvForTest(t)
	if exec.Command("git", "version").Run() != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	gitIn(t, root, "git", "init")
	gitIn(t, root, "git", "config", "user.email", "t@example.com")
	gitIn(t, root, "git", "config", "user.name", "T")
	gitIn(t, root, "git", "commit", "-q", "--allow-empty", "-m", "init")
	return root
}

func clearGitEnvForTest(t *testing.T) {
	t.Helper()
	var keys []string
	for _, e := range os.Environ() {
		key := e[:strings.IndexByte(e, '=')]
		if strings.HasPrefix(key, "GIT_") {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		_ = os.Unsetenv(key)
	}
}
