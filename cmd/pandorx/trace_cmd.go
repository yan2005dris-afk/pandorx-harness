package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/trace"
)

func traceCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trace",
		Short: "Record and inspect Phoenix-style agent execution spans",
	}
	cmd.AddCommand(traceSpanCommand(), traceShowCommand(), tracePruneCommand())
	return cmd
}

func traceSpanCommand() *cobra.Command {
	var (
		workspace    string
		traceID      string
		spanID       string
		parentSpanID string
		kind         string
		name         string
		status       string
		summary      string
		inputText    string
		outputText   string
		attrsJSON    string
		durationMS   int64
		asJSON       bool
	)
	cmd := &cobra.Command{
		Use:   "span",
		Short: "Record one execution span in agent_spans",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(traceID) == "" {
				traceID = os.Getenv(trace.EnvTraceID)
			}
			if strings.TrimSpace(parentSpanID) == "" {
				parentSpanID = os.Getenv(trace.EnvParentSpanID)
			}
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			recorded, err := orchsqlite.NewSpanStoreSQLite(db).RecordSpan(cmd.Context(), trace.AgentSpan{
				TraceID:        traceID,
				SpanID:         spanID,
				ParentSpanID:   parentSpanID,
				SpanKind:       trace.SpanKind(strings.ToUpper(strings.TrimSpace(kind))),
				Name:           name,
				Status:         trace.SpanStatus(strings.ToUpper(strings.TrimSpace(status))),
				Summary:        summary,
				InputText:      inputText,
				OutputText:     outputText,
				AttributesJSON: attrsJSON,
				DurationMS:     durationMS,
			})
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, recorded)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s [%s] %s (%s)\n", recorded.SpanID, recorded.SpanKind, recorded.Name, recorded.Status)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&traceID, "trace-id", "", "trace identifier (defaults to $PANDORX_TRACE_ID)")
	cmd.Flags().StringVar(&spanID, "span-id", "", "optional span identifier (auto-generated if empty)")
	cmd.Flags().StringVar(&parentSpanID, "parent-span-id", "", "parent span identifier (defaults to $PANDORX_PARENT_SPAN_ID)")
	cmd.Flags().StringVar(&kind, "kind", string(trace.SpanKindTool), "span kind: CHAIN, AGENT, LLM, or TOOL")
	cmd.Flags().StringVar(&name, "name", "", "span name (e.g. tool:bash, implementer:subtask-1)")
	cmd.Flags().StringVar(&status, "status", string(trace.SpanStatusOK), "span status: OK, ERROR, or UNSET")
	cmd.Flags().StringVar(&summary, "summary", "", "short human-readable summary")
	cmd.Flags().StringVar(&inputText, "input", "", "optional input payload (sanitized and truncated)")
	cmd.Flags().StringVar(&outputText, "output", "", "optional output payload (sanitized and truncated)")
	cmd.Flags().StringVar(&attrsJSON, "attributes", "{}", "optional JSON object of span attributes")
	cmd.Flags().Int64Var(&durationMS, "duration-ms", 0, "duration in milliseconds")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit recorded span as JSON")
	return cmd
}

func traceShowCommand() *cobra.Command {
	var (
		workspace string
		asJSON    bool
	)
	cmd := &cobra.Command{
		Use:   "show <trace_id>",
		Short: "Display the execution span tree for a trace",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			spans, err := orchsqlite.NewSpanStoreSQLite(db).ListSpansByTrace(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, map[string]any{"trace_id": args[0], "count": len(spans), "spans": spans})
			}
			if len(spans) == 0 {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "No spans found for trace %s\n", args[0])
				return err
			}
			for _, sp := range spans {
				indent := ""
				if sp.ParentSpanID != "" {
					indent = "  └─ "
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s[%s] %s (%s, %dms) %s\n", indent, sp.SpanKind, sp.Name, sp.Status, sp.DurationMS, sp.Summary)
				if err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit trace spans as JSON")
	return cmd
}

func tracePruneCommand() *cobra.Command {
	var workspace, before string
	var apply bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete recorded spans older than an explicit cutoff",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cutoff, err := time.Parse(time.RFC3339, strings.TrimSpace(before))
			if err != nil {
				return fmt.Errorf("trace prune: --before must be an RFC3339 time: %w", err)
			}
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()
			report, err := orchsqlite.NewSpanStoreSQLite(db).PruneSpans(cmd.Context(), cutoff, apply)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "before=%s applied=%t spans=%d\n",
				report.Before.Format(time.RFC3339), report.Applied, report.Spans)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&before, "before", "", "cutoff; only spans started before this RFC3339 time are pruned (required)")
	cmd.Flags().BoolVar(&apply, "apply", false, "delete the matching spans (default is a dry run)")
	_ = cmd.MarkFlagRequired("before")
	return cmd
}
