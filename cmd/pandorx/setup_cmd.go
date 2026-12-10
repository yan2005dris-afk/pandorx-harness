package main

import (
	"context"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agentshost "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/lsp"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	gitadapter "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/git"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/apply_hooks"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/modelcatalog"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/report"
)

// newSetupCmd returns the command that configures the machine
// interactively.
//
// The setup writes the configuration of the machine: the credentials, the
// roles and the authorization to delegate. It is not the configuration of a
// project, because a credential belongs to the machine.
//
// The menu offers what the machine can be asked to do, and the person
// chooses: a setup that decides by itself what the person wanted is a setup
// that guesses.
func newSetupCmd() *cobra.Command {
	multiProvider := "auto"
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Configure this machine interactively",
		Long: "Walks through the configuration of this machine: the credentials of the\n" +
			"providers, the roles of the catalog and the authorization to delegate.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			enabled, err := resolveMultiProviderMode(multiProvider)
			if err != nil {
				return err
			}
			if multiProvider != "auto" {
				machine, err := manageconfigfs.NewMachineConfigStoreFS("")
				if err != nil {
					return fmt.Errorf("the configuration of the machine: %w", err)
				}
				service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS("."))
				if err := service.SetMultiProviderDelegation(context.Background(), enabled); err != nil {
					return err
				}
			}
			model, closeFn, err := newSetupModel()
			if err != nil {
				return err
			}
			defer closeFn()
			if multiProvider != "auto" {
				model.SingleProvider = !enabled
			}

			program := tea.NewProgram(model, tea.WithAltScreen())
			_, err = program.Run()
			return err
		},
	}
	cmd.Flags().StringVar(&multiProvider, "multi-provider", "auto", "Whether to allow multi-provider delegation across external agent CLIs: auto (keep saved value), yes or no")
	return cmd
}

// resolveMultiProviderMode resolves only explicit setup overrides. Auto
// represents the saved value and does not cause a prompt or write.
func resolveMultiProviderMode(flag string) (bool, error) {
	switch flag {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	case "auto":
		return true, nil // The caller leaves the saved value untouched.
	default:
		return false, fmt.Errorf("unsupported --multi-provider value %q: use auto, yes or no", flag)
	}
}

