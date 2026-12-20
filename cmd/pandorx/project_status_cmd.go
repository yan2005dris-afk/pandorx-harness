package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	projectstatus "github.com/yan2005dris-afk/pandorx/internal/project/app/status"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

const projectStatusSchema = projectstatus.Schema

type projectStatus struct {
	Schema    string                   `json:"schema"`
	WorkItems []projectstatus.WorkItem `json:"work_items"`
	Jobs      []projectStatusJob       `json:"jobs"`
	Roles     projectStatusRoles       `json:"roles"`
	Workspace projectStatusWorkspace   `json:"workspace"`
}

type projectStatusJob struct {
	ID           string    `json:"id"`
	State        string    `json:"state"`
	Role         string    `json:"role"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	Task         string    `json:"task"`
	CreatedAt    time.Time `json:"created_at"`
	Age          string    `json:"age"`
	LastActivity string    `json:"last_activity"`
}

type projectStatusRoles struct {
	OrchestratorModel    string `json:"orchestrator_model"`
	OrchestratorProvider string `json:"orchestrator_provider"`
	ImplementerModel     string `json:"implementer_model"`
	ImplementerProvider  string `json:"implementer_provider"`
	ReviewerModel        string `json:"reviewer_model"`
	ReviewerProvider     string `json:"reviewer_provider"`
	DirectFulfillment    bool   `json:"direct_fulfillment"`
	AllowModelOverride   bool   `json:"allow_model_override"`
}

type projectStatusWorkspace struct {
	Path              string `json:"path"`
	Initialized       bool   `json:"initialized"`
	DatabasePath      string `json:"database_path"`
	DelegationAllowed bool   `json:"delegation_allowed"`
	DelegationScope   string `json:"delegation_scope,omitempty"`
	DelegationReason  string `json:"delegation_reason,omitempty"`
	DelegationSource  string `json:"delegation_source,omitempty"`
}

func newProjectCmd() *cobra.Command {
	// Only `status` lived here and it moved to `pandorx status`; the group stays
	// hidden for one release so existing scripts keep working.
	cmd := &cobra.Command{Use: "project", Short: "Inspect the current project", Hidden: true}
	var jsonOut bool
	status := &cobra.Command{
		Use: "status", Short: "Show read-only project status", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			workspace, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("resolve workspace: %w", err)
			}
			result, err := collectProjectStatus(ctx, workspace, time.Now())
			if err != nil {
				return err
			}
			if jsonOut {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(result)
			}
			return renderProjectStatus(cmd, result)
		},
	}
	status.Flags().BoolVar(&jsonOut, "json", false, "output status as JSON")
	deprecatedAlias(status, "pandorx status")
	cmd.AddCommand(status)
	return cmd
}

// openProjectStatusDB opens the project database read-only. A database from
// an older Pandorx lacks newer columns (e.g. delegation_jobs.group_id) and
// the read-only connection cannot migrate it, so it is upgraded once with the
// same idempotent migration every other command applies, then reopened.
func openProjectStatusDB(dbPath string) (*sqlite.DB, error) {
	db, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	if _, probe := db.DB.Exec(`SELECT group_id FROM delegation_jobs LIMIT 0`); probe == nil ||
		!strings.Contains(probe.Error(), "no such") {
		return db, nil
	}
	_ = db.Close()
	migrated, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		return nil, fmt.Errorf("upgrade project database schema: %w", err)
	}
	_ = migrated.Close()
	return sqlite.OpenReadOnly(dbPath)
}

func collectProjectStatus(ctx context.Context, workspace string, now time.Time) (projectStatus, error) {
	workspace, err := filepath.Abs(workspace)
	if err != nil {
		return projectStatus{}, fmt.Errorf("resolve workspace: %w", err)
	}
	machine, err := govfs.NewMachineConfigStoreFS("")
	if err != nil {
		return projectStatus{}, err
	}
	machineCfg, err := machine.LoadReadOnly()
	if err != nil {
		return projectStatus{}, fmt.Errorf("read machine config: %w", err)
	}
	projectCfg, err := govfs.NewConfigStoreFS(workspace).LoadReadOnly()
	if err != nil {
		return projectStatus{}, fmt.Errorf("read project config: %w", err)
	}
	assignments := machineCfg.RoleAssignments
	roleConfig := machineCfg
	if assignments == (governance.RoleAssignments{}) {
		assignments = projectCfg.RoleAssignments
		roleConfig = projectCfg
	}

	machinePolicyPath, err := govfs.MachineDelegationPolicyPath("")
	if err != nil {
		return projectStatus{}, err
	}
	authorizer := govfs.NewDelegationAuthorizerFS(
		govfs.NewDelegationPolicyStoreFS(machinePolicyPath),
		govfs.NewDelegationPolicyStoreFS(govfs.ProjectDelegationPolicyPath(workspace)),
	)
	decision, err := authorizer.Decision()
	if err != nil {
		return projectStatus{}, fmt.Errorf("read delegation authorization: %w", err)
	}
	dbPath, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return projectStatus{}, fmt.Errorf("resolve project database: %w", err)
	}
	ws := projectstatus.Workspace{Path: workspace, DatabasePath: dbPath, DelegationAllowed: decision.Allowed, DelegationScope: string(decision.Scope), DelegationReason: decision.Reason, DelegationSource: decision.Source}
	var jobReader projectstatus.JobReader
	var db *sqlite.DB
	if _, err := os.Stat(dbPath); err == nil {
		ws.Initialized = true
		db, err = openProjectStatusDB(dbPath)
		if err != nil {
			return projectStatus{}, fmt.Errorf("open project database read-only: %w", err)
		}
		jobReader = delegate_jobs.NewService(projectsqlite.NewDelegateJobRepositorySQLite(db.DB))
		defer func() { _ = db.Close() }()
	} else if !os.IsNotExist(err) {
		return projectStatus{}, fmt.Errorf("inspect project database: %w", err)
	}
	store := artifacts.NewStore(artifacts.DefaultRoot(workspace))
	var recentBoard statusBoardReader = statusEmptyBoard{}
	if ws.Initialized {
		worklogRepo := projectsqlite.NewProjectRepositorySQLite(db)
		recentBoard = statusWorklogBoard{service: worklog.NewService(worklogRepo)}
	}
	service := projectstatus.NewService(
		statusWorkItems{store: store, board: recentBoard}, jobReader,
		statusRoles{assignments: assignments}, statusWorkspace{workspace: ws}, statusJobLogs{},
	).WithClock(func() time.Time { return now })
	report, err := service.Status(ctx)
	if err != nil {
		return projectStatus{}, err
	}
	out := projectStatus{Schema: report.Schema, WorkItems: report.WorkItems, Jobs: []projectStatusJob{}}
	roles := effectiveStatusAssignments(report.Roles)
	out.Roles = projectStatusRoles{
		OrchestratorModel: roles.OrchestratorModel, OrchestratorProvider: statusModelProvider(roleConfig, roles.OrchestratorModel),
		ImplementerModel: roles.ImplementerModel, ImplementerProvider: statusModelProvider(roleConfig, roles.ImplementerModel),
		ReviewerModel: roles.ReviewerModel, ReviewerProvider: statusModelProvider(roleConfig, roles.ReviewerModel),
		DirectFulfillment: roles.DirectFulfillment, AllowModelOverride: roles.AllowModelOverride,
	}
	out.Workspace = projectStatusWorkspace{Path: report.Workspace.Path, Initialized: report.Workspace.Initialized, DatabasePath: report.Workspace.DatabasePath, DelegationAllowed: report.Workspace.DelegationAllowed, DelegationScope: report.Workspace.DelegationScope, DelegationReason: report.Workspace.DelegationReason, DelegationSource: report.Workspace.DelegationSource}
	for _, job := range report.Jobs {
		out.Jobs = append(out.Jobs, projectStatusJob{ID: job.ID, State: job.State, Role: job.Role, Provider: job.Provider, Model: job.Model, Task: job.Task, CreatedAt: job.CreatedAt, Age: job.Age, LastActivity: job.LastActivity})
	}
	return out, nil
}

type statusBoardReader interface {
	RecentBoard(context.Context, int) ([]worklog.BoardTicket, error)
}
type statusEmptyBoard struct{}

func (statusEmptyBoard) RecentBoard(context.Context, int) ([]worklog.BoardTicket, error) {
	return nil, nil
}

type statusWorklogBoard struct{ service *worklog.Service }

func (b statusWorklogBoard) RecentBoard(ctx context.Context, limit int) ([]worklog.BoardTicket, error) {
	board, err := b.service.Board(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || len(board.Tickets) <= limit {
		return board.Tickets, nil
	}
	return board.Tickets[:limit], nil
}

type statusWorkItems struct {
	store *artifacts.Store
	board statusBoardReader
}

func (s statusWorkItems) ListWorkItems(ctx context.Context) ([]projectstatus.WorkItemRef, error) {
	items, err := s.store.ListWorkItems(ctx)
	if err != nil {
		return nil, err
	}
	refs := make([]projectstatus.WorkItemRef, 0, len(items))
	for _, item := range items {
		refs = append(refs, projectstatus.WorkItemRef{
			Slug:   item.Slug,
			Title:  item.Title,
			Stage:  item.Stage,
			Active: item.Active,
		})
	}
	return refs, nil
}
func (s statusWorkItems) RecentBoard(ctx context.Context, limit int) ([]worklog.BoardTicket, error) {
	return s.board.RecentBoard(ctx, limit)
}

type statusRoles struct{ assignments governance.RoleAssignments }

func (r statusRoles) RoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return r.assignments, nil
}

type statusWorkspace struct{ workspace projectstatus.Workspace }

func (w statusWorkspace) Workspace(context.Context) (projectstatus.Workspace, error) {
	return w.workspace, nil
}

type statusJobLogs struct{}

func (statusJobLogs) LastActivity(_ context.Context, job project.DelegateJob) (string, error) {
	return delegate_jobs.TailLogInDir(delegate_jobs.JobLogDir(), job.ID, delegate_jobs.DefaultRecentOutputLines)
}

func effectiveStatusAssignments(r governance.RoleAssignments) governance.RoleAssignments {
	cfg := governance.NewConfig()
	cfg.SetRoleAssignments(r)
	return cfg.EffectiveRoleAssignments()
}

func statusModelProvider(cfg *governance.Config, modelID string) string {
	for _, model := range cfg.GetCombinedCatalog() {
		if model.ID == modelID && model.Provider != "" {
			return model.Provider
		}
	}
	return "unknown"
}

func renderProjectStatus(cmd *cobra.Command, s projectStatus) error {
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintln(out, "Work items:"); err != nil {
		return err
	}
	if len(s.WorkItems) == 0 {
		_, _ = fmt.Fprintln(out, "  (none)")
	}
	for _, item := range s.WorkItems {
		_, _ = fmt.Fprintf(out, "  %s — %s [%s]", item.Slug, item.Title, item.Stage)
		if item.BoardStatus != "" {
			_, _ = fmt.Fprintf(out, " (%s", item.BoardStatus)
			if item.Role != "" {
				_, _ = fmt.Fprintf(out, ", %s", item.Role)
			}
			_, _ = fmt.Fprint(out, ")")
		}
		_, _ = fmt.Fprintln(out)
	}
	_, _ = fmt.Fprintln(out, "Jobs:")
	if len(s.Jobs) == 0 {
		_, _ = fmt.Fprintln(out, "  (none)")
	}
	for _, job := range s.Jobs {
		_, _ = fmt.Fprintf(out, "  %s %s — %s / %s (%s ago): %s\n", job.ID, job.State, job.Role, job.Model, job.Age, job.LastActivity)
	}
	_, _ = fmt.Fprintf(out, "Roles:\n  orchestrator: %s (%s)\n  implementer: %s (%s)\n  reviewer: %s (%s)\n  direct fulfillment: %t\n  model override: %t\n", s.Roles.OrchestratorModel, s.Roles.OrchestratorProvider, s.Roles.ImplementerModel, s.Roles.ImplementerProvider, s.Roles.ReviewerModel, s.Roles.ReviewerProvider, s.Roles.DirectFulfillment, s.Roles.AllowModelOverride)
	_, _ = fmt.Fprintf(out, "Workspace:\n  path: %s\n  initialized: %t\n  database: %s\n  delegation authorized: %t", s.Workspace.Path, s.Workspace.Initialized, s.Workspace.DatabasePath, s.Workspace.DelegationAllowed)
	if !s.Workspace.Initialized {
		_, _ = fmt.Fprint(out, " (not initialized; no local database data)")
	}
	_, _ = fmt.Fprintln(out)
	return nil
}
