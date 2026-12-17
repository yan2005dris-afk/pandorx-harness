package manage_config

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// ConfigStore is the port for loading and saving configuration.
type ConfigStore interface {
	Load() (*governance.Config, error)
	Save(*governance.Config) error
}

// Service provides use cases for configuration and credential management.
//
// The configuration has two layers: the machine and the project. The machine
// holds what belongs to the machine - the credentials, above all - and the
// project overrides what belongs to the project.
type Service struct {
	machine ConfigStore
	project ConfigStore
}

// NewService instantiates the configuration application service.
//
// The machine store is the configuration of the machine and the project store
// the configuration of the project. Either may be nil: a machine whose home
// cannot be resolved has no machine configuration, and that is an absent
// configuration, not an error.
func NewService(machine, project ConfigStore) *Service {
	return &Service{machine: machine, project: project}
}

// machineConfig loads the configuration of the machine.
func (s *Service) machineConfig() (*governance.Config, error) {
	if s.machine == nil {
		return governance.NewConfig(), nil
	}
	return s.machine.Load()
}

// projectConfig loads the configuration of the project.
func (s *Service) projectConfig() (*governance.Config, error) {
	if s.project == nil {
		return governance.NewConfig(), nil
	}
	return s.project.Load()
}

// SetAPIKey sets an API key for a provider and persists it in the machine.
//
// A credential is never written in a project: the key that pays for the
// tokens is the same in every repository, and a key that travels with a
// repository is a key that leaks. A caller that asks for the project scope
// is told where credentials live.
func (s *Service) SetAPIKey(ctx context.Context, provider, key string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if err := cfg.SetAPIKey(provider, key); err != nil {
		return err
	}

	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// IsMultiProviderDelegationEnabled returns whether multi-provider delegation is enabled in the machine.
func (s *Service) IsMultiProviderDelegationEnabled(ctx context.Context) (bool, error) {
	cfg, err := s.machineConfig()
	if err != nil {
		return false, fmt.Errorf("load config: %w", err)
	}
	return cfg.IsMultiProviderDelegationEnabled(), nil
}

// SetMultiProviderDelegation persists whether multi-provider delegation is allowed into the machine config.
func (s *Service) SetMultiProviderDelegation(ctx context.Context, enabled bool) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	cfg.SetMultiProviderDelegation(enabled)
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// DeleteAPIKey removes an API key for a provider from the machine configuration.
func (s *Service) DeleteAPIKey(ctx context.Context, provider string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	cfg.DeleteAPIKey(provider)

	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// GetAPIKey resolves the API key checking configuration first, then environment variables.
func (s *Service) GetAPIKey(ctx context.Context, provider string) (string, error) {
	// The credential comes from the machine, and from the environment when
	// the machine does not have it. The configuration of a project never
	// contributes a credential: the layer of a credential is not negotiable.
	cfg, err := s.machineConfig()
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}

	if key := cfg.GetAPIKey(provider); key != "" {
		return key, nil
	}

	// Fallback to standard environment variables
	switch provider {
	case governance.ProviderClaude:
		return os.Getenv("ANTHROPIC_API_KEY"), nil
	case governance.ProviderGemini:
		if k := os.Getenv("GEMINI_API_KEY"); k != "" {
			return k, nil
		}
		return os.Getenv("GOOGLE_API_KEY"), nil
	case governance.ProviderOpenAI:
		return os.Getenv("OPENAI_API_KEY"), nil
	case governance.ProviderOpenCode:
		if k := os.Getenv("OPENCODE_API_KEY"); k != "" {
			return k, nil
		}
		return os.Getenv("OPENCODE_ZEN_API_KEY"), nil
	case governance.ProviderJunie:
		return os.Getenv("JUNIE_API_KEY"), nil
	}

	return "", nil
}

// lookPath is replaceable in tests so binary resolution stays hermetic.
var lookPath = exec.LookPath

// GetAvailableModels returns the models the machine can actually use: the
// entries of the catalog whose runtime can be paid for or executed locally.
//
// The catalog knows every model pandorx can name. A model without a
// credential behind it is a model nobody can run, and offering it is
// offering a failure: the delegation dies when it reaches the provider.
// The models of the providers that have a key are the ones a person can
// pick, and picking among them is the decision the setup exists for.
//
// Antigravity and Codex are the exception, and not by accident: they carry
// their own session, and asking pandorx for a key there would be asking for
// a credential that nobody uses.
//
// Furthermore, if a provider has its CLI binary installed on PATH (or is
// configured in "cli" mode), its models are offered without requiring an API key.
func (s *Service) GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	catalog, err := s.GetCombinedCatalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]governance.ModelCatalogEntry, 0, len(catalog))
	for _, entry := range catalog {
		credential, needed := governance.CredentialFor(entry.Provider)
		if !needed {
			out = append(out, entry)
			continue
		}
		// CLI mode: the provider runs locally and consumes no API key,
		// so its models are offered without requiring a saved credential.
		if mode, err := s.GetProviderMode(ctx, entry.Provider); err == nil && mode == "cli" {
			out = append(out, entry)
			continue
		}
		// Auto-detect CLI if binary is present on PATH
		if binary, ok := governance.CLIBinaryFor[entry.Provider]; ok && binary != "" {
			if _, err := lookPath(binary); err == nil {
				out = append(out, entry)
				continue
			}
		}
		key, err := s.GetAPIKey(ctx, credential)
		if err != nil {
			return nil, err
		}
		if key == "" {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

// ListModels returns the official model catalog with pricing and recommended roles.
// To include user-registered models use GetCombinedCatalog.
func (s *Service) ListModels() []governance.ModelCatalogEntry {
	return governance.DefaultModelCatalog()
}

// AddCustomModel registers a user-defined model and persists it.
// The entry is validated against the official catalog and existing custom entries
// to prevent duplicate IDs; invalid input is rejected before any state changes.
func (s *Service) AddCustomModel(ctx context.Context, entry governance.ModelCatalogEntry) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.AddCustomModel(entry); err != nil {
		return err
	}
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// GetCombinedCatalog returns the official catalog extended with the user-registered
// custom models. Custom entries appear first.
func (s *Service) GetCombinedCatalog(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	project, err := s.projectConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	// The models of the project come first: a model that the project
	// registered is the one the project is about to use.
	models := append([]governance.ModelCatalogEntry{}, project.CustomModels...)
	models = append(models, machine.CustomModels...)
	seen := map[string]bool{}
	out := make([]governance.ModelCatalogEntry, 0, len(models))
	for _, m := range models {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	// An id appears once in the catalog the person sees. The defaults
	// that a custom model already owns are not added again: two entries
	// with the same id would run the choice of the person in the runtime
	// that comes first.
	for _, m := range governance.DefaultModelCatalog() {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	return out, nil
}

// GetRoleAssignments returns the persisted role assignments. Empty fields are
// already filled with safe defaults by the domain layer; callers receive a
// fully usable configuration.
//
// The machine configuration (~/.pandorx/config.json) is the authoritative store.
// If a local project has legacy role assignments and the machine has none configured,
// it falls back cleanly for backward compatibility.
func (s *Service) GetRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return governance.RoleAssignments{}, fmt.Errorf("load config: %w", err)
	}
	if machine.RoleAssignments != (governance.RoleAssignments{}) {
		return machine.EffectiveRoleAssignments(), nil
	}
	project, err := s.projectConfig()
	if err != nil {
		return governance.RoleAssignments{}, fmt.Errorf("load config: %w", err)
	}
	if project.RoleAssignments != (governance.RoleAssignments{}) {
		return project.EffectiveRoleAssignments(), nil
	}
	return machine.EffectiveRoleAssignments(), nil
}

// GetConfiguredRoleAssignments returns the assignments the machine has,
// without the defaults of the roles nobody configured.
//
// The setup shows what the person chose. A role she never touched is a role
// she never configured, and marking it with the default would be a claim she
// did not make.
func (s *Service) GetConfiguredRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return governance.RoleAssignments{}, err
	}
	if machine.RoleAssignments != (governance.RoleAssignments{}) {
		return machine.ConfiguredRoleAssignments(), nil
	}
	project, err := s.projectConfig()
	if err != nil {
		return governance.RoleAssignments{}, err
	}
	if project.RoleAssignments != (governance.RoleAssignments{}) {
		return project.ConfiguredRoleAssignments(), nil
	}
	return machine.ConfiguredRoleAssignments(), nil
}