// newSetupModel wires the model of the setup with the services it writes
// through.
//
// The composition happens here, at the root of the CLI: the interface asks
// for what it needs and the use cases decide.
func newSetupModel() (tui.Model, func(), error) {
	model := tui.New(newDetectionService())

	// The configuration of the machine, with the project as the layer that
	// overrides it.
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return model, func() {}, fmt.Errorf("the configuration of the machine: %w", err)
	}
	setupConfiguration := &setupConfig{service: manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS("."))}
	model.Config = setupConfiguration
	model.NavigationConfig = setupConfiguration
	model.NativeAgentsConfig = setupConfiguration
	model.NativeProviderRoleModelsConfig = setupConfiguration
	model.NativeOverflowConfig = setupConfiguration

	// The catalog of the roles: the one of the machine, which is where the
	// roles that every project uses live. It is opened per call and closed
	// right away: a catalog held open for the life of the setup is a
	// catalog that no other pandorx process can open, and the setup lives
	// in a terminal.
	probe, err := orchsqlite.OpenGlobalCatalog("")
	if err != nil {
		return model, func() {}, fmt.Errorf("the catalog of the machine: %w", err)
	}
	_ = probe.Close()
	model.Catalog = &setupCatalog{home: ""}

	// Seed builtin relational knowledge topics into global knowledge DB
	if kdb, err := platsqlite.Open(storage.KnowledgeDBPath(), platsqlite.ScopeKnowledge); err == nil {
		_ = projectsqlite.SeedKnowledge(context.Background(), kdb.DB)
		_ = kdb.Close()
	}
	closeCatalog := func() {}

	// The MCP servers and the skills the machine can have: the same
	// catalog of the machine, opened per call for the same reason.
	capabilities := &setupCapabilities{}
	model.Capabilities = capabilities
	model.CapabilityImporter = capabilities

	// The manifest of the agents: where the choice of the person is
	// recorded, so it survives the closing of the setup.
	model.Manifest = agentsfs.NewManifestStoreFS()

	// The apply: what publishes the skills of the chosen roles into the
	// home of the chosen agents. It reads the manifest the setup just
	// wrote and the catalog of the machine, and it writes where each agent
	// reads.
	model.Apply = &setupApply{
		manifest: agentsfs.NewManifestStoreFS(),
		catalog:  orchsqlite.NewGlobalCatalogReader(""),
		env:      agentshost.NewEnvironmentHost(),
		agents:   agents.Registry(),
	}

	// The sync: what refreshes the configurations of already-installed
	// agents. It reads the same manifest and catalog as the apply, and
	// re-publishes only where pandorx already wrote.
	syncer := &setupSyncer{
		manifest: agentsfs.NewManifestStoreFS(),
		catalog:  orchsqlite.NewGlobalCatalogReader(""),
		env:      agentshost.NewEnvironmentHost(),
		agents:   agents.Registry(),
		config:   setupConfiguration.service,
	}

	model.Syncer = syncer
	model.MCPAssigner = syncer

	// The harvest: centralizes loose skills found in the agents' homes.
	model.Harvester = &setupHarvester{
		manifest: agentsfs.NewManifestStoreFS(),
		env:      agentshost.NewEnvironmentHost(),
		agents:   agents.Registry(),
	}

	// The source of the models: who knows which models the account of the
	// person can use. The catalog of pandorx is the fallback, not the
	// answer.
	model.ModelLister = modelcatalog.New("")

	// The decision about the delegation: the one of the machine, because a
	// delegation is a capability of the machine and not of a repository.
	machinePolicy, err := govfs.MachineDelegationPolicyPath("")
	if err != nil {
		return model, closeCatalog, fmt.Errorf("the policy of the machine: %w", err)
	}
	model.Auth = &setupAuthorization{
		store: govfs.NewDelegationPolicyStoreFS(machinePolicy),
	}

	// The tree of the artifacts: the chat writes what it produced under
	// pdd/ of the workspace it runs in, so the context of a work item can
	// be read again outside the terminal.
	workspace, err := os.Getwd()
	if err != nil {
		return model, closeCatalog, fmt.Errorf("the workspace: %w", err)
	}
	model.Reports = report.NewService(artifacts.NewStore(artifacts.DefaultRoot(workspace)))
	model.Requirements = setupFlowRunner{
		config: setupConfiguration.service, workspace: workspace,
		dbPath: setupFlowDBPath(workspace),
	}

	// The conversational orchestrator: the provider of the Orchestrator
	// role, resolved on every turn, and the conversation it lives in. The
	// thread survives closing the chat because the session is persisted in
	// the store of the workspace.
	model.Orchestrator = setupOrchestrator{
		config: setupConfiguration.service, catalog: model.Catalog,
		capabilities: model.Capabilities, workspace: workspace,
	}
	model.Conversations = setupConversations{
		dbPath: setupFlowDBPath(workspace), workspace: workspace,
	}

	return model, closeCatalog, nil
}

// setupConfig is the configuration, as the setup needs it.
//
// The setup configures the machine, so what it writes is the configuration of
// the machine: the credentials and the default model of each role.
type setupConfig struct {
	service *manage_config.Service

	// home is the home of the machine the global catalog lives in. It is
	// empty for the current home.
	home string
}

func (c *setupConfig) NavigationSettings() (map[string]bool, error) {
	return c.service.NavigationSettings()
}

func (c *setupConfig) SetNavigationLanguage(language string, enabled bool) error {
	return c.service.SetNavigationLanguage(language, enabled)
}

func (c *setupConfig) LanguageServerAvailable(language string) bool {
	return lsp.LanguageServerAvailable(language)
}

// SetAPIKey stores the credential of a provider.
func (c *setupConfig) SetAPIKey(ctx context.Context, provider, key string) error {
	return c.service.SetAPIKey(ctx, provider, key)
}

// DeleteAPIKey removes the credential of a provider.
func (c *setupConfig) DeleteAPIKey(ctx context.Context, provider string) error {
	return c.service.DeleteAPIKey(ctx, provider)
}

// GetAPIKey reads the credential of a provider.
func (c *setupConfig) GetAPIKey(ctx context.Context, provider string) (string, error) {
	return c.service.GetAPIKey(ctx, provider)
}

