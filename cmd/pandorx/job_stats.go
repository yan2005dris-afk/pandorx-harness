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
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newJobStatsCmd() *cobra.Command {
	var workspace string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "stats <job_id>",
		Short: "Project per-Job and per-attempt metrics from durable history",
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
			stats, err := delegate_jobs.NewService(projectsqlite.NewDelegateJobRepositorySQLite(db.DB)).ReadJobStats(ctx, jobID)
			if err != nil {
				if errors.Is(err, delegate_jobs.ErrNotFound) {
					return fmt.Errorf("job %q not found", jobID)
				}
				return err
			}
			if jsonOutput {
				return writeJSON(cmd, stats)
			}
			return renderJobStatsText(cmd.OutOrStdout(), stats)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	return cmd
}

func renderJobStatsText(out io.Writer, stats delegate_jobs.JobStats) error {
	finished := "open"
	if stats.FinishedAt != nil {
		finished = stats.FinishedAt.Format(time.RFC3339)
	}
	lines := []string{
		fmt.Sprintf("job=%s role=%s state=%s created=%s finished=%s as_of=%s",
			stats.JobID, stats.Role, stats.State,
			stats.CreatedAt.Format(time.RFC3339), finished, stats.AsOf.Format(time.RFC3339)),
		fmt.Sprintf("attempts=%s retries=%s queue_wait=%s execution=%s total=%s human_wait=%s children=%s corrections=%s",
			stats.AttemptCount, stats.RetryCount, formatDuration(stats.QueueWait), formatDuration(stats.Execution),
			formatDuration(stats.TotalDuration), formatDuration(stats.HumanWait), stats.ChildJobs, stats.Corrections),
		fmt.Sprintf("provider_errors=%s lease_recovery=%s heartbeat_failures=%s",
			stats.ProviderErrors, stats.LeaseRecovery, stats.HeartbeatFailures),
		"usage: " + formatUsage(stats.Usage),
		"execution: " + stats.ExecutionBudget.Text(),
	}
	causes := make([]string, 0, len(stats.CauseCounts))
	for _, cause := range stats.CauseCounts {
		causes = append(causes, fmt.Sprintf("%s=%d", cause.Cause, cause.Count))
	}
	lines = append(lines, "causes: "+strings.Join(causes, " "))
	for _, attempt := range stats.Attempts {
		line := fmt.Sprintf("attempt %d id=%s generation=%d worker=%s provider=%s model=%s state=%s error=%s queue_wait=%s execution=%s",
			attempt.Number, attempt.AttemptID, attempt.LeaseGeneration, attempt.Worker, attempt.Provider, attempt.Model,
			attempt.State, orUnknown(attempt.ErrorCode), formatDuration(attempt.QueueWait), formatDuration(attempt.Execution))
		if retry := attempt.Retry; retry != nil {
			line += fmt.Sprintf(" retry_delay=%s retry_after=%s jitter=%s capped=%s source=%s",
				formatDuration(retry.Delay), formatDuration(retry.RetryAfter), formatDuration(retry.Jitter), retry.Capped, orUnknown(retry.Source))
		}
		line += " " + formatUsage(attempt.Usage)
		if attempt.UsageAmbiguous {
			line += " usage_ambiguous=true"
		}
		lines = append(lines, line)
	}
	_, err := io.WriteString(out, strings.Join(lines, "\n")+"\n")
	return err
}

// formatDuration renders a millisecond metric as a duration, keeping unknown.
func formatDuration(metric delegate_jobs.IntMetric) string {
	if !metric.Known {
		return delegate_jobs.UnknownText
	}
	return (time.Duration(metric.Value) * time.Millisecond).String()
}

// formatUsage renders measured token and cost usage. Unknown values print as
// "unknown" and are never shown as zero; the measured counts say how many
// steps contributed to each sum.
func formatUsage(usage delegate_jobs.Usage) string {
	return fmt.Sprintf("tokens_in=%s tokens_out=%s total_tokens=%s cost_usd=%s steps=%d measured(in/out/cost)=%d/%d/%d",
		usage.TokensIn, usage.TokensOut, usage.TotalTokens, usage.CostUSD, usage.Count,
		usage.TokensInMeasured, usage.TokensOutMeasured, usage.CostMeasured)
}

// orUnknown renders an empty recorded dimension honestly.
func orUnknown(value string) string {
	if value == "" {
		return delegate_jobs.UnknownText
	}
	return value
}
