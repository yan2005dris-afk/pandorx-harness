package worktree

import (
	"strings"
	"testing"
)

func TestPrefixWorktreeDirName(t *testing.T) {
	t.Run("prepends project prefix once", func(t *testing.T) {
		got := prefixWorktreeDirName("jasrapo-backend", "brydyan-feat-pb03-job-123", "job-123")
		if got != "jasrapo-backend-brydyan-feat-pb03-job-123" {
			t.Fatalf("got %q, want jasrapo-backend-brydyan-feat-pb03-job-123", got)
		}
		if again := prefixWorktreeDirName("jasrapo-backend", got, "job-123"); again != got {
			t.Fatalf("double-prefixed: %q", again)
		}
	})

	t.Run("preserves prefix and unique suffix when truncating to 80 chars", func(t *testing.T) {
		longDir := "brydyan-feat-implementar-solo-pb-05-verificacion-y-lectura-de-datos-job-179861993425614957"
		got := prefixWorktreeDirName("jasrapo-backend", longDir, "job-179861993425614957")
		if len(got) > 80 {
			t.Fatalf("len(%q) = %d, want <= 80", got, len(got))
		}
		if !strings.HasPrefix(got, "jasrapo-backend-") {
			t.Fatalf("missing project prefix in %q", got)
		}
		if !strings.HasSuffix(got, "-job-179861993425614957") {
			t.Fatalf("missing unique suffix in %q", got)
		}
	})
}
