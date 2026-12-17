package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/native_fallback"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newNativeFallbackCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "native-fallback",
		Short: "Reserve and record a host-native implementation fallback",
	}
	for _, action := range []string{"begin", "finish"} {
		cmd.AddCommand(&cobra.Command{
			Use:   action,
			Short: "Read a native fallback request from standard input",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if action == "begin" {
					if err := requireParentOrchestrator("native-fallback begin"); err != nil {
						return err
					}
				}
				return runNativeFallback(cmd, action)
			},
		})
	}
	cmd.AddCommand(newNativeFallbackStatusCmd(), newNativeFallbackReconcileCmd())
	return cmd
}

func newNativeFallbackStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "List active native fallback reservations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, closeDB, err := nativeFallbackStore()
			if err != nil {
				return err
			}
			defer closeDB()
			active, err := (native_fallback.Service{Store: store}).Active(cmd.Context())
			if err != nil {
				return err
			}
			return writeJSON(cmd, map[string]any{"active": active})
		},
	}
}

func newNativeFallbackReconcileCmd() *cobra.Command {
	var id, state, evidence string
	cmd := &cobra.Command{
		Use:   "reconcile",
		Short: "Record an administrative outcome for a stale native fallback reservation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, closeDB, err := nativeFallbackStore()
			if err != nil {
				return err
			}
			defer closeDB()
			record, err := (native_fallback.Service{Store: store}).Reconcile(cmd.Context(), id, state, evidence, os.Getenv("USER"))
			if err != nil {
				return err
			}
			return writeJSON(cmd, record)
		},
	}
	cmd.Flags().StringVar(&id, "id", "", "reservation id (required)")
	cmd.Flags().StringVar(&state, "state", "", "reconciled outcome; only indeterminate is accepted (required)")
	cmd.Flags().StringVar(&evidence, "evidence", "", "why the reservation is stale (required)")
	return cmd
}

func nativeFallbackStore() (orchsqlite.NativeFallbackSQLite, func(), error) {
	workspace, err := os.Getwd()
	if err != nil {
		return orchsqlite.NativeFallbackSQLite{}, func() {}, err
	}
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		return orchsqlite.NativeFallbackSQLite{}, func() {}, err
	}
	return orchsqlite.NativeFallbackSQLite{DB: db.DB}, func() { _ = db.Close() }, nil
}

func runNativeFallback(cmd *cobra.Command, action string) error {
	workspace, err := os.Getwd()
	if err != nil {
		return err
	}
	var in struct {
		orchestration.NativeFallbackRequest
		ID       string   `json:"id"`
		State    string   `json:"state"`
		AgentID  string   `json:"agent_id"`
		Evidence []string `json:"evidence"`
	}
	decoder := json.NewDecoder(io.LimitReader(cmd.InOrStdin(), 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return fmt.Errorf("decode native fallback request: %w", err)
	}
	session := strings.TrimSpace(os.Getenv("CODEX_THREAD_ID"))
	// A native overflow reservation is closed by any host with the session
	// that the delegation returned to it, not only by Codex.
	if action == "finish" && strings.HasPrefix(in.Session, "overflow:") {
		session = in.Session
	}
	if session == "" || (in.Session != "" && in.Session != session) {
		return fmt.Errorf("native fallback requires the current Codex host session")
	}
	in.Session = session
	policyAllowed := false
	if action == "begin" {
		machine, project, err := delegationStores()
		if err != nil {
			return err
		}
		policyAllowed, err = govfs.NewDelegationAuthorizerFS(machine, project).DelegationAllowed(cmd.Context())
		if err != nil {
			return err
		}
		if !policyAllowed {
			return fmt.Errorf("native fallback is blocked by the effective delegation policy")
		}
	}
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		return err
	}
	defer db.Close()
	store := orchsqlite.NativeFallbackSQLite{DB: db.DB}
	service := native_fallback.Service{Store: store}
	if action == "begin" {
		record, err := service.Begin(cmd.Context(), in.NativeFallbackRequest, policyAllowed)
		if err != nil {
			return err
		}
		handoff := struct {
			orchestration.NativeFallbackRecord
			Task        string   `json:"task"`
			Acceptance  []string `json:"acceptance"`
			References  []string `json:"references,omitempty"`
			Instruction string   `json:"instruction"`
		}{record, in.Task, in.Acceptance, in.References,
			"Implement the bounded task as a leaf agent. Do not delegate or start a fallback. Return evidence and wait for human review."}
		return writeJSON(cmd, handoff)
	}
	if err := service.Finish(cmd.Context(), in.ID, in.Session, in.State, in.AgentID, in.Evidence); err != nil {
		return err
	}
	record, err := store.Get(cmd.Context(), in.ID, in.Session)
	if err != nil {
		return err
	}
	return writeJSON(cmd, record)
}
