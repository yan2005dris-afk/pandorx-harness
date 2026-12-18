package delegation

import (
	orchfs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
	gitadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/git"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
)

// DelegationService projects the shared MCP/CLI runtime configuration onto the use case.
func DelegationService(cfg Config) *delegate.Service {
	materializers := cfg.MaterializerFactory
	if materializers == nil {
		materializers = orchfs.DelegateMaterializerFactoryFS{}
	}
	workspaceFiles := cfg.WorkspaceFiles
	if workspaceFiles == nil {
		workspaceFiles = orchfs.WorkspaceFilesFS{}
	}
	planSymbolMap := cfg.PlanSymbolMap
	if planSymbolMap == nil {
		planSymbolMap = orchfs.PlanSymbolMapFS{}
	}
	return delegate.NewService(delegate.Config{
		Providers:        cfg.Providers,
		Catalog:          cfg.Catalog,
		Sink:             cfg.Sink,
		Approvals:        cfg.Approvals,
		Runs:             cfg.Runs,
		Projector:        cfg.Projector,
		WorkspaceDir:     cfg.WorkspaceDir,
		Authorization:    cfg.Authorization,
		Board:            cfg.Board,
		PDDTasks:         cfg.PDDTasks,
		ProjectWorkspace: cfg.ProjectWorkspace,
		ProjectDBPath:    cfg.DBPath,
		Events:           cfg.Events,
		Observer:         cfg.Observer,
		Jobs:             cfg.Jobs,
		Runner:           cfg.Runner,
		ReviewJobID:      cfg.ReviewJobID,
		InputBranch:      cfg.InputBranch, InputBaseSHA: cfg.InputBaseSHA, ReviewWorktree: cfg.ReviewWorktree,
		MaxQueued:           cfg.MaxQueued,
		NativeOverflow:      cfg.NativeOverflow,
		LearningsSink:       cfg.LearningsSink,
		ContextRetriever:    cfg.ContextRetriever,
		WorkLogRecorder:     cfg.WorkLogRecorder,
		DecisionRecorder:    cfg.DecisionRecorder,
		AllowModelOverride:  cfg.AllowModelOverride,
		SchedulingPolicy:    cfg.SchedulingPolicy,
		RoleAssignments:     cfg.RoleAssignments,
		ModelProviders:      cfg.ModelProviders,
		Warn:                cfg.Warn,
		LiveWriter:          cfg.LiveWriter,
		MaterializerFactory: materializers,
		WorkspaceFiles:      workspaceFiles,
		PlanSymbolMap:       planSymbolMap,
		TicketWorktrees:     gitadapter.TicketWorktreeFactoryGit{},
	})
}
