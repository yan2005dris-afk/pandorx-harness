package main

import (
	"context"
	"errors"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type prReviewDispatcher func(context.Context, string, string, string) (string, error)

type prPublishedResult struct {
	GroupID                string `json:"group_id"`
	Repository             string `json:"repository"`
	PRNumber               int    `json:"pr_number"`
	PRSHA                  string `json:"pr_sha"`
	PRURL                  string `json:"pr_url"`
	EventCreated           bool   `json:"event_created"`
	OwnerGroupID           string `json:"owner_group_id,omitempty"`
	AutoReviewAuthorized   bool   `json:"auto_review_authorized"`
	ManualApprovalRequired bool   `json:"manual_approval_required"`
	ReviewJobID            string `json:"review_job_id,omitempty"`
	Notice                 string `json:"notice,omitempty"`
}

func handlePRPublished(ctx context.Context, groups delegate_jobs.GroupRepository, event project.PRPublishedEvent, dispatch prReviewDispatcher) (prPublishedResult, error) {
	group, err := groups.Group(ctx, event.GroupID)
	if err != nil {
		if errors.Is(err, delegate_jobs.ErrGroupNotFound) {
			return prPublishedResult{}, fmt.Errorf("job pr-published: group %q not found", event.GroupID)
		}
		return prPublishedResult{}, fmt.Errorf("job pr-published: read group: %w", err)
	}
	created, err := groups.RecordPRPublished(ctx, event)
	if err != nil {
		return prPublishedResult{}, fmt.Errorf("job pr-published: record event: %w", err)
	}
	result := prPublishedResult{
		GroupID: group.ID, Repository: strings.ToLower(strings.TrimSpace(event.Repository)),
		PRNumber: event.Number, PRSHA: strings.ToLower(strings.TrimSpace(event.SHA)),
		PRURL: strings.ToLower(strings.TrimSpace(event.URL)), EventCreated: created,
		AutoReviewAuthorized:   group.AuthorizePRReview,
		ManualApprovalRequired: !group.AuthorizePRReview,
	}
	if result.PRURL == "" {
		result.PRURL = fmt.Sprintf("https://github.com/%s/pull/%d", result.Repository, result.PRNumber)
	}
	if !created {
		// One review per repo/PR/SHA: a replay from the owning group retries the
		// same idempotent dispatch; another group must not enqueue a second one.
		owner, err := groups.PRPublishedOwner(ctx, event.Repository, event.Number, event.SHA)
		if err != nil {
			return prPublishedResult{}, fmt.Errorf("job pr-published: %w", err)
		}
		if owner != group.ID {
			result.OwnerGroupID = owner
			result.Notice = fmt.Sprintf("this PR commit was already recorded by group %q; its review belongs to that group", owner)
			return result, nil
		}
	}
	if !group.AuthorizePRReview {
		result.Notice = "automatic PR review is not authorized; manual approval remains required"
		return result, nil
	}
	if dispatch == nil {
		return prPublishedResult{}, fmt.Errorf("job pr-published: authorized review dispatcher is required")
	}
	jobID, err := dispatch(ctx, group.ID, prReviewIdempotencyKey(event), prReviewTask(event))
	if err != nil {
		return prPublishedResult{}, fmt.Errorf("job pr-published: enqueue review: %w", err)
	}
	result.ReviewJobID = jobID
	return result, nil
}

func prReviewIdempotencyKey(event project.PRPublishedEvent) string {
	return "pr-review:" + strings.ToLower(strings.TrimSpace(event.Repository)) + ":" +
		strconv.Itoa(event.Number) + ":" + strings.ToLower(strings.TrimSpace(event.SHA))
}

func prReviewTask(event project.PRPublishedEvent) string {
	repository := strings.ToLower(strings.TrimSpace(event.Repository))
	sha := strings.ToLower(strings.TrimSpace(event.SHA))
	url := strings.ToLower(strings.TrimSpace(event.URL))
	if url == "" {
		url = fmt.Sprintf("https://github.com/%s/pull/%d", repository, event.Number)
	}
	return fmt.Sprintf("Review GitHub pull request %s#%d at commit %s (%s). First confirm with `gh pr view %d --repo %s --json headRefOid --jq .headRefOid` that the pull request head still matches this exact SHA; if it has advanced, report the event as stale and do not post. Inspect the diff with `gh pr diff %d --repo %s`, perform a code review only (do not edit files), then publish the verdict and findings using `gh api -X POST repos/%s/pulls/%d/reviews` with `commit_id=%s` and the selected event (`APPROVE`, `REQUEST_CHANGES`, or `COMMENT`). If authentication or exact-SHA review is unavailable, report that clearly instead of claiming a review was posted.",
		repository, event.Number, sha, url, event.Number, repository, event.Number, repository,
		repository, event.Number, sha)
}

func newJobPRPublishedCmd() *cobra.Command {
	var workspaceFlag, groupID, repository, sha, prURL string
	var number int
	cmd := &cobra.Command{
		Use:   "pr-published",
		Short: "Record a published PR and enqueue an authorized review",
		Long:  "Persist a PR publication event. A reviewer job is enqueued only when the group was explicitly authorized for automatic PR review.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job pr-published"); err != nil {
				return err
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(workspace)
			db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			result, err := handlePRPublished(ctx, repo, project.PRPublishedEvent{
				GroupID: groupID, Repository: repository, Number: number, SHA: sha, URL: prURL,
			}, func(ctx context.Context, reviewGroupID, idempotencyKey, task string) (string, error) {
				return enqueuePRReview(cmd, ctx, workspace, reviewGroupID, idempotencyKey, task)
			})
			if err != nil {
				return err
			}
			return writeJSON(cmd, result)
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&groupID, "group", "", "delegation group that authorized or owns the PR event")
	cmd.Flags().StringVar(&repository, "repo", "", "GitHub repository in owner/name form")
	cmd.Flags().IntVar(&number, "number", 0, "pull request number")
	cmd.Flags().StringVar(&sha, "sha", "", "head commit SHA of the published pull request")
	cmd.Flags().StringVar(&prURL, "url", "", "pull request URL (optional; derived from --repo and --number when omitted)")
	_ = cmd.MarkFlagRequired("group")
	_ = cmd.MarkFlagRequired("repo")
	_ = cmd.MarkFlagRequired("number")
	_ = cmd.MarkFlagRequired("sha")
	return cmd
}

func enqueuePRReview(cmd *cobra.Command, ctx context.Context, workspace, groupID, idempotencyKey, task string) (string, error) {
	cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx job pr-published")
	if err != nil {
		return "", err
	}
	defer closeSink()
	noApprovalPause := false
	result, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{
		Role:                  "reviewer",
		Task:                  task,
		GroupID:               groupID,
		Background:            true,
		IdempotencyKey:        idempotencyKey,
		RequireReviewApproval: &noApprovalPause,
	})
	if err != nil {
		return "", err
	}
	return result.JobID, nil
}
