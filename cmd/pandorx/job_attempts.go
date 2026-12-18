package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// jobAttemptView is the stable CLI projection of one durable attempt.
// Durations are IntMetric so a missing timestamp is unknown, never zero.
type jobAttemptView struct {
	AttemptID       string                  `json:"attempt_id"`
	Number          int64                   `json:"number"`
	LeaseGeneration int64                   `json:"lease_generation"`
	Worker          string                  `json:"worker"`
	Provider        string                  `json:"provider"`
	Model           string                  `json:"model"`
	State           string                  `json:"state"`
	ResultCode      string                  `json:"result_code,omitempty"`
	ErrorCode       string                  `json:"error_code,omitempty"`
	ClaimedAt       time.Time               `json:"claimed_at"`
	StartedAt       *time.Time              `json:"started_at,omitempty"`
	FinishedAt      *time.Time              `json:"finished_at,omitempty"`
	WaitToStart     delegate_jobs.IntMetric `json:"wait_to_start_ms"`
	Execution       delegate_jobs.IntMetric `json:"execution_ms"`
	Total           delegate_jobs.IntMetric `json:"total_ms"`
	LineageID       string                  `json:"lineage_id,omitempty"`
	StepID          string                  `json:"step_id,omitempty"`
	Usage           delegate_jobs.Usage     `json:"usage"`
	UsageAmbiguous  bool                    `json:"usage_ambiguous,omitempty"`
}

func newJobAttemptsCmd() *cobra.Command {
	var workspace string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "attempts <job_id>",
		Short: "List a job's durable attempt history",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			db, err := platsqlite.OpenReadOnly(workerDBPath(dir))
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			jobID := strings.TrimSpace(args[0])
			service := delegate_jobs.NewService(projectsqlite.NewDelegateJobRepositorySQLite(db.DB))
			attempts, err := service.ListAttempts(ctx, jobID)
			if err != nil {
				if errors.Is(err, delegate_jobs.ErrNotFound) {
					return fmt.Errorf("job %q not found", jobID)
				}
				return err
			}
			stats, err := service.ReadJobStats(ctx, jobID)
			if err != nil {
				return err
			}
			views := projectJobAttempts(attempts, stats.Attempts)
			if jsonOutput {
				return writeJSON(cmd, views)
			}
			return renderJobAttemptsText(cmd.OutOrStdout(), jobID, views)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	return cmd
}

// projectJobAttempts converts durable attempts into the CLI view. Provider,
// model, worker and codes that were not recorded are "unknown"; a duration
// without both timestamps is unknown, never zero. Measured usage comes from
// the Job stats projection keyed by the durable attempt id.
func projectJobAttempts(attempts []project.DelegateAttempt, stats []delegate_jobs.AttemptStats) []jobAttemptView {
	byID := make(map[string]delegate_jobs.AttemptStats, len(stats))
	for _, entry := range stats {
		byID[entry.AttemptID] = entry
	}
	views := make([]jobAttemptView, 0, len(attempts))
	for _, attempt := range attempts {
		view := jobAttemptView{
			AttemptID: attempt.ID, Number: attempt.Number, LeaseGeneration: attempt.LeaseGeneration,
			Worker: orUnknown(attempt.ClaimedBy), Provider: orUnknown(attempt.Provider), Model: orUnknown(attempt.Model),
			State: string(attempt.State), ResultCode: attempt.ResultCode, ErrorCode: attempt.ErrorCode,
			ClaimedAt: attempt.ClaimedAt, StartedAt: attempt.StartedAt, FinishedAt: attempt.FinishedAt,
			WaitToStart: spanMetric(&attempt.ClaimedAt, attempt.StartedAt),
			Execution:   spanMetric(attempt.StartedAt, attempt.FinishedAt),
			Total:       spanMetric(&attempt.ClaimedAt, attempt.FinishedAt),
			LineageID:   attempt.LineageID, StepID: attempt.StepID,
		}
		if entry, ok := byID[attempt.ID]; ok {
			view.Usage, view.UsageAmbiguous = entry.Usage, entry.UsageAmbiguous
		}
		views = append(views, view)
	}
	return views
}

// spanMetric measures the interval only when both endpoints exist.
func spanMetric(from, to *time.Time) delegate_jobs.IntMetric {
	if from == nil || to == nil || from.IsZero() || to.IsZero() || to.Before(*from) {
		return delegate_jobs.IntMetric{}
	}
	return delegate_jobs.KnownInt(to.Sub(*from).Milliseconds())
}

func renderJobAttemptsText(out io.Writer, jobID string, views []jobAttemptView) error {
	lines := []string{fmt.Sprintf("job=%s attempts=%d", jobID, len(views))}
	for _, view := range views {
		line := fmt.Sprintf("attempt %d id=%s generation=%d worker=%s provider=%s model=%s state=%s result=%s error=%s claimed=%s started=%s finished=%s wait_to_start=%s execution=%s total=%s lineage=%s step=%s",
			view.Number, view.AttemptID, view.LeaseGeneration, view.Worker, view.Provider, view.Model,
			view.State, orUnknown(view.ResultCode), orUnknown(view.ErrorCode),
			view.ClaimedAt.Format(time.RFC3339), formatTime(view.StartedAt), formatTime(view.FinishedAt),
			formatDuration(view.WaitToStart), formatDuration(view.Execution), formatDuration(view.Total),
			orUnknown(view.LineageID), orUnknown(view.StepID))
		line += " " + formatUsage(view.Usage)
		if view.UsageAmbiguous {
			line += " usage_ambiguous=true"
		}
		lines = append(lines, line)
	}
	_, err := io.WriteString(out, strings.Join(lines, "\n")+"\n")
	return err
}

func formatTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return delegate_jobs.UnknownText
	}
	return value.Format(time.RFC3339)
}
