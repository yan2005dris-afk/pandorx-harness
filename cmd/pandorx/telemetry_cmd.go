package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/telemetry"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type telemetryOptions struct {
	lineageID string
	dbPath    string
	workspace string
	format    string
	jsonOut   bool
}

func newTelemetryCmd() *cobra.Command {
	opts := telemetryOptions{}

	cmd := &cobra.Command{
		Use:   "telemetry [lineage-id]",
		Short: "Report token consumption and cost metrics from step records",
		Long: `telemetry queries step_records from the workspace SQLite database to aggregate
token consumption (tokens in, tokens out, total tokens) and cost (USD) broken down
by provider, role/step kind, and review lens.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.lineageID = args[0]
			}

			dbFile := opts.dbPath
			if dbFile == "" {
				dir := opts.workspace
				if dir == "" {
					wd, err := os.Getwd()
					if err != nil {
						return fmt.Errorf("telemetry: resolve working directory: %w", err)
					}
					dir = wd
				}
				var err error
				dbFile, err = storage.ProjectDBPath(dir)
				if err != nil {
					return fmt.Errorf("telemetry: resolve project database for %s: %w", dir, err)
				}
			}

			if _, err := os.Stat(dbFile); err != nil {
				return fmt.Errorf("telemetry: database not found at %s", dbFile)
			}

			db, err := platsqlite.Open(dbFile)
			if err != nil {
				return fmt.Errorf("telemetry: open database: %w", err)
			}
			defer db.Close()

			format := strings.ToLower(strings.TrimSpace(opts.format))
			if format == "otlp" {
				if strings.TrimSpace(opts.lineageID) == "" {
					return fmt.Errorf("telemetry: --format=otlp requires a lineage-id argument")
				}
				lin, err := orchsqlite.NewLineageStoreSQLite(db).Load(context.Background(), opts.lineageID)
				if err != nil {
					return fmt.Errorf("telemetry: load lineage %q: %w", opts.lineageID, err)
				}
				if lin == nil {
					return fmt.Errorf("telemetry: lineage %q not found", opts.lineageID)
				}
				raw, err := telemetry.ExportLineageOTLPJSON(lin)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(raw))
				return nil
			}
			if format != "" && format != "plain" && format != "json" {
				return fmt.Errorf("telemetry: unsupported format %q (valid: plain, json, otlp)", opts.format)
			}

			svc := telemetry.NewService(db)
			report, err := svc.QueryReport(context.Background(), opts.lineageID)
			if err != nil {
				return err
			}

			if opts.jsonOut || format == "json" {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(report)
			}

			fmt.Fprint(cmd.OutOrStdout(), telemetry.FormatPlainText(report))
			return nil
		},
	}

	cmd.Flags().StringVar(&opts.workspace, "workspace", "", "workspace directory (default: the working directory)")
	cmd.Flags().StringVar(&opts.dbPath, "db", "", "path to workspace database (defaults to project pandorx.db)")
	cmd.Flags().StringVar(&opts.format, "format", "", "output format (plain, json, or otlp)")
	cmd.Flags().BoolVar(&opts.jsonOut, "json", false, "output report as JSON")
	return cmd
}
