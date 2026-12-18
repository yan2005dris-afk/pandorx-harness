package domain

import (
	"errors"
	"strings"
	"testing"
)

func frozenTask(content string) FrozenTask {
	return FrozenTask{Slug: "task-a", Representation: RepresentationMarkdown, Revision: 3, Status: "progress", PlanHash: TaskContentHash([]byte(content))}
}

func TestTaskContentHashIsVersionedAndStable(t *testing.T) {
	first := TaskContentHash([]byte("plan body"))
	if first != TaskContentHash([]byte("plan body")) || first == TaskContentHash([]byte("plan body edited")) || first == TaskContentHash(nil) {
		t.Fatalf("hash is not a stable function of the content: %q", first)
	}
	if !strings.HasPrefix(first, "sha256:") || len(first) != len("sha256:")+64 {
		t.Fatalf("hash = %q, want a sha256 hex digest", first)
	}
}

func TestFrozenTaskDriftNamesTheCause(t *testing.T) {
	frozen := frozenTask("plan body")
	if err := frozen.Drift(frozen); err != nil {
		t.Fatalf("unchanged task drifted: %v", err)
	}
	newer := frozen
	newer.Revision = 4
	var revision *RevisionDriftError
	if err := frozen.Drift(newer); !errors.As(err, &revision) || !errors.Is(err, ErrTaskDrift) || revision.Current != 4 {
		t.Fatalf("revision drift = %v, want RevisionDriftError current 4", err)
	}
	edited := frozen
	edited.PlanHash = TaskContentHash([]byte("plan body edited"))
	var content *ContentDriftError
	if err := frozen.Drift(edited); !errors.As(err, &content) || !errors.Is(err, ErrTaskDrift) {
		t.Fatalf("content drift = %v, want ContentDriftError", err)
	}
}
