package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	orchfs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/native_fallback"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	orchwork "github.com/yan2005dris-afk/pandorx/internal/project/adapters/orchestrator"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
	projectsearch "github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
)

// DelegationOptions carries the parameters that differ between callers of
// BuildDelegationConfig.
type DelegationOptions struct {
	// DBPath is the path to the workspace bbolt database.
	DBPath string

	// WorkspaceDir is the root directory of the workspace.
	WorkspaceDir string

	// Workspace is the resolved workspace of the server: the directory it
	// works in and the layer that declared it. It is optional: when it is
	// set, it is the authority for the workspace of the composition.
	Workspace *orchdelegation.Workspace

	// Providers is the list of available providers.
	Providers []run_flow.Provider

	// WarnPrefix identifies the CLI caller in warning messages sent to stderr.
	WarnPrefix string

	// MaxQueued is the maximum number of queued jobs allowed. Zero means unlimited.
	MaxQueued int
}

// BuildDelegationConfig assembles the shared delegation composition:
// providers wiring, workspace sink, layered catalog, delegation authorization
// stores, and the worklog board.
//
// When the global catalog or machine delegation policy is unavailable, it
// writes a warning to cmd.ErrOrStderr() prefixed with opts.WarnPrefix, and
// falls back to the project layer.
//
// It returns a ready orchdelegation.Config, the underlying *orchsqlite.BoltSink, and a cleanup
// close func.
func BuildDelegationConfig(cmd *cobra.Command, opts DelegationOptions) (orchdelegation.Config, *orchsqlite.BoltSink, func(), error) {
	// The resolution is the authority for the workspace: the directory the
	// delegated agent works in and the policy of the project are read from
	// it, and not from the working directory of the process.
	workspaceDir := opts.WorkspaceDir
	if opts.Workspace != nil {
		workspaceDir = opts.Workspace.Dir
	}

	dbPath, err := filepath.Abs(opts.DBPath)
	if err != nil {
		return orchdelegation.Config{}, nil, nil, err
	}
	workspaceSink, err := orchsqlite.Open(opts.DBPath)
	if err != nil {
		return orchdelegation.Config{}, nil, nil, fmt.Errorf("open the workspace database of %q at %q: %w", workspaceDir, opts.DBPath, err)
	}

	set := make(map[string]run_flow.Provider, len(opts.Providers))
	for _, p := range opts.Providers {
		set[p.Name()] = p
	}

	catalog, err := openLayeredCatalogForDelegation(cmd, workspaceSink, opts.WarnPrefix)
	if err != nil {
		_ = workspaceSink.Close()
		return orchdelegation.Config{}, nil, nil, err
	}

	machinePolicy := (*govfs.DelegationPolicyStoreFS)(nil)
	machinePolicyPath, err := govfs.MachineDelegationPolicyPath("")
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s: the machine delegation policy is not available: %v\n", opts.WarnPrefix, err)
	} else {
		machinePolicy = govfs.NewDelegationPolicyStoreFS(machinePolicyPath)
	}
	// The policy of the project belongs to the workspace the base belongs
	// to: reading it from the working directory would let any directory
	// decide whether a delegation is authorized.
	projectPolicy := govfs.NewDelegationPolicyStoreFS(govfs.ProjectDelegationPolicyPath(workspaceDir))

	allowOverride := false
	roleAssignments := governance.RoleAssignments{}
	modelProviders := map[string]string{}
	scheduling := governance.DefaultSchedulingConfig()
	schedulingSource := governance.SchedulingSourceDefault
	var nativeAgents map[string]map[string]string
	if cfgSvc := configService(workspaceDir); cfgSvc != nil {
		if agents, err := cfgSvc.NativeAgents(cmd.Context()); err == nil {
			nativeAgents = agents
		}
		if assignments, err := cfgSvc.GetRoleAssignments(cmd.Context()); err == nil {
			allowOverride = assignments.AllowModelOverride
		}
		// The roles and models screen writes role_assignments into the
		// configuration. Delegation reads the same choice, so changing a role
		// in the setup changes what runs; the catalog profile keeps the
		// skills, permissions and MCP servers of the role.
		if assignments, err := cfgSvc.GetConfiguredRoleAssignments(cmd.Context()); err == nil {
			roleAssignments = assignments
		}
		if models, err := cfgSvc.GetCombinedCatalog(cmd.Context()); err == nil {
			for _, model := range models {
				if model.ID != "" && model.Provider != "" {
					modelProviders[model.ID] = model.Provider
				}
			}
		}
		// Scheduling limits are shared configuration: every worker of the
		// workspace resolves the same ones here, and no local flag can raise
		// them. An invalid section stops the composition instead of running
		// with limits nobody chose.
		resolved, source, err := cfgSvc.GetSchedulingConfig(cmd.Context())
		if err != nil {
			_ = workspaceSink.Close()
			return orchdelegation.Config{}, nil, nil, fmt.Errorf("resolve the scheduling policy: %w", err)
		}
		scheduling, schedulingSource = resolved, source
	}

	memorySource := projectsqlite.NewSearchSource(workspaceSink.DB())
	retriever := &delegationContextRetriever{
		recall: recall.NewService(projectsearch.NewMemorySearchService(), memorySource, memorySource),
		lineages: orchsqlite.NewContextRetrieverBbolt(
			orchsqlite.NewLineageSearchSource(workspaceSink.DB()),
		),
	}
	projectRepo := projectsqlite.NewProjectRepositorySQLite(workspaceSink.DB())
	workRecorder := orchwork.NewWorkRecorder(projectRepo)
	approvals := pddsqlite.NewApprovalStoreSQLite(workspaceSink.DB())

	cfg := orchdelegation.Config{
		Providers:        set,
		Catalog:          catalog,
		WorkspaceCatalog: workspaceSink,
		Sink:             workspaceSink,
		WorkspaceDir:     workspaceDir,
		Workspace:        opts.Workspace,
		DBPath:           dbPath,
		ProjectWorkspace: workspaceDir,
		PDDTasks:         pddsqlite.NewBoardStoreSQLite(workspaceSink.DB()),
		Approvals:        approvals,
		Runs:             projectsqlite.NewExecutionRunRepositorySQLite(workspaceSink.DB().DB),
		Projector: &refinement.Projector{
			Ledger:       approvals,
			Mirror:       pddsqlite.NewBoardStoreSQLite(workspaceSink.DB()),
			WorkspaceDir: workspaceDir,
		},
		Authorization: govfs.NewDelegationAuthorizerFS(machinePolicy, projectPolicy),
		ClaimHandoff:  projectRepo.ClaimHandoff,
		Board:         worklog.NewService(projectRepo),
		Jobs:          projectsqlite.NewDelegateJobRepositorySQLite(workspaceSink.DB().DB),
		MaxQueued:     opts.MaxQueued,
		// Saturated background work goes to the caller's native subagent
		// only when the project allowed it (.pandorx/native-overflow.json).
		NativeOverflow: native_fallback.Overflow{
			Service: native_fallback.Service{Store: orchsqlite.NativeFallbackSQLite{DB: workspaceSink.DB().DB}},
			Policy: govfs.NewNativeOverflowPolicyFS(govfs.NewDelegationPolicyStoreFS(
				govfs.ProjectNativeOverflowPolicyPath(workspaceDir))),
			AgentFor: (&governance.Config{NativeAgents: nativeAgents}).NativeAgentFor,
		},
		Observer:           orchfs.WorkspaceObserverFS{},
		AllowModelOverride: allowOverride,
		RoleAssignments:    roleAssignments,
		ModelProviders:     modelProviders,
		Warn: func(message string) {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s: %s\n", opts.WarnPrefix, message)
		},
		ContextRetriever: retriever,
		WorkLogRecorder:  workRecorder,
		SchedulingPolicy: scheduling,
		SchedulingSource: schedulingSource,
	}
	closeFn := func() {
		_ = workspaceSink.Close()
	}

	return cfg, workspaceSink, closeFn, nil
}

func openLayeredCatalogForDelegation(cmd *cobra.Command, workspaceSink *orchsqlite.BoltSink, warnPrefix string) (manage_capabilities.CatalogReader, error) {
	probe, err := orchsqlite.OpenGlobalCatalog("")
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s: the global catalog is not available: %v\n", warnPrefix, err)
		return manage_capabilities.NewLayeredCatalog(workspaceSink, workspaceSink)
	}
	_ = probe.Close()
	return manage_capabilities.NewLayeredCatalog(workspaceSink, orchsqlite.NewGlobalCatalogReader(""))
}