// GetProviderMode returns the saved transport mode of a provider.
func (c *setupConfig) GetProviderMode(ctx context.Context, provider string) (string, error) {
	return c.service.GetProviderMode(ctx, provider)
}

// SetProviderMode stores the transport mode of a provider.
func (c *setupConfig) SetProviderMode(ctx context.Context, provider, mode string) error {
	return c.service.SetProviderMode(ctx, provider, mode)
}

func (c *setupConfig) GetMultiProviderDelegation(ctx context.Context) (bool, error) {
	return c.service.IsMultiProviderDelegationEnabled(ctx)
}

// SetMultiProviderDelegation stores whether multi-provider delegation is allowed.
func (c *setupConfig) SetMultiProviderDelegation(ctx context.Context, enabled bool) error {
	return c.service.SetMultiProviderDelegation(ctx, enabled)
}

// GetRoleAssignments reads the model each role uses.
func (c *setupConfig) GetRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.service.GetRoleAssignments(ctx)
}

// GetConfiguredRoleAssignments reads the model each role uses, without the
// defaults of the roles nobody configured.
func (c *setupConfig) GetConfiguredRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.service.GetConfiguredRoleAssignments(ctx)
}

// SetRoleAssignments writes the model each role uses, in the configuration
// of the machine.
func (c *setupConfig) SetRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error {
	return c.service.SetMachineRoleAssignments(ctx, assignments)
}

// GetAvailableModels lists the models the machine can use: the ones whose
// provider has a credential.
func (c *setupConfig) GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.service.GetAvailableModels(ctx)
}

// AddCustomModel registers a model the machine does not know, so the id the
// person chose is the id that runs.
func (c *setupConfig) AddCustomModel(ctx context.Context, entry governance.ModelCatalogEntry) error {
	return c.service.AddCustomModel(ctx, entry)
}

// GetCombinedCatalog lists the models the machine knows.
func (c *setupConfig) GetCombinedCatalog(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.service.GetCombinedCatalog(ctx)
}

// setupCatalog is the catalog of the roles, as the setup needs it.
//
// The catalog of the machine is opened per call and closed right away, for
// the same reason the MCP server does it: the SQLite handle is released
// when the handle closes, and a catalog held open is a catalog that no
// other pandorx process can open.
type setupCatalog struct {
	home string
}

// List returns the roles the catalog holds.
func (c *setupCatalog) List(ctx context.Context) ([]governance.AgentProfile, error) {
	return orchsqlite.NewGlobalCatalogReader(c.home).ListAgentProfiles(ctx)
}

// Seed installs the roles pandorx ships.
func (c *setupCatalog) Seed(ctx context.Context) ([]string, error) {
	sink, err := orchsqlite.OpenGlobalCatalog(c.home)
	if err != nil {
		return nil, err
	}
	defer sink.Close()
	service, err := manage_capabilities.NewService(sink)
	if err != nil {
		return nil, err
	}
	result, err := service.SeedBuiltinRoles(ctx)
	if err != nil {
		return nil, err
	}
	return result.Seeded, nil
}

// UpdateRole writes a role of the catalog.
func (c *setupCatalog) UpdateRole(ctx context.Context, profile governance.AgentProfile) error {
	sink, err := orchsqlite.OpenGlobalCatalog(c.home)
	if err != nil {
		return err
	}
	defer sink.Close()
	service, err := manage_capabilities.NewService(sink)
	if err != nil {
		return err
	}
	return service.UpdateAgentProfile(ctx, profile)
}

// setupCapabilities is the catalog of the MCP servers and the skills, as the
// setup needs it.
//
// The catalog of the machine is opened per call and closed right away, for
// the same reason the catalog of the roles does it: SQLite handles are kept
// lock while the handle is open, and a catalog held open for the life of the
// setup is a catalog that no other pandorx process can open.
type setupCapabilities struct {
	home string
}

// ListMCPServers returns the MCP servers the catalog holds.
func (c *setupCapabilities) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	return orchsqlite.NewGlobalCatalogReader(c.home).ListMCPServers(ctx)
}

