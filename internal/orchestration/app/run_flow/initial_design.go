package run_flow

import (
	"context"
	"fmt"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func (s *Service) runInitialDesign(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage, reason string, providers map[string]Provider, resolved resolvedProfiles) (*RunFlowResult, error) {
	var step orchestration.StepSpec
	for _, candidate := range req.FlowSpec.Steps {
		if strings.EqualFold(strings.TrimSpace(candidate.Role), "orchestrator") {
			step = candidate
			break
		}
	}
	if step.ProviderRef == "" {
		return nil, fmt.Errorf("initial design requires an orchestrator step")
	}

	manager := NewWorktreeManager(req.WorkspaceDir)
	var worktree *JobWorktree
	var err error
	if lineage == nil {
		id, err := orchestration.NewLineageID()
		if err != nil {
			return nil, err
		}
		lineage = orchestration.NewLineage(id, req.FlowSpec.Name, req.Task)
		if _, err := lineage.PinFlow(*req.FlowSpec); err != nil {
			return nil, fmt.Errorf("run_flow: pin flow template: %w", err)
		}
		lineage.ChatSessionID = req.ChatSessionID
		worktree, err = manager.CreateWithOptions(ctx, WorktreeOptions{JobID: id, Task: "plan initial design"})
		if err != nil {
			return nil, fmt.Errorf("create isolated design worktree: %w", err)
		}
		lineage.PDDGatePolicy = &orchestration.PDDGatePolicy{DeclaredFiles: []string{"docs/plan/**.md"}, PlanningOnly: true}
		lineage.InputBranch, lineage.InputBaseSHA, lineage.ReviewWorktree = worktree.Branch, worktree.BaseSHA(), worktree.Dir
		lineage.RegisterResolvedCapabilities(resolved.ordered)
	} else {
		if req.PlanDecision == "" {
			return nil, fmt.Errorf("initial design requires a decision on its pending revision")
		}
		if lineage.State != sdomain.StateAwaitingPlanApproval {
			if replay, result, err := s.resolveRecordedPlanApproval(ctx, req, lineage); err != nil {
				return nil, err
			} else if replay {
				return result, nil
			}
			return nil, fmt.Errorf("initial design requires a decision on its pending revision")
		}
		worktree, err = manager.ReopenInput(ctx, lineage.ID, lineage.ReviewWorktree, lineage.InputBranch, lineage.InputBaseSHA)
		if err != nil {
			return nil, err
		}
		head, err := manager.revParse(ctx, worktree.Dir, "HEAD")
		if err != nil || head != lineage.DesignHeadSHA {
			return nil, fmt.Errorf("the design checkpoint commit changed since it was submitted")
		}
		status, err := manager.run(ctx, worktree.Dir, append([]string{"status", "--porcelain", "--untracked-files=normal"}, statusPaths()...)...)
		if err != nil || strings.TrimSpace(string(status)) != "" {
			return nil, fmt.Errorf("the design checkpoint has unreviewed changes")
		}
		if req.PlanDecision == "approve" && head == lineage.InputBaseSHA {
			return nil, fmt.Errorf("the initial design has no Markdown changes to approve")
		}
		if req.PlanDecision == "request_changes" && strings.TrimSpace(req.PlanFeedback) == "" {
			return nil, fmt.Errorf("initial design revision requires feedback")
		}
		outcome, err := s.claimApproval(ctx, req, lineage, pdddomain.ProposalKindPlan, req.PlanRevision, req.PlanDecision, req.PlanFeedback)
		if err != nil {
			return nil, err
		}
		if !outcome.Run {
			return replayResult(lineage, outcome.Approval), nil
		}
		if err := lineage.DecidePlan(req.PlanRevision, req.PlanDecision, req.PlanFeedback); err != nil {
			return nil, err
		}
		if err := refinement.MarkApplied(ctx, s.approvals, outcome.Approval); err != nil {
			return nil, err
		}
		if req.PlanDecision != "request_changes" {
			state := sdomain.StateApproved
			if req.PlanDecision == "reject" {
				state = sdomain.StateInvalidated
			}
			if err := lineage.Transition(state); err != nil {
				return nil, err
			}
			receipt, err := lineage.Finalize()
			if err != nil {
				return nil, err
			}
			if err := req.Sink.Save(ctx, lineage); err != nil {
				return nil, err
			}
			return &RunFlowResult{Lineage: lineage, StepsExecuted: len(lineage.StepsList()), TerminalState: state, Receipt: receipt}, nil
		}
		if err := lineage.Transition(sdomain.StatePlanning); err != nil {
			return nil, err
		}
		reason = "el humano solicitó una revisión del diseño"
	}

	// The design execution carries the flow's budget too, so its receipt and
	// its resume report the same limits the gate enforced (ADR 0046 D1).
	lineage.ExecutionBudget = lineage.ExecutionBudget.MostRestrictive(executionBudgetOf(req.FlowSpec))

	req.WorkspaceDir = worktree.Dir
	req.DirectFulfillment = true
	step.PromptTemplate = "Fase de planificación: " + reason + ".\n" + PlanningScopeInstructions +
		" Report the reason, document paths, and what needs approval.\n\n" + step.PromptTemplate
	task := req.Task
	if req.PlanFeedback != "" {
		task += "\n\nHuman design feedback:\n" + req.PlanFeedback
	}
	rc := renderContext{Task: task, Vars: step.Vars, ProjectProfile: s.projectContextText(ctx), lineage: lineage}
	steps := len(lineage.StepsList())
	parent := ""
	if last := lineage.Last(); last != nil {
		parent = last.StepID
	}
	if err := s.runOrchestrator(withDelegatedRole(ctx, "orchestrator"), req, lineage, providers, resolved.byRef, step, rc, governance.HashString(task), parent, &steps); err != nil {
		return s.failClosed(ctx, req, lineage, steps, err)
	}
	if err := verifyPlanningScope(ctx, worktree.Dir, worktree.BaseSHA(), lineage.PDDGatePolicy.DeclaredFiles); err != nil {
		return s.failClosed(ctx, req, lineage, steps, err)
	}
	if err := worktree.Checkpoint(ctx, "pandorx: document initial design"); err != nil {
		return s.failClosed(ctx, req, lineage, steps, err)
	}
	lineage.DesignHeadSHA, err = manager.revParse(ctx, worktree.Dir, "HEAD")
	if err != nil {
		return s.failClosed(ctx, req, lineage, steps, err)
	}
	last := lineage.Last()
	lineage.RecordPlanRevision(last.StepID, last.OutputHash, last.ProviderSessionID)
	if err := lineage.Transition(sdomain.StateAwaitingPlanApproval); err != nil {
		return s.failClosed(ctx, req, lineage, steps, err)
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return nil, err
	}
	result := pendingPlanResult(lineage, steps)
	result.PlanningReason = reason
	return result, nil
}
