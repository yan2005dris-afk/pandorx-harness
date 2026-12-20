package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func newJobEventsCmd() *cobra.Command {
	var workspace string
	var after int64
	var limit int
	var jsonOutput bool
	cmd := &cobra.Command{
		Use: "events <job_id>", Short: "List durable lifecycle events for a job", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			events, err := listDurableJobEvents(cmd.Context(), dir, args[0], after, limit)
			if err != nil {
				return err
			}
			if jsonOutput {
				return writeJSON(cmd, events)
			}
			for _, event := range events {
				line := fmt.Sprintf("%d %s %s -> %s actor=%s cause=%s generation=%d", event.Cursor, event.JobID, event.FromState, event.State, event.Actor, event.CauseCode, event.LeaseGeneration)
				if event.Detail != "" {
					line += " detail=" + event.Detail
				}
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), line); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().Int64Var(&after, "after", 0, "return events with cursor greater than this value")
	cmd.Flags().IntVar(&limit, "limit", 1000, "maximum number of events (1-10000)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	return cmd
}

func listDurableJobEvents(ctx context.Context, workspace, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
	return listDurableJobEventsFromDB(ctx, workerDBPath(workspace), jobID, after, limit)
}

func listDurableJobEventsFromDB(ctx context.Context, dbPath, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
	return ipc.ListDurableJobEventsFromDB(ctx, dbPath, jobID, after, limit)
}