// SeedMCPServers installs the MCP servers pandorx ships.
func (c *setupCapabilities) SeedMCPServers(ctx context.Context) error {
	return seedCapabilities(ctx, c.home, func(service *manage_capabilities.Service) error {
		_, err := service.RetireMCPServers(ctx)
		return err
	})
}

// ListSkills returns the skills the catalog holds.
func (c *setupCapabilities) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	return orchsqlite.NewGlobalCatalogReader(c.home).ListSkills(ctx)
}

// SeedSkills installs the skills pandorx ships.
func (c *setupCapabilities) SeedSkills(ctx context.Context) error {
	return seedCapabilities(ctx, c.home, func(service *manage_capabilities.Service) error {
		_, err := service.SeedBuiltinSkills(ctx)
		return err
	})
}

func (c *setupCapabilities) ImportSkill(ctx context.Context, source string) error {
	home := c.home
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return err
		}
	}
	return seedCapabilities(ctx, c.home, func(service *manage_capabilities.Service) error {
		_, err := service.ImportSkill(ctx, source, home, gitadapter.SkillFetcherGit{})
		return err
	})
}

func (c *setupCapabilities) AddMCPServer(ctx context.Context, input manage_capabilities.MCPRegistration) error {
	return seedCapabilities(ctx, c.home, func(service *manage_capabilities.Service) error {
		_, err := service.AddMCPServer(ctx, input)
		return err
	})
}

// seedCapabilities runs the seed of the capabilities with the catalog of the
// machine open, and closes it right away.
func seedCapabilities(ctx context.Context, home string, seed func(*manage_capabilities.Service) error) error {
	sink, err := orchsqlite.OpenGlobalCatalog(home)
	if err != nil {
		return err
	}
	defer sink.Close()
	service, err := manage_capabilities.NewService(sink)
	if err != nil {
		return err
	}
	return seed(service)
}

// setupApply publishes the skills of the chosen roles into the home of the
// chosen agents.
//
// It is a thin seam over the apply service: the composition happens here,
// at the root of the CLI, and the service does the work.
type setupApply struct {
	manifest *agentsfs.ManifestStoreFS
	catalog  *orchsqlite.GlobalCatalogReader
	env      *agentshost.EnvironmentHost
	agents   []agents.Descriptor
}

// Apply publishes the skills and reports what it did.
func (a *setupApply) Apply(ctx context.Context) (*apply_skills.Report, error) {
	service := apply_skills.NewService(a.manifest, a.catalog, a.env, a.agents)
	var multiProvider *bool
	var nativeAgents map[string]map[string]string
	var nativeRoleModels map[string]string
	var nativeProviderRoleModels map[string]map[string]string
	if mStore, err := manageconfigfs.NewMachineConfigStoreFS(""); err == nil {
		if cfg, err := mStore.Load(); err == nil {
			multi := cfg.IsMultiProviderDelegationEnabled()
			multiProvider = &multi
			nativeAgents = cfg.NativeAgents
			nativeRoleModels = cfg.EffectiveNativeRoleModels()
			nativeProviderRoleModels = cfg.NativeProviderRoleModels
		}
	}
	rep, err := service.Apply(ctx, apply_skills.Request{
		MultiProviderDelegation:  multiProvider,
		NativeAgents:             nativeAgents,
		NativeRoleModels:         nativeRoleModels,
		NativeProviderRoleModels: nativeProviderRoleModels,
	})
	if err != nil {
		return nil, err
	}

	// S6: Automatically install deterministic Git and agent lifecycle hooks.
	if ws, wErr := os.Getwd(); wErr == nil && rep != nil {
		hookSvc := apply_hooks.NewService()
		if hookRes, hErr := hookSvc.Install(apply_hooks.Options{
			Workspace:     ws,
			InstallGit:    true,
			InstallAgents: true,
			Force:         false,
		}); hErr == nil {
			if hookRes.GitHooksInstalled {
				rep.PublishedHooks = append(rep.PublishedHooks, "Git pre-push, commit-msg (.git/hooks/)")
			}
			if hookRes.AgentHooksInstalled {
				rep.PublishedHooks = append(rep.PublishedHooks, "Agent lifecycle (.agents/hooks.json, .codex/hooks.json)")
			}
		}
	}

	return rep, nil
}

