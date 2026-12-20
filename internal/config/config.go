package config

import (
	"errors"
	"fmt"
	"strings"
)

// Supported providers
//
// A provider is the runtime that executes a model. It is not the agent that
// offers it: Antigravity and the API of Google run the same Gemini models,
// and each id belongs to one of them.
const (
	ProviderClaude      = "claude"
	ProviderGemini      = "gemini"
	ProviderOpenAI      = "openai"
	ProviderMiniMax     = "minimax"
	ProviderMCode       = "mcode"
	ProviderAntigravity = "antigravity"
	ProviderCodex       = "codex"
	ProviderOpenCode    = "opencode"
	ProviderJunie       = "junie"
	ProviderOllama      = "ollama" // Nuevo proveedor
	ProviderDevin       = "devin"
)

// CurrentConfigSchemaVersion is the latest schema version persisted in Config.
// Bump this number when Config changes its serialized shape in a non-rolling way.
const CurrentConfigSchemaVersion = 1

// Default model IDs used when RoleAssignments is empty.
//
// They are models of the catalog: a default the catalog does not have is a
// flow that refuses to start.
const (
	DefaultOrchestratorModel = "claude-opus-4-8"
	DefaultPlannerModel      = "claude-sonnet-4-6"
	DefaultImplementerModel  = "gemini-3.8-flash-medium"
	DefaultReviewerModel     = "gemini-4-argon-medium"
)

// DefaultCompactionThresholdRatio is the fraction of a model's context
// window at which automatic context compaction triggers (70%).
const DefaultCompactionThresholdRatio = 0.70

// ModelCatalogEntry defines metadata and pricing for a supported model.
type ModelCatalogEntry struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	// Agent is the CLI that offers the model: Claude Code, Codex,
	// Antigravity or MiniMax Code. It is empty in a model registered
	// before the catalog knew about agents, and such a model belongs to
	// the agent of its provider.
	Agent               string  `json:"agent,omitempty"`
	DisplayName         string  `json:"display_name"`
	InputCostPerMToken  float64 `json:"input_cost_per_m_token"`  // Cost per 1M tokens in USD
	OutputCostPerMToken float64 `json:"output_cost_per_m_token"` // Cost per 1M tokens in USD
	// MaxContextTokens is the model's context window size in tokens.
	// Zero means unknown and falls back to a conservative default.
	MaxContextTokens int      `json:"max_context_tokens,omitempty"`
	RecommendedRoles []string `json:"recommended_roles"` // e.g. ["orchestrator", "implementer", "reviewer"]
}

// RoleAssignments ties one model per role and toggles Orchestrator Direct Fulfillment.
type RoleAssignments struct {
	OrchestratorModel  string `json:"orchestrator_model"`
	PlannerModel       string `json:"planner_model,omitempty"`
	ImplementerModel   string `json:"implementer_model"`
	ReviewerModel      string `json:"reviewer_model"`
	DirectFulfillment  bool   `json:"direct_fulfillment"`
	AllowModelOverride bool   `json:"allow_model_override,omitempty"`
}

// Config stores user-configured credentials, provider preferences, and the model catalog.
type Config struct {
	SchemaVersion   int                 `json:"schema_version"`
	APIKeys         map[string]string   `json:"api_keys"` // e.g. "gemini": "AIzaSy...", "claude": "sk-ant..."
	CustomModels    []ModelCatalogEntry `json:"custom_models,omitempty"`
	RoleAssignments RoleAssignments     `json:"role_assignments"`
	// ProjectName is the optional declarative logical name of the project.
	// When set, the project database is stored under
	// ~/.pandorx/projects/<slug(ProjectName)>/pandorx.db instead of the
	// deterministic <slug>-<hash8> path, so multiple workspaces can declare
	// the same name and share one database.
	ProjectName string `json:"project_name,omitempty"`

	// NavigationLanguages contains the languages enabled for LSP in this workspace.
	NavigationLanguages map[string]bool `json:"navigation_languages,omitempty"`

	// ProviderModes selects the execution transport of each provider:
	// "cli" runs the local CLI agent (free, no API key consumed),
	// "api" consumes the provider's API key directly.
	// Absent or empty means "not decided": the TUI resolves the effective
	// mode from HasCLI / HasKey. It is never a reason to ignore a saved key.
	ProviderModes map[string]string `json:"provider_modes,omitempty"`

	// Scheduling is the shared scheduling policy of the workspace: durable
	// limits every worker of the database applies, plus the knobs of the
	// features that consume them. It is resolved as workspace over machine
	// over defaults; nil means the section was never configured.
	Scheduling *SchedulingConfig `json:"scheduling,omitempty"`

	// Delegation is the shared limits of the nested delegation tree: depth,
	// children per Job and total descendants. It is resolved as workspace
	// over machine over defaults; nil means the section was never configured.
	Delegation *DelegationLimitsConfig `json:"delegation,omitempty"`

	// MultiProviderDelegation indicates whether multi-provider delegation across
	// external agent CLIs is enabled. When false, single-provider native subagents
	// mode is active: MCP servers are not published, cross-provider role assignments
	// are disabled, and host-native subagents execute tasks.
	// NativeAgents maps, per host agent (e.g. "claude-code") and Pandorx role,
	// the host-native subagent that fulfils that role. A role without an entry
	// uses the subagent Pandorx publishes under the role's own name.
	NativeAgents map[string]map[string]string `json:"native_agents,omitempty"`

	// NativeRoleModels maps each Pandorx role (e.g. "researcher", "implementer",
	// "reviewer", "orchestrator") to a canonical model tier ("lite", "fast",
	// "reasoning", "inherit") or an explicit model identifier for native subagents.
	NativeRoleModels map[string]string `json:"native_role_models,omitempty"`

	// NativeProviderRoleModels maps, per provider/host agent (e.g. "claude",
	// "antigravity") and Pandorx subagent role ("researcher", "implementer",
	// "reviewer"), the configured native model identifier or tier override.
	NativeProviderRoleModels map[string]map[string]string `json:"native_provider_role_models,omitempty"`

	MultiProviderDelegation *bool `json:"multi_provider_delegation,omitempty"`
}

