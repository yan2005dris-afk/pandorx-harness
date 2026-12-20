package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	orchs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// sessionReconcileEntry is one provider handle (or dangling conversation) in
// the reconcile report. The handle is always redacted (ADR 0013).
type sessionReconcileEntry struct {
	OwnerKind   string `json:"owner_kind"`
	OwnerID     string `json:"owner_id"`
	OwnerExists bool   `json:"owner_exists"`
	OwnerState  string `json:"owner_state,omitempty"`
	Provider    string `json:"provider,omitempty"`
	Model       string `json:"model,omitempty"`
	Handle      string `json:"handle,omitempty"`
	Messages    int    `json:"messages,omitempty"`
	JobID       string `json:"job_id,omitempty"`
	JobState    string `json:"job_state,omitempty"`
	Reason      string `json:"reason"`
	Closed      bool   `json:"closed"`

	// handleID is the opaque id the entry was built from: it matches a closed
	// id without ever printing it.
	handleID string
}

// sessionReconcileReport is the whole result of one reconcile run.
type sessionReconcileReport struct {
	Applied  bool                    `json:"applied"`
	Sessions []sessionReconcileEntry `json:"sessions"`
	Closed   int                     `json:"closed"`
}

func newSessionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "Inspect and reconcile provider sessions",
		Long:  "Inspect and reconcile the provider sessions kept by chat conversations and lineages (ADR 0048).",
	}
	cmd.AddCommand(newSessionReconcileCmd())
	return cmd
}