// SetMachineRoleAssignments persists the role assignments in the
// configuration of the machine.
//
// Deprecated / alias: SetRoleAssignments now centrally persists to machine configuration.
func (s *Service) SetMachineRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error {
	return s.SetRoleAssignments(ctx, assignments)
}

// SetRoleAssignments persists the role assignments in the global machine configuration,
// without applying defaults.
// Defaults are only applied on read so that a partial configuration is faithfully preserved.
// This ensures centralized single-source-of-truth configuration and prevents per-directory drift.
func (s *Service) SetRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.ValidateRoleAssignments(assignments); err != nil {
		return err
	}
	cfg.SetRoleAssignments(assignments)
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// SetAllowModelOverride toggles whether MCP delegate calls can dynamically override the model,
// persisting the choice centrally in the machine configuration.
func (s *Service) SetAllowModelOverride(ctx context.Context, allow bool) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	assignments := cfg.ConfiguredRoleAssignments()
	assignments.AllowModelOverride = allow
	cfg.SetRoleAssignments(assignments)
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// GetProviderMode returns the saved transport mode of a provider, or the
// empty string when none has been decided.
func (s *Service) GetProviderMode(ctx context.Context, provider string) (string, error) {
	cfg, err := s.machineConfig()
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}
	return cfg.GetProviderMode(provider), nil
}

