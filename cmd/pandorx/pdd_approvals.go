package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	orchs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// refinementLedgerSchemaVersion is the workspace schema that added the ledger.
const refinementLedgerSchemaVersion = 18

// openApprovalReadDB opens the workspace database read-only when it exists and
// already carries the approval ledger. It never migrates: a missing or older
// database has no approvals to show and returns (nil, nil).
func openApprovalReadDB(ctx context.Context, rootDir string) (*sqlite.DB, error) {
	path, err := storage.ProjectDBPath(rootDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workspace database %s: %w", path, err)
	}
	db, err := sqlite.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	version, err := db.SchemaVersion(ctx, sqlite.ScopeWorkspace)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("read workspace schema version of %s: %w", path, err)
	}
	if version < refinementLedgerSchemaVersion {
		_ = db.Close()
		return nil, nil
	}
	return db, nil
}

func newPddApprovalsCmd() *cobra.Command {
	var workspace, state string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "approvals [slug]",
		Short: "Show refinement approvals recorded for a task",
		Long: "Reads the refinement approval ledger without migrating the workspace database.\n" +
			"Rows are listed newest first; with a slug only that task's approvals are shown.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			slug := ""
			if len(args) == 1 {
				slug = args[0]
			}
			db, err := openApprovalReadDB(cmd.Context(), ws.Dir)
			if err != nil {
				return err
			}
			if db == nil {
				if asJSON {
					return writeJSON(cmd, map[string]any{"count": 0, "approvals": []pdddomain.Approval{}})
				}
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No refinement approvals recorded.")
				return err
			}
			defer db.Close()

			approvals, err := pddsqlite.NewApprovalStoreSQLite(db).List(cmd.Context(), slug, pdddomain.ApprovalState(state))
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, map[string]any{"count": len(approvals), "approvals": approvals})
			}
			for _, approval := range approvals {
				printApproval(cmd.OutOrStdout(), approval)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then cwd)")
	cmd.Flags().StringVar(&state, "state", "", "filter by state: pending or applied")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit approvals as JSON")
	return cmd
}

// printApproval writes one approval line with its decision and task revision.
func printApproval(out io.Writer, approval pdddomain.Approval) {
	fmt.Fprintf(out, "%s [%s] %s %s task=%s task-revision=%d key=%s\n",
		approval.ID, approval.State, approval.Decision, approval.Proposal,
		approval.TaskSlug, approval.TaskRevision, approval.IdempotencyKey)
}

// latestApproval returns the newest approval of a task, if any.
func latestApproval(ctx context.Context, ledger *pddsqlite.ApprovalStoreSQLite, slug string) (pdddomain.Approval, bool, error) {
	approvals, err := ledger.List(ctx, slug, "")
	if err != nil || len(approvals) == 0 {
		return pdddomain.Approval{}, false, err
	}
	return approvals[0], true, nil
}

// approvalFindings is R6: the ledger, its task projection and the living
// document must agree. It is read-only and never migrates the database.
func approvalFindings(ctx context.Context, rootDir string) ([]pdd_doctor.Finding, error) {
	db, err := openApprovalReadDB(ctx, rootDir)
	if err != nil || db == nil {
		return nil, err
	}
	defer db.Close()

	ledger := pddsqlite.NewApprovalStoreSQLite(db)
	mirror := pddsqlite.NewBoardStoreSQLite(db)
	lineages := orchs.NewLineageStoreSQLite(db)
	approvals, err := ledger.List(ctx, "", "")
	if err != nil {
		return nil, err
	}

	var findings []pdd_doctor.Finding
	add := func(path, detail string) {
		findings = append(findings, pdd_doctor.Finding{
			Rule: pdd_doctor.R6, Path: path, Suggestion: pdd_doctor.SuggestionReconcileApproval, Detail: detail,
		})
	}
	for _, approval := range approvals {
		path := "sqlite:refinement_approvals/" + approval.ID
		docPath, document, found, err := board.FindLivingDocument(rootDir, approval.TaskSlug)
		if err != nil {
			return nil, err
		}
		marker := ""
		if found {
			path = docPath
			if marker, err = pdddomain.ApprovalID(document); err != nil {
				return nil, fmt.Errorf("approval %s: %w", approval.ID, err)
			}
		}

		switch approval.State {
		case pdddomain.ApprovalPending:
			decided, reason, err := proposalDecided(ctx, lineages, approval)
			if err != nil {
				return nil, err
			}
			if !decided && marker == approval.ID {
				decided, reason = true, "the living document already records it"
			}
			if decided {
				add(path, fmt.Sprintf("approval %s for %s is pending but %s; retry the command to mark it applied", approval.ID, approval.Proposal, reason))
			}
		case pdddomain.ApprovalApplied:
			if strings.TrimSpace(approval.Proposal.LineageID) == "" {
				add(path, fmt.Sprintf("approval %s is applied without a lineage id; the task link cannot be trusted", approval.ID))
				continue
			}
			if approval.TaskRevision == 0 {
				continue
			}
			task, err := mirror.GetTaskBySlug(ctx, approval.TaskSlug)
			verdict := approval.Decision.Verdict()
			switch {
			case errors.Is(err, board.ErrTaskNotFound):
				add(path, fmt.Sprintf("approval %s applied task revision %d but task %q has no mirror row; run import-pdd", approval.ID, approval.TaskRevision, approval.TaskSlug))
			case err != nil:
				return nil, err
			case task.LineageID == "":
				add(path, fmt.Sprintf("approval %s applied task revision %d but task %q has no lineage_id in the mirror", approval.ID, approval.TaskRevision, approval.TaskSlug))
			case task.LineageID != approval.Proposal.LineageID:
				add(path, fmt.Sprintf("approval %s applied lineage %q but task %q mirror points at %q", approval.ID, approval.Proposal.LineageID, approval.TaskSlug, task.LineageID))
			case verdict != "" && task.ReviewVerdict != verdict:
				add(path, fmt.Sprintf("approval %s recorded verdict %q but task %q mirror has %q", approval.ID, verdict, approval.TaskSlug, task.ReviewVerdict))
			}
		}
	}
	return findings, nil
}

// proposalDecided reports whether the checkpoint already carries the decision
// of an approval, so a pending row is a crash leftover and not a decision that
// still has to run.
func proposalDecided(ctx context.Context, lineages *orchs.LineageStoreSQLite, approval pdddomain.Approval) (bool, string, error) {
	lineage, err := lineages.Load(ctx, approval.Proposal.LineageID)
	if err != nil || lineage == nil {
		return false, "", err
	}
	if approval.Proposal.Kind == pdddomain.ProposalKindPlan {
		revision := approval.Proposal.Revision
		switch {
		case len(lineage.PlanRevisions) > revision:
			return true, fmt.Sprintf("plan revision %d was superseded by %d", revision, len(lineage.PlanRevisions)), nil
		case revision >= 1 && revision <= len(lineage.PlanRevisions) && lineage.PlanRevisions[revision-1].Decision != "":
			return true, "the plan revision already has decision " + string(lineage.PlanRevisions[revision-1].Decision), nil
		}
		return false, "", nil
	}
	if current := lineage.EnsureReviewRevision(); current > approval.Proposal.Revision {
		return true, fmt.Sprintf("review revision %d was superseded by %d", approval.Proposal.Revision, current), nil
	}
	if lineage.State != sdomain.StateAwaitingReviewApproval {
		return true, "the lineage left awaiting_review_approval in state " + string(lineage.State), nil
	}
	return false, "", nil
}