// setupSyncer synchronizes the configurations of already-installed agents.
//
// It is a thin seam over the sync service: the composition happens here,
// at the root of the CLI, and the service does the work.
type setupSyncer struct {
	manifest *agentsfs.ManifestStoreFS
	catalog  *orchsqlite.GlobalCatalogReader
	env      *agentshost.EnvironmentHost
	agents   []agents.Descriptor
	config   *manage_config.Service
}

// Sync refreshes the installed agents and reports what it did.
func (a *setupSyncer) Sync(ctx context.Context) (*apply_skills.SyncReport, error) {
	if sink, err := orchsqlite.OpenGlobalCatalog(""); err == nil {
		if svc, err := manage_capabilities.NewService(sink); err == nil {
			_, _ = svc.RetireMCPServers(ctx)
			_, _ = svc.SeedBuiltinSkills(ctx)
		}
		_ = sink.Close()
	}
	service := apply_skills.NewSyncService(a.manifest, a.catalog, a.env, a.agents)
	enabled, err := a.config.IsMultiProviderDelegationEnabled(ctx)
	if err != nil {
		return nil, err
	}
	nativeAgents, err := a.config.NativeAgents(ctx)
	if err != nil {
		return nil, err
	}
	nativeRoleModels, err := a.config.NativeRoleModels(ctx)
	if err != nil {
		return nil, err
	}
	nativeProviderRoleModels, err := a.config.NativeProviderRoleModels(ctx)
	if err != nil {
		return nil, err
	}
	return service.Sync(ctx, apply_skills.Request{
		MultiProviderDelegation:  &enabled,
		NativeAgents:             nativeAgents,
		NativeRoleModels:         nativeRoleModels,
		NativeProviderRoleModels: nativeProviderRoleModels,
	})
}

func (a *setupSyncer) AssignAgentMCP(ctx context.Context, id agents.AgentID, ids []string) error {
	enabled, err := a.config.IsMultiProviderDelegationEnabled(ctx)
	if err != nil {
		return err
	}
	service := apply_skills.NewService(a.manifest, a.catalog, a.env, a.agents)
	nativeAgents, err := a.config.NativeAgents(ctx)
	if err != nil {
		return err
	}
	nativeRoleModels, err := a.config.NativeRoleModels(ctx)
	if err != nil {
		return err
	}
	nativeProviderRoleModels, err := a.config.NativeProviderRoleModels(ctx)
	if err != nil {
		return err
	}
	return service.AssignAgentMCP(ctx, id, ids, apply_skills.Request{
		MultiProviderDelegation:  &enabled,
		NativeAgents:             nativeAgents,
		NativeRoleModels:         nativeRoleModels,
		NativeProviderRoleModels: nativeProviderRoleModels,
	})
}

// setupHarvester centralizes the loose skills of the machine.
type setupHarvester struct {
	manifest *agentsfs.ManifestStoreFS
	env      *agentshost.EnvironmentHost
	agents   []agents.Descriptor
}

// Harvest runs the harvest over the global catalog.
func (a *setupHarvester) Harvest(ctx context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	sink, err := orchsqlite.OpenGlobalCatalog("")
	if err != nil {
		return nil, err
	}
	defer sink.Close()
	service := apply_skills.NewService(a.manifest, orchsqlite.NewGlobalCatalogReader(""), a.env, a.agents)
	return service.Harvest(ctx, sink, req)
}

// setupAuthorization is the decision about the delegation, as the setup
// needs it.
type setupAuthorization struct {
	store *govfs.DelegationPolicyStoreFS
}

// Decide writes the decision of the machine.
func (a *setupAuthorization) Decide(_ context.Context, allowed bool, reason, source string) error {
	return a.store.Save(governance.DelegationPolicy{Allowed: allowed, Reason: reason, Source: source})
}

// InForce reads the decision that applies.
func (a *setupAuthorization) InForce(_ context.Context) (bool, string, bool, error) {
	policy, err := a.store.Load()
	if err != nil {
		return false, "", false, err
	}
	if policy == nil {
		return false, "", false, nil
	}
	return policy.Allowed, policy.Reason, true, nil
}