// SetProviderMode stores the transport mode of a provider and persists it in
// the machine configuration. mode must be "cli", "api", or "" to clear.
func (s *Service) SetProviderMode(ctx context.Context, provider, mode string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.SetProviderMode(provider, mode); err != nil {
		return err
	}
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// NativeAgents returns the machine's role-to-subagent map per host agent.
func (s *Service) NativeAgents(ctx context.Context) (map[string]map[string]string, error) {
	cfg, err := s.machineConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	return cfg.NativeAgents, nil
}

// SetNativeAgent stores which native subagent fulfils role on host in the
// machine configuration. An empty agent restores the role's default.
func (s *Service) SetNativeAgent(ctx context.Context, host, role, agent string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.SetNativeAgent(host, role, agent); err != nil {
		return err
	}
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// NativeRoleModels returns the effective native subagent role-to-tier/model map,
// merging defaults, optional project overrides, and machine overrides (with machine
// authoritative over project, matching role assignments layering).
func (s *Service) NativeRoleModels(ctx context.Context) (map[string]string, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	project, err := s.projectConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	merged := governance.DefaultNativeRoleModels()
	for role, val := range project.NativeRoleModels {
		if val != "" {
			merged[role] = val
		}
	}
	for role, val := range machine.NativeRoleModels {
		if val != "" {
			merged[role] = val
		}
	}
	return (&governance.Config{NativeRoleModels: merged}).EffectiveNativeRoleModels(), nil
}

// SetNativeRoleModels validates and persists the native role-to-tier/model map
// in the machine configuration.
func (s *Service) SetNativeRoleModels(ctx context.Context, models map[string]string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.SetNativeRoleModels(models); err != nil {
		return err
	}
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// NativeProviderRoleModels returns the per-(provider, role) native subagent model
// overrides, merging optional project overrides with machine overrides (machine
// authoritative over project).
func (s *Service) NativeProviderRoleModels(ctx context.Context) (map[string]map[string]string, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	project, err := s.projectConfig()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	merged := governance.NewConfig()
	for provider, roles := range project.NativeProviderRoleModels {
		for role, model := range roles {
			if model != "" {
				_ = merged.SetNativeProviderRoleModel(provider, role, model)
			}
		}
	}
	for provider, roles := range machine.NativeProviderRoleModels {
		for role, model := range roles {
			if model != "" {
				_ = merged.SetNativeProviderRoleModel(provider, role, model)
			}
		}
	}
	return merged.NativeProviderRoleModels, nil
}

// GetSchedulingConfig resolves the shared scheduling section with workspace
// over machine over defaults. Both layers are shared configuration files, so
// every worker of the workspace resolves the same limits; the returned source
// names the highest layer that set a value.
func (s *Service) GetSchedulingConfig(ctx context.Context) (governance.SchedulingConfig, string, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return governance.SchedulingConfig{}, "", fmt.Errorf("load config: %w", err)
	}
	projectConfig, err := s.projectConfig()
	if err != nil {
		return governance.SchedulingConfig{}, "", fmt.Errorf("load config: %w", err)
	}
	return governance.ResolveSchedulingConfig(machine.Scheduling, projectConfig.Scheduling)
}

// GetDelegationLimitsConfig resolves the shared delegation limits with
// workspace over machine over defaults. Both layers are shared configuration
// files, so every worker of the workspace resolves the same caps; the returned
// source names the highest layer that set a value.
func (s *Service) GetDelegationLimitsConfig(ctx context.Context) (governance.DelegationLimitsConfig, string, error) {
	machine, err := s.machineConfig()
	if err != nil {
		return governance.DelegationLimitsConfig{}, "", fmt.Errorf("load config: %w", err)
	}
	projectConfig, err := s.projectConfig()
	if err != nil {
		return governance.DelegationLimitsConfig{}, "", fmt.Errorf("load config: %w", err)
	}
	return governance.ResolveDelegationLimitsConfig(machine.Delegation, projectConfig.Delegation)
}

// SetNativeProviderRoleModel validates and persists a single (provider, role) -> model
// override in the machine configuration. An empty model clears that override.
func (s *Service) SetNativeProviderRoleModel(ctx context.Context, provider, role, model string) error {
	if s.machine == nil {
		return fmt.Errorf("the configuration of the machine is not available")
	}
	cfg, err := s.machine.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := cfg.SetNativeProviderRoleModel(provider, role, model); err != nil {
		return err
	}
	if err := s.machine.Save(cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}
