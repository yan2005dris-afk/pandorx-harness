package domain

import (
	"errors"
	"testing"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func testFrozenTask(content string) pdddomain.FrozenTask {
	return pdddomain.FrozenTask{Slug: "task-a", Representation: pdddomain.RepresentationMarkdown, Revision: 3, Status: "progress", PlanHash: pdddomain.TaskContentHash([]byte(content))}
}

func TestFrozenConfigHashIsCanonical(t *testing.T) {
	config := FrozenConfig{
		Role: "implementer", Provider: "provider", Model: "model", Skills: []string{"beta", "alpha"},
		RequiredCapabilities: []string{"live_output"}, BudgetLines: 40, ExecutionTimeoutMS: 60000,
		ExecutionBudget: sdomain.ExecutionBudget{MaxTokens: 1000, MaxCostUSD: 2, MaxTurns: 8},
		Lenses:          []string{"specs-contract"}, BaseBranch: "develop",
		PDDGatePolicy: &PDDGatePolicy{DeclaredFiles: []string{"internal/app/"}}, RequireReviewApproval: true,
	}
	first, err := config.Hash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if again, _ := config.Hash(); again != first {
		t.Fatalf("same config hashed differently: %s != %s", again, first)
	}
	reordered := config
	reordered.Skills = []string{"alpha", "beta"}
	if hash, _ := reordered.Hash(); hash == first {
		t.Fatalf("skill order must change the hash: it can change the prompt")
	}
	changed := config
	changed.BudgetLines++
	if hash, _ := changed.Hash(); hash == first {
		t.Fatalf("a different budget kept the hash")
	}
	budgeted := config
	budgeted.ExecutionBudget.MaxTurns++
	if hash, _ := budgeted.Hash(); hash == first {
		t.Fatalf("a different execution budget kept the hash")
	}
}

func TestLineageFreezeIsWriteOnce(t *testing.T) {
	lineage := NewLineage("lin-1", "delegate:implementer", "the task")
	task := testFrozenTask("plan body")
	config := FrozenConfig{Role: "implementer", Provider: "provider", Model: "model", BudgetLines: 40}
	if err := lineage.Freeze(task, config); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	hash := lineage.ConfigHash
	if hash == "" || lineage.FrozenTask == nil || lineage.FrozenTask.PlanHash != task.PlanHash {
		t.Fatalf("frozen lineage = %+v, want the task snapshot and config hash", lineage)
	}
	// Editing the task after the freeze is reported, never re-frozen.
	edited := task
	edited.Revision, edited.PlanHash = 4, pdddomain.TaskContentHash([]byte("edited body"))
	var revision *pdddomain.RevisionDriftError
	if err := lineage.Freeze(edited, config); !errors.As(err, &revision) || !errors.Is(err, pdddomain.ErrTaskDrift) {
		t.Fatalf("re-freeze after edit = %v, want RevisionDriftError", err)
	}
	if lineage.FrozenTask.Revision != 3 || lineage.FrozenTask.PlanHash != task.PlanHash || lineage.ConfigHash != hash {
		t.Fatalf("frozen snapshot changed after an edit: %+v", lineage.FrozenTask)
	}
}
