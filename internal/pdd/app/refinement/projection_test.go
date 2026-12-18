package refinement_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const demoDocument = "# Plan: Demo\n\nStatus: progress\nRevision: 3\n\n## 1. Scope\n\n- S1: demo.\n"

type projectionEnv struct {
	workspace string
	dbPath    string
	ledger    *pddsqlite.ApprovalStoreSQLite
	mirror    *pddsqlite.BoardStoreSQLite
	approval  pdddomain.Approval
}

func newProjectionEnv(t *testing.T) *projectionEnv {
	t.Helper()
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "pdd", "progress")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "demo.md"), []byte(demoDocument), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := platformsqlite.Open(dbPath, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mirror := pddsqlite.NewBoardStoreSQLite(db)
	if _, err := mirror.UpsertTask(context.Background(), board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress}); err != nil {
		t.Fatalf("create mirror row: %v", err)
	}
	ledger := pddsqlite.NewApprovalStoreSQLite(db)
	approval, claimed, err := ledger.Claim(context.Background(), pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: "lin-1", Kind: pdddomain.ProposalKindPlan, Revision: 1},
		TaskSlug: "demo", Decision: pdddomain.DecisionApprove,
	})
	if err != nil || !claimed {
		t.Fatalf("claim approval = %+v, %v; want the first writer", approval, err)
	}
	return &projectionEnv{workspace: workspace, dbPath: dbPath, ledger: ledger, mirror: mirror, approval: approval}
}

func (e *projectionEnv) projector(mirror board.Repository) *refinement.Projector {
	if mirror == nil {
		mirror = e.mirror
	}
	return &refinement.Projector{Ledger: e.ledger, Mirror: mirror, WorkspaceDir: e.workspace}
}

func (e *projectionEnv) document(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(e.workspace, "pdd", "progress", "demo.md"))
	if err != nil {
		t.Fatalf("read living document: %v", err)
	}
	return string(content)
}

func (e *projectionEnv) proposal() refinement.Projection {
	return refinement.Projection{TaskSlug: "demo", LineageID: "lin-1", ChatSessionID: "chat-1"}
}

type flakyMirror struct {
	board.Repository
	remaining int
}

func (m *flakyMirror) UpsertTask(ctx context.Context, task board.Task) (board.Task, error) {
	if m.remaining > 0 {
		m.remaining--
		return board.Task{}, errors.New("simulated crash between markdown and mirror")
	}
	return m.Repository.UpsertTask(ctx, task)
}

func TestApplyProjectsExactlyOneTaskRevision(t *testing.T) {
	env := newProjectionEnv(t)
	ctx := context.Background()
	revision, err := env.projector(nil).Apply(ctx, env.approval, env.proposal())
	if err != nil || revision != 4 {
		t.Fatalf("Apply = %d, %v; want task revision 4", revision, err)
	}
	document := env.document(t)
	if !strings.Contains(document, "Revision: 4") || !strings.Contains(document, "Approval: "+env.approval.ID) ||
		!strings.Contains(document, pdddomain.ApprovalSectionHeading) || !strings.Contains(document, "- Verdict: approved") {
		t.Fatalf("document = %q, want revision 4 with the approval metadata and section", document)
	}
	task, err := env.mirror.GetTaskBySlug(ctx, "demo")
	if err != nil || task.LineageID != "lin-1" || task.ChatSessionID != "chat-1" || task.ReviewVerdict != "approved" {
		t.Fatalf("mirror = %+v, %v; want the link fields", task, err)
	}
	if stored, err := env.ledger.GetByProposal(ctx, env.approval.Proposal); err != nil || stored.State != pdddomain.ApprovalApplied || stored.TaskRevision != 4 {
		t.Fatalf("stored approval = %+v, %v; want applied at 4", stored, err)
	}
	if retry, err := env.projector(nil).Apply(ctx, env.approval, env.proposal()); err != nil || retry != 4 || env.document(t) != document {
		t.Fatalf("retry = %d, %v; want revision 4 unchanged", retry, err)
	}

	// A crash between markdown and mirror leaves the approval pending; the
	// retry reconciles the mirror without a second increment.
	next, _, err := env.ledger.Claim(ctx, pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: "lin-2", Kind: pdddomain.ProposalKindPlan, Revision: 1},
		TaskSlug: "demo", Decision: pdddomain.DecisionApprove,
	})
	if err != nil {
		t.Fatal(err)
	}
	crashed := &refinement.Projector{Ledger: env.ledger, Mirror: &flakyMirror{Repository: env.mirror, remaining: 1}, WorkspaceDir: env.workspace}
	if _, err := crashed.Apply(ctx, next, env.proposal()); err == nil {
		t.Fatal("Apply with a failing mirror succeeded, want the partial write reported")
	}
	if stored, err := env.ledger.GetByProposal(ctx, next.Proposal); err != nil || stored.State != pdddomain.ApprovalPending {
		t.Fatalf("approval after crash = %+v, %v; want pending", stored, err)
	}
	// import-pdd reconstructs the mirror from the authoritative document, and
	// the retry then closes the ledger without a second revision bump.
	if result, err := board.ImportPDDMarkdown(ctx, env.mirror, env.workspace); err != nil || result.Imported != 1 {
		t.Fatalf("import after crash = %+v, %v; want the living document imported", result, err)
	}
	if imported, err := env.mirror.GetTaskBySlug(ctx, "demo"); err != nil || !strings.Contains(imported.PlanMarkdown, "Approval: "+next.ID) {
		t.Fatalf("mirror after import = %+v, %v; want the projected document", imported, err)
	}
	reconciled, err := env.projector(nil).Apply(ctx, next, env.proposal())
	if err != nil || reconciled != 5 {
		t.Fatalf("reconcile = %d, %v; want revision 5", reconciled, err)
	}
	if document := env.document(t); !strings.Contains(document, "Revision: 5") || strings.Contains(document, "Revision: 6") {
		t.Fatalf("document after reconcile = %q, want exactly one more increment", document)
	}
}

func TestConcurrentProjectionsApplyExactlyOnce(t *testing.T) {
	env := newProjectionEnv(t)
	second, err := platformsqlite.Open(env.dbPath, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open second connection: %v", err)
	}
	defer second.Close()
	projectors := []*refinement.Projector{
		env.projector(nil),
		{Ledger: pddsqlite.NewApprovalStoreSQLite(second), Mirror: env.mirror, WorkspaceDir: env.workspace},
	}
	results := make([]int64, len(projectors))
	errs := make([]error, len(projectors))
	var wg sync.WaitGroup
	for i, projector := range projectors {
		wg.Add(1)
		go func(i int, projector *refinement.Projector) {
			defer wg.Done()
			results[i], errs[i] = projector.Apply(context.Background(), env.approval, env.proposal())
		}(i, projector)
	}
	wg.Wait()
	for i := range errs {
		if errs[i] != nil || results[i] != 4 {
			t.Fatalf("projector %d = %d, %v; want revision 4", i, results[i], errs[i])
		}
	}
	if document := env.document(t); !strings.Contains(document, "Revision: 4") || strings.Contains(document, "Revision: 5") {
		t.Fatalf("document = %q, want exactly one increment", document)
	}
}