func newSessionReconcileCmd() *cobra.Command {
	var workspace string
	var jsonOutput, apply bool
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Report (or close) provider sessions whose owner is terminal or absent",
		Long: `Report every active provider handle that can never resume: a chat conversation
with no persisted message or whose row is gone, and a lineage that is terminal or
whose Job is terminal or absent. It is a dry run by default; --apply records a
tombstone on the owner (ADR 0048 D5) so the handle is never reused.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(dir)

			var db *platsqlite.DB
			var lineages *orchs.LineageStoreSQLite
			var closeDB func() error
			if apply {
				sink, err := orchs.Open(dbPath)
				if err != nil {
					return fmt.Errorf("open project database: %w", err)
				}
				db, lineages, closeDB = sink.DB(), sink.Lineages(), sink.Close
			} else {
				if _, err := os.Stat(dbPath); os.IsNotExist(err) {
					return printSessionReconcile(cmd, sessionReconcileReport{Sessions: []sessionReconcileEntry{}}, jsonOutput)
				}
				db, err = platsqlite.OpenReadOnly(dbPath)
				if err != nil {
					return fmt.Errorf("open project database read-only: %w", err)
				}
				lineages = orchs.NewLineageStoreSQLite(db)
				closeDB = db.Close
			}
			defer func() { _ = closeDB() }()

			report, err := reconcileProviderSessions(ctx, db, lineages, apply, time.Now().UTC())
			if err != nil {
				return err
			}
			return printSessionReconcile(cmd, report, jsonOutput)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	cmd.Flags().BoolVar(&apply, "apply", false, "close the reported sessions (default is a dry run)")
	return cmd
}

// reconcileProviderSessions decides with the shared rule and, when apply is
// set, closes every orphan through WU3: the chat handle on its conversation
// and the lineage handle with a tombstone in its ledger.
func reconcileProviderSessions(ctx context.Context, db *platsqlite.DB, lineages *orchs.LineageStoreSQLite, apply bool, now time.Time) (sessionReconcileReport, error) {
	report := sessionReconcileReport{Applied: apply, Sessions: []sessionReconcileEntry{}}

	chatTables, err := workspaceHasTables(ctx, db, "chat_sessions", "chat_messages")
	if err != nil {
		return report, err
	}
	if chatTables {
		repo := chatsqlite.NewChatRepositorySQLite(db)
		owners, err := repo.ListProviderSessionOwners(ctx)
		if err != nil {
			return report, err
		}
		for _, owner := range owners {
			candidate := orchestration.SessionReconcileCandidate{
				Owner:       orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: owner.SessionID},
				Session:     owner.Session,
				OwnerExists: owner.OwnerExists,
				Messages:    owner.Messages,
			}
			reason, orphan := candidate.OrphanReason()
			if !orphan {
				continue
			}
			entry := newSessionReconcileEntry(candidate, reason)
			if apply && owner.OwnerExists && owner.Session != nil {
				if err := repo.CloseProviderSession(ctx, owner.SessionID, orchestration.SessionCloseOrphaned); err != nil {
					return report, err
				}
				entry.Closed = true
				report.Closed++
			}
			report.Sessions = append(report.Sessions, entry)
		}
	}

	lineageTables, err := workspaceHasTables(ctx, db, "lineages")
	if err != nil {
		return report, err
	}
	if !lineageTables {
		return report, nil
	}
	owners, err := lineages.ListProviderSessionOwners(ctx)
	if err != nil {
		return report, err
	}
	// Owners arrive grouped by lineage: decide per lineage so one save closes
	// all its handles.
	for start := 0; start < len(owners); {
		end := start
		for end < len(owners) && owners[end].LineageID == owners[start].LineageID {
			end++
		}
		group := owners[start:end]
		start = end

		var ids []string
		for _, owner := range group {
			candidate := orchestration.SessionReconcileCandidate{
				Owner:       orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: owner.LineageID},
				Session:     &owner.Session,
				OwnerExists: true,
				OwnerState:  string(owner.State),
				JobID:       owner.JobID,
				JobState:    owner.JobState,
				JobTerminal: owner.JobTerminal,
			}
			reason, orphan := candidate.OrphanReason()
			if !orphan {
				continue
			}
			ids = append(ids, owner.Session.ID)
			report.Sessions = append(report.Sessions, newSessionReconcileEntry(candidate, reason))
		}
		if !apply || len(ids) == 0 {
			continue
		}
		closed, err := lineages.CloseProviderSessions(ctx, group[0].LineageID, ids, orchestration.SessionCloseOrphaned, now)
		if err != nil {
			return report, err
		}
		report.Closed += len(closed)
		for i := range report.Sessions {
			for _, id := range closed {
				if report.Sessions[i].handleID == id {
					report.Sessions[i].Closed = true
				}
			}
		}
	}
	return report, nil
}

// newSessionReconcileEntry projects a decided candidate into the report. The
// handle is shortened: the report names what it is, never the whole opaque id.
func newSessionReconcileEntry(c orchestration.SessionReconcileCandidate, reason orchestration.SessionReconcileReason) sessionReconcileEntry {
	entry := sessionReconcileEntry{
		OwnerKind: string(c.Owner.Kind), OwnerID: c.Owner.ID, OwnerExists: c.OwnerExists,
		OwnerState: c.OwnerState, Messages: c.Messages, JobID: c.JobID, JobState: c.JobState,
		Reason: string(reason),
	}
	if c.Session != nil {
		entry.Provider, entry.Model = c.Session.Provider, c.Session.Model
		entry.Handle = orchestration.RedactProviderSessionID(c.Session.ID)
		entry.handleID = c.Session.ID
	}
	return entry
}

// workspaceHasTables reports whether the database carries every named table:
// an older workspace without chat or lineages is skipped, not failed.
func workspaceHasTables(ctx context.Context, db *platsqlite.DB, tables ...string) (bool, error) {
	for _, table := range tables {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?;`, table).Scan(&count); err != nil {
			return false, err
		}
		if count == 0 {
			return false, nil
		}
	}
	return true, nil
}

// printSessionReconcile writes the report as JSON or as one line per session
// plus a summary. A dangling conversation has no handle: it is reported but
// never closed.
func printSessionReconcile(cmd *cobra.Command, report sessionReconcileReport, jsonOutput bool) error {
	if jsonOutput {
		return writeJSON(cmd, report)
	}
	out := cmd.OutOrStdout()
	for _, e := range report.Sessions {
		handle, state, job := "-", "-", "-"
		if e.Handle != "" {
			handle = e.Handle
		}
		if e.OwnerState != "" {
			state = e.OwnerState
		}
		if e.JobID != "" {
			job = e.JobID + ":" + e.JobState
		}
		if _, err := fmt.Fprintf(out, "owner=%s/%s exists=%t state=%s provider=%s model=%s handle=%s messages=%d job=%s reason=%s closed=%t\n",
			e.OwnerKind, e.OwnerID, e.OwnerExists, state, e.Provider, e.Model, handle, e.Messages, job, e.Reason, e.Closed); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "applied=%t sessions=%d closed=%d\n", report.Applied, len(report.Sessions), report.Closed)
	return err
}