// IsMultiProviderDelegationEnabled reports whether multi-provider delegation is allowed.
// It defaults to true when unset.
func (c *Config) IsMultiProviderDelegationEnabled() bool {
	if c == nil || c.MultiProviderDelegation == nil {
		return true
	}
	return *c.MultiProviderDelegation
}

// SetMultiProviderDelegation sets the multi-provider delegation toggle.
func (c *Config) SetMultiProviderDelegation(enabled bool) {
	c.MultiProviderDelegation = &enabled
}

// ValidateRoleAssignments checks if role assignments comply with delegation governance.
// When multi-provider delegation is disabled, all configured role models must originate
// from the same provider.
func (c *Config) ValidateRoleAssignments(r RoleAssignments) error {
	if c.IsMultiProviderDelegationEnabled() {
		return nil
	}

	catalog := c.GetCombinedCatalog()
	providerOf := func(modelID string) string {
		if modelID == "" {
			return ""
		}
		for _, m := range catalog {
			if m.ID == modelID {
				return m.Provider
			}
		}
		return ""
	}

	orchProvider := providerOf(r.OrchestratorModel)
	if orchProvider == "" {
		orchProvider = ProviderClaude
	}

	for role, model := range map[string]string{
		"planner":     r.PlannerModel,
		"implementer": r.ImplementerModel,
		"reviewer":    r.ReviewerModel,
	} {
		if model == "" {
			continue
		}
		p := providerOf(model)
		if p != "" && p != orchProvider {
			return fmt.Errorf("cross-provider assignment disabled in single-provider mode: role %q uses provider %q, expected %q", role, p, orchProvider)
		}
	}
	return nil
}

// NewConfig returns a default configuration with the current schema version and an empty APIKeys map.
func NewConfig() *Config {
	return &Config{
		SchemaVersion: CurrentConfigSchemaVersion,
		APIKeys:       make(map[string]string),
		ProviderModes: make(map[string]string),
	}
}

// validProviderMode reports whether mode is a supported transport value.
// The empty string means "not decided" and is accepted for clearing.
func validProviderMode(mode string) bool {
	switch mode {
	case "", "cli", "api":
		return true
	}
	return false
}

// GetProviderMode returns the saved transport mode of a provider, or the
// empty string when none has been decided. It never guesses from the PATH:
// that decision belongs to the screen that shows the provider.
func (c *Config) GetProviderMode(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	return c.ProviderModes[p]
}

// SetProviderMode stores the transport mode of a provider.
// mode must be "cli", "api", or "" to clear a previous decision.
func (c *Config) SetProviderMode(provider, mode string) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return errors.New("provider cannot be empty")
	}
	if !validProviderMode(mode) {
		return errors.New("unsupported provider mode: " + mode)
	}
	if c.ProviderModes == nil {
		c.ProviderModes = make(map[string]string)
	}
	if mode == "" {
		delete(c.ProviderModes, p)
		return nil
	}
	c.ProviderModes[p] = mode
	return nil
}

// SetAPIKey updates or sets an API key for a provider.
func (c *Config) SetAPIKey(provider, key string) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	k := strings.TrimSpace(key)
	if p == "" {
		return errors.New("provider cannot be empty")
	}
	if k == "" {
		return errors.New("api key cannot be empty")
	}
	c.APIKeys[p] = k
	return nil
}

// GetAPIKey retrieves the key for a provider, returning empty string if not configured.
func (c *Config) GetAPIKey(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	return c.APIKeys[p]
}

// DeleteAPIKey removes the API key for a provider.
func (c *Config) DeleteAPIKey(provider string) {
	p := strings.ToLower(strings.TrimSpace(provider))
	delete(c.APIKeys, p)
}

