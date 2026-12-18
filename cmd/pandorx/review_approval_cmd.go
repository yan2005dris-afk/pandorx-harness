package main

import (
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"strings"

	"github.com/spf13/cobra"
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	pddcli "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/cli"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func newReviewCmdWithApproval() *cobra.Command {
	reviewCmd := pddcli.NewReviewCmd()
	reviewCmd.AddCommand(newReviewApproveCmd())
	reviewCmd.AddCommand(newReviewRejectCmd())
	reviewCmd.AddCommand(newReviewChangesCmd())
	return reviewCmd
}

func newReviewApproveCmd() *cobra.Command {
	var events bool
	var approvalKey string
	cmd := &cobra.Command{
		Use:   "approve <lineage_id>",
		Short: "Approve implementer work at review checkpoint and trigger reviewer lenses",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lineageID := strings.TrimSpace(args[0])
			return resumeDelegatedReviewDecision(cmd, lineageID, "approve", "", approvalKey, events)
		},
	}
	cmd.Flags().BoolVar(&events, "events", false, "stream progress events as steps are sealed")
	cmd.Flags().StringVar(&approvalKey, "approval-key", "", "idempotency key of the decision (default: derived from the proposal and decision)")
	return cmd
}

func newReviewRejectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reject <lineage_id>",
		Short: "Reject implementer work and seal lineage as invalidated",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lineageID := strings.TrimSpace(args[0])
			return resumeDelegatedReviewDecision(cmd, lineageID, "reject", "", "", false)
		},
	}
	return cmd
}

func newReviewChangesCmd() *cobra.Command {
	var feedback string
	cmd := &cobra.Command{
		Use:   "request-changes <lineage_id>",
		Short: "Request changes on implementer work with feedback before reviewer lenses run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lineageID := strings.TrimSpace(args[0])
			if strings.TrimSpace(feedback) == "" {
				return fmt.Errorf("--feedback is required when requesting changes")
			}
			return resumeDelegatedReviewDecision(cmd, lineageID, "request_changes", feedback, "", false)
		},
	}
	cmd.Flags().StringVar(&feedback, "feedback", "", "feedback for the implementer")
	return cmd
}

func resumeDelegatedReviewDecision(cmd *cobra.Command, lineageID, decision, feedback, approvalKey string, events bool) error {
	if err := requireParentOrchestrator("review"); err != nil {
		return err
	}
	ctx := cmd.Context()
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("the workspace: %w", err)
	}

	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))
	providers := orchcli.BuildAvailableProviders(service)

	cfg, sink, closeSink, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath:       delegateDBPath(workspace),
		WorkspaceDir: workspace,
		Providers:    providers,
		WarnPrefix:   "pandorx review",
	})
	if err != nil {
		return err
	}
	defer closeSink()

	lineage, err := sink.Load(ctx, lineageID)
	if err != nil {
		return fmt.Errorf("load lineage: %w", err)
	}
	if lineage == nil {
		return fmt.Errorf("lineage %q not found", lineageID)
	}
	if lineage.State != sdomain.StateAwaitingReviewApproval {
		return fmt.Errorf("lineage %q is in state %q; want %q", lineageID, lineage.State, sdomain.StateAwaitingReviewApproval)
	}

	if events {
		cfg.Events = orchcli.NewEventWriter(cmd.OutOrStdout())
	}

	role := "implementer"
	if delegatedRole, ok := strings.CutPrefix(lineage.FlowName, "delegate:"); ok && delegatedRole != "" {
		role = delegatedRole
	}
	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{
		Role:           role,
		Task:           lineage.Task,
		TargetID:       lineageID,
		ReviewDecision: decision,
		ReviewFeedback: feedback,
		ApprovalKey:    approvalKey,
	})
	if err != nil {
		return err
	}
	return writeJSON(cmd, out)
}
