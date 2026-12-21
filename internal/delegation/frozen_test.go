package delegation

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

func writeTicket(t *testing.T, root, column, slug, content string) string {
	t.Helper()
	path := filepath.Join(root, "pdd", column, slug+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolvePlanTicketFreezesMarkdownAndReportsDrift(t *testing.T) {
	root := t.TempDir()
	path := writeTicket(t, root, "progress", "frozen-task", "# Plan: Frozen\n\nStatus: progress\nRevision: 7\n\nbody one\n")
	cfg := runner.DelegateConfig{WorkspaceDir: root, WorkspaceFiles: workspaceFilesOS{}}

	resolved, err := resolvePlanTicket(t.Context(), cfg, "frozen-task")
	if err != nil || resolved.Entry == nil || resolved.Frozen == nil {
		t.Fatalf("resolve = %+v, %v", resolved, err)
	}
	frozen := *resolved.Frozen
	if frozen.Representation != pdd.RepresentationMarkdown || frozen.Revision != 7 || frozen.Status != "progress" ||
		frozen.PlanHash != pdd.TaskContentHash([]byte(resolved.Entry.Body)) {
		t.Fatalf("frozen = %+v, want the markdown snapshot at revision 7", frozen)
	}

	// An edit after the freeze does not change the snapshot; a fresh read drifts.
	if err := os.WriteFile(path, []byte("# Plan: Frozen\n\nStatus: progress\nRevision: 7\n\nbody two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if frozen.PlanHash != pdd.TaskContentHash([]byte(resolved.Entry.Body)) {
		t.Fatalf("the frozen hash changed with the edit")
	}
	fresh, err := resolvePlanTicket(t.Context(), cfg, "frozen-task")
	if err != nil || fresh.Frozen == nil {
		t.Fatalf("re-read = %+v, %v", fresh, err)
	}
	var contentDrift *pdd.ContentDriftError
	if err := frozen.Drift(*fresh.Frozen); !errors.As(err, &contentDrift) || !errors.Is(err, pdd.ErrTaskDrift) {
		t.Fatalf("drift after edit = %v, want ContentDriftError", err)
	}

	// A new revision is reported as revision drift, which explains the hash.
	writeTicket(t, root, "progress", "frozen-task", "# Plan: Frozen\n\nStatus: progress\nRevision: 8\n\nbody two\n")
	fresh, err = resolvePlanTicket(t.Context(), cfg, "frozen-task")
	if err != nil || fresh.Frozen == nil {
		t.Fatalf("re-read = %+v, %v", fresh, err)
	}
	var revisionDrift *pdd.RevisionDriftError
	if err := frozen.Drift(*fresh.Frozen); !errors.As(err, &revisionDrift) || revisionDrift.Current != 8 {
		t.Fatalf("drift after revision = %v, want RevisionDriftError at 8", err)
	}
}