// AddCustomModel validates and registers a new custom model.
// Returns an error if the ID is empty, the provider is unsupported,
// any cost is negative, or the ID already exists in the official or custom catalog.
func (c *Config) AddCustomModel(entry ModelCatalogEntry) error {
	id := strings.TrimSpace(entry.ID)
	provider := strings.ToLower(strings.TrimSpace(entry.Provider))
	if id == "" {
		return errors.New("id cannot be empty")
	}
	if provider == "" {
		return errors.New("provider cannot be empty")
	}
	if !IsSupportedProvider(provider) {
		return errors.New("unsupported provider: " + entry.Provider)
	}
	if entry.InputCostPerMToken < 0 {
		return errors.New("input cost cannot be negative")
	}
	if entry.OutputCostPerMToken < 0 {
		return errors.New("output cost cannot be negative")
	}
	if entry.MaxContextTokens < 0 {
		return errors.New("max context tokens cannot be negative")
	}

	entry.ID = id
	entry.Provider = provider

	if c.hasModelID(id) {
		return errors.New("model id already exists: " + id)
	}

	c.CustomModels = append(c.CustomModels, entry)
	return nil
}

// hasModelID checks whether a model ID is already present in the official or custom catalog.
func (c *Config) hasModelID(id string) bool {
	for _, m := range DefaultModelCatalog() {
		if m.ID == id {
			return true
		}
	}
	for _, m := range c.CustomModels {
		if m.ID == id {
			return true
		}
	}
	return false
}

// GetCombinedCatalog returns the user-facing model catalog: custom entries first,
// followed by the official defaults.
//
// An id appears once: the assignment of a role stores an id and the runtime
// is deduced from the entry of the catalog, so two entries with the same id
// would run the choice of the person in the runtime that comes first.
func (c *Config) GetCombinedCatalog() []ModelCatalogEntry {
	official := DefaultModelCatalog()
	out := make([]ModelCatalogEntry, 0, len(c.CustomModels)+len(official))
	seen := map[string]bool{}
	for _, entry := range c.CustomModels {
		if seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		out = append(out, entry)
	}
	for _, entry := range official {
		if seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		out = append(out, entry)
	}
	return out
}

// ConfiguredRoleAssignments returns the assignments the machine has, without
// the defaults of the roles nobody configured.
//
// The defaults are what a role runs when nobody chose anything. The screen
// that configures the roles shows what the person chose: a role she never
// touched is a role she never configured, and marking it would be a claim
// she did not make.
func (c *Config) ConfiguredRoleAssignments() RoleAssignments {
	r := c.RoleAssignments
	r.OrchestratorModel = c.migratedModel(r.OrchestratorModel)
	r.PlannerModel = c.migratedModel(r.PlannerModel)
	r.ImplementerModel = c.migratedModel(r.ImplementerModel)
	r.ReviewerModel = c.migratedModel(r.ReviewerModel)
	return r
}

// migratedModel is the model that replaces a retired one.
//
// The migration only touches the ids nobody knows: a model the person
// registered herself keeps its id, even when the provider retired it,
// because her choice is hers and the screen has to show the model that is
// going to run.
func (c *Config) migratedModel(id string) string {
	if id == "" || c.hasModelID(id) {
		return id
	}
	return MigratedModel(id)
}

// SetRoleAssignments overwrites the persisted role assignments.
func (c *Config) SetRoleAssignments(r RoleAssignments) {
	c.RoleAssignments = r
}

// EffectiveRoleAssignments returns the persisted assignments with empty fields
// replaced by safe fallback defaults so a downstream runner always has a usable model id.
//
// The models the provider retired are migrated on the way out: a machine
// configured before the catalog was curated names models nobody serves, and a
// role that cannot run is a machine that does not work.
func (c *Config) EffectiveRoleAssignments() RoleAssignments {
	r := c.RoleAssignments
	r.OrchestratorModel = c.migratedModel(r.OrchestratorModel)
	r.PlannerModel = c.migratedModel(r.PlannerModel)
	r.ImplementerModel = c.migratedModel(r.ImplementerModel)
	r.ReviewerModel = c.migratedModel(r.ReviewerModel)
	if r.OrchestratorModel == "" {
		r.OrchestratorModel = DefaultOrchestratorModel
	}
	if r.PlannerModel == "" {
		r.PlannerModel = DefaultPlannerModel
	}
	if r.ImplementerModel == "" {
		r.ImplementerModel = DefaultImplementerModel
	}
	if r.ReviewerModel == "" {
		r.ReviewerModel = DefaultReviewerModel
	}
	return r
}

// MigrateLegacy upgrades a Config that was unmarshaled from an older JSON payload
// (no schema_version field) to the current schema. Safe to call on already-migrated
// configurations: it is a no-op when SchemaVersion is already CurrentConfigSchemaVersion.
func (c *Config) MigrateLegacy() error {
	if c.SchemaVersion == 0 {
		c.SchemaVersion = CurrentConfigSchemaVersion
	}
	if c.APIKeys == nil {
		c.APIKeys = make(map[string]string)
	}
	if c.ProviderModes == nil {
		c.ProviderModes = make(map[string]string)
	}
	return nil
}
