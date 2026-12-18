package refinement

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	gitdoc "github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor/adapters/git"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

type Projection struct {
	TaskSlug      string
	LineageID     string
	ChatSessionID string
}

// Projector applies an approval to exactly one task revision; a retry after a
// crash reconciles the missing half instead of incrementing again.
type Projector struct {
	Ledger       Ledger
	Mirror       board.Repository
	WorkspaceDir string
}

func (p *Projector) Apply(ctx context.Context, approval pdddomain.Approval, proposal Projection) (int64, error) {
	if p == nil || p.Ledger == nil || strings.TrimSpace(approval.ID) == "" {
		return 0, errors.New("refinement projection: approval ledger and id are required")
	}
	if approval.State == pdddomain.ApprovalApplied {
		return approval.TaskRevision, nil
	}
	proposal.TaskSlug = strings.TrimSpace(proposal.TaskSlug)
	if approval.Decision != pdddomain.DecisionApprove || p.Mirror == nil || proposal.TaskSlug == "" {
		_, err := p.Ledger.MarkApplied(ctx, approval.ID, 0)
		return 0, err
	}
	path, content, found, err := board.FindLivingDocument(p.WorkspaceDir, proposal.TaskSlug)
	if err != nil {
		return 0, err
	}
	if !found {
		// A board-only task has no authoritative markdown revision, so the
		// approval closes without a task revision (ADR 0033 D2).
		_, err := p.Ledger.MarkApplied(ctx, approval.ID, 0)
		return 0, err
	}
	status := board.TaskStatusPlan
	if column, ok := pdddomain.ColumnFromPath(path); ok {
		if canonical, ok := pdddomain.StatusFor(column); ok {
			status = board.TaskStatus(canonical)
		}
	}
	if documentStatus, err := pdddomain.DocumentStatus(content); err == nil && pdddomain.IsCanonicalStatus(documentStatus) {
		status = board.TaskStatus(documentStatus)
	}

	taskRevision, err := p.applyMarkdown(filepath.Join(p.WorkspaceDir, filepath.FromSlash(path)), approval, proposal)
	if err != nil {
		return 0, fmt.Errorf("refinement projection: update %s: %w", path, err)
	}
	if err := p.projectMirror(ctx, proposal, status, approval.Decision.Verdict()); err != nil {
		return 0, fmt.Errorf("refinement projection: %s is at revision %d but the mirror failed; retry or run import-pdd: %w", path, taskRevision, err)
	}
	if _, err := p.Ledger.MarkApplied(ctx, approval.ID, taskRevision); err != nil {
		if stored, getErr := p.Ledger.GetByProposal(ctx, approval.Proposal); getErr == nil &&
			stored.State == pdddomain.ApprovalApplied && stored.TaskRevision == taskRevision {
			return taskRevision, nil
		}
		return 0, err
	}
	return taskRevision, nil
}

// applyMarkdown writes the approval marker and section under the document
// lock. On a CAS conflict the marker check makes the retry safe, so it
// re-reads the actual revision and retries.
func (p *Projector) applyMarkdown(path string, approval pdddomain.Approval, proposal Projection) (int64, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	expected, err := pdddomain.DocumentRevision(content)
	if err != nil {
		return 0, err
	}
	lines := []string{
		"- Approval: " + approval.ID,
		"- Lineage: " + proposal.LineageID,
		fmt.Sprintf("- Proposal: %s@%d", approval.Proposal.Kind, approval.Proposal.Revision),
		"- Decision: " + string(approval.Decision),
		"- Verdict: " + approval.Decision.Verdict(),
	}
	section := strings.Join(lines, "\n")
	for attempt := 0; attempt < 5; attempt++ {
		revision, err := gitdoc.UpdateDocument(path, expected, func(current []byte) ([]byte, bool, error) {
			existing, err := pdddomain.ApprovalID(current)
			if err != nil {
				return nil, false, err
			}
			if existing == approval.ID {
				// A previous attempt already wrote the markdown: only the
				// mirror and the ledger remain (never a second bump).
				return current, false, nil
			}
			updated, err := pdddomain.RewriteApproval(current, approval.ID)
			if err != nil {
				return nil, false, err
			}
			return pdddomain.UpsertApprovalSection(updated, section), true, nil
		})
		var conflict *pdddomain.RevisionConflictError
		if errors.As(err, &conflict) {
			expected = conflict.Actual
			continue
		}
		return revision, err
	}
	return 0, fmt.Errorf("living document %s kept changing; retry the projection", path)
}

func (p *Projector) projectMirror(ctx context.Context, proposal Projection, status board.TaskStatus, verdict string) error {
	task, err := p.Mirror.GetTaskBySlug(ctx, proposal.TaskSlug)
	switch {
	case errors.Is(err, board.ErrTaskNotFound):
		task = board.Task{Slug: proposal.TaskSlug, Title: proposal.TaskSlug}
	case err != nil:
		return err
	}
	expected := task.Revision
	task.Status = status
	if proposal.LineageID != "" {
		task.LineageID = proposal.LineageID
	}
	if proposal.ChatSessionID != "" {
		task.ChatSessionID = proposal.ChatSessionID
	}
	if verdict != "" {
		task.ReviewVerdict = verdict
	}
	task.ExpectedRevision = &expected
	if _, err := p.Mirror.UpsertTask(ctx, task); err != nil {
		var conflict *pdddomain.RevisionConflictError
		if errors.As(err, &conflict) {
			if current, getErr := p.Mirror.GetTaskBySlug(ctx, proposal.TaskSlug); getErr == nil &&
				current.LineageID == task.LineageID && current.ChatSessionID == task.ChatSessionID &&
				current.ReviewVerdict == task.ReviewVerdict {
				return nil
			}
		}
		return err
	}
	return nil
}
