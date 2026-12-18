package domain

// The catalog of models pandorx knows, grouped by the agent that offers them.
//
// A model is not a free-floating string: it is something an agent runs. The
// agent is the CLI the person already has installed (Claude Code, Codex,
// Antigravity, MiniMax Code), and the runtime is what executes the model when
// the role runs. The two are not the same thing, and the screen shows the
// first while the flow uses the second.
//
// The identifiers below were read from the binaries installed on the machine,
// not from the memory of the repository: `claude --model`, `codex exec
// --model`, `agy --model` and `mcode --model` accept the ids that each CLI
// ships with. A model the provider retired is a model that fails when the
// role runs, and a catalog that offers it is offering a failure.
//
// The catalog is a **selection**, not a dump: every binary offers more ids
// than the ones listed here (the variants of a thinking level, the
// previews, the older families). The selection is the one a person can
// choose from without reading a list of forty names, and it is the one this
// product has evidence about.

// The agents whose models the catalog knows.
//
// The identifiers are the ones of the agent registry
// (`internal/agents`), spelled as strings so that the two contexts do
// not depend on each other: the governance context configures the machine,
// and the agents context describes the external CLIs.
const (
	// AgentClaude is Claude Code, the `claude` CLI.
	AgentClaude = "claude"
	// AgentCodex is Codex, the `codex` CLI.
	AgentCodex = "codex"
	// AgentAntigravity is Antigravity, the `agy` CLI.
	AgentAntigravity = "antigravity"
	// AgentMCode is MiniMax Code, the `mcode` CLI.
	AgentMCode = "mcode"
	// AgentOpenCode is OpenCode, the `opencode` CLI.
	AgentOpenCode = "opencode"
	// AgentJunie is JetBrains Junie, the `junie` CLI.
	AgentJunie = "junie"
	// AgentDevin is Cognition's Devin CLI, the `devin` CLI.
	AgentDevin = "devin"
	// AgentOllama is Ollama, the local agent.
	AgentOllama = "ollama"
)

// agentOrder is the order the agents are offered in.
//
// The order is the order of the registry, and not the alphabetical one: the
// person reads the list the same way every time.
var agentOrder = []string{AgentClaude, AgentCodex, AgentAntigravity, AgentMCode, AgentOpenCode, AgentJunie, AgentDevin, AgentOllama}

// agentNames are the names the person reads for each agent.
var agentNames = map[string]string{
	AgentClaude:      "Claude Code",
	AgentCodex:       "Codex CLI",
	AgentAntigravity: "Antigravity CLI",
	AgentMCode:       "MiniMax Code",
	AgentOpenCode:    "OpenCode",
	AgentJunie:       "JetBrains Junie",
	AgentDevin:       "Devin CLI",
	AgentOllama:      "Ollama (Local)",
}

// AgentName returns the name the person reads for an agent.
//
// An agent pandorx does not know has no friendly name: its identifier is the
// truth about it, and a made-up name would be a claim nobody can check.
func AgentName(agent string) string {
	if name, ok := agentNames[agent]; ok {
		return name
	}
	return agent
}

// AgentOffer is what one agent offers: the runtime that executes its models
// and the models themselves.
type AgentOffer struct {
	// Agent identifies the CLI that offers the models.
	Agent string `json:"agent"`

	// DisplayName is the name the person reads.
	DisplayName string `json:"display_name"`

	// Provider is the runtime that executes the models.
	Provider string `json:"provider"`

	// Models are the models the agent offers, in the order they are shown.
	Models []ModelCatalogEntry `json:"models"`
}

// GroupByAgent groups a catalog by the agent that offers each model.
//
// The order of the agents is the order of the registry. A model that does not
// say which agent offers it — one registered before the catalog knew about
// agents — is grouped under its provider, so it does not disappear.
func GroupByAgent(catalog []ModelCatalogEntry) []AgentOffer {
	grouped := map[string][]ModelCatalogEntry{}
	providers := map[string]string{}
	for _, entry := range catalog {
		agent := entry.Agent
		if agent == "" {
			agent = entry.Provider
		}
		grouped[agent] = append(grouped[agent], entry)
		if _, seen := providers[agent]; !seen {
			providers[agent] = entry.Provider
		}
	}

	offers := []AgentOffer{}
	for _, agent := range agentOrder {
		models, ok := grouped[agent]
		if !ok {
			continue
		}
		offers = append(offers, AgentOffer{
			Agent:       agent,
			DisplayName: AgentName(agent),
			Provider:    providers[agent],
			Models:      models,
		})
		delete(grouped, agent)
	}
	// The agents pandorx does not know come last, in the order of the
	// catalog: a model registered by the person is not hidden by the fact
	// that pandorx has never heard of the agent that offers it.
	for agent, models := range grouped {
		offers = append(offers, AgentOffer{
			Agent:       agent,
			DisplayName: AgentName(agent),
			Provider:    providers[agent],
			Models:      models,
		})
	}
	return offers
}

// CredentialFor returns the credential that pays for the models of a
// provider, and whether the provider needs one at all.
//
// Antigravity and Codex carry their own session: the person authenticates in
// the agent, and the agent talks to the model with that session. Asking
// pandorx for a key there would be asking for a credential that nobody uses.
func CredentialFor(provider string) (credential string, needed bool) {
	switch provider {
	case ProviderAntigravity, ProviderCodex, ProviderMCode, ProviderOpenCode, ProviderJunie, ProviderOllama, ProviderDevin:
		return "", false
	default:
		return provider, true
	}
}

// retiredModels maps the ids a provider retired to the model that replaces
// them.
//
// A machine configured before the catalog was curated names models that
// nobody serves. The migration rewrites the id on the way out, so the role
// runs instead of leaving the person with a machine that refuses to start.
var retiredModels = map[string]string{
	"claude-3-7-sonnet-20250219": "claude-sonnet-4-6",
	"claude-3-5-haiku-20241022":  "claude-haiku-4-5",
	"gemini-2.5-flash":           "gemini-3.8-flash-medium",
	"gemini-2.5-pro":             "gemini-4-argon-medium",
	"gemini-3.1-pro":             "gemini-4-argon-medium",
	"gemini-3.8-flash":           "gemini-3.8-flash-medium",
	"gemini-3.7-flash":           "gemini-3.8-flash-medium",
	"gemini-3.6-flash":           "gemini-3.8-flash-medium",
	"gemini-3.5-flash":           "gemini-3.8-flash-medium",
	"gemini-3.1-flash-lite":      "gemini-3.8-flash-low",
	"gemini-3-flash":             "gemini-3.8-flash-medium",
	"gpt-4o":                     "gpt-6-sol",
	"gpt-4o-mini":                "gpt-5.5",
	"MiniMax-Text-01":            "MiniMax-M3",
	"abab6.5s-chat":              "MiniMax-M2.7",
}

// MigratedModel returns the model that replaces a retired one.
//
// An id that nobody retired is returned as it is: the migration only knows
// about the ids it was written for.
func MigratedModel(id string) string {
	if replacement, ok := retiredModels[id]; ok {
		return replacement
	}
	return id
}

// runtimesWithoutAdapter are the runtimes pandorx cannot execute yet.
//
// Their models can be configured — the person may want the machine ready for
// the day the adapter lands — but the flow refuses them with a message
// instead of running a mock behind their back.
var runtimesWithoutAdapter = map[string]bool{
	ProviderCodex:  true,
	ProviderOpenAI: true,
}

// RuntimeHasAdapter says whether pandorx can execute the models of a runtime.
func RuntimeHasAdapter(provider string) bool {
	return !runtimesWithoutAdapter[provider]
}

// ModelOffer is a model a provider reports, as its API answers.
type ModelOffer struct {
	// ID is the identifier the runtime receives.
	ID string
	// DisplayName is the name the provider gives it.
	DisplayName string
}

// ModelSource says where a list of models came from.
type ModelSource struct {
	// ID identifies the source.
	ID string
	// Label is what the person reads.
	Label string
	// Live says whether the provider answered. A list that did not come
	// from the provider is the catalog of pandorx, and saying so is the
	// difference between a list she can trust and one she cannot.
	Live bool
}

// MergeOffers returns the entries of an offer with the models the provider
// reports.
//
// The live list is what the provider serves to this account, and it is the
// list the person sees. The curated entry of a model the catalog knows is
// kept, because it carries the price and the runtime; a model the catalog
// does not know enters without a price, because pandorx does not know it.
func MergeOffers(offer AgentOffer, live []ModelOffer) []ModelCatalogEntry {
	known := map[string]ModelCatalogEntry{}
	for _, entry := range offer.Models {
		known[entry.ID] = entry
	}
	out := make([]ModelCatalogEntry, 0, len(live))
	for _, model := range live {
		entry, ok := known[model.ID]
		if !ok {
			entry = ModelCatalogEntry{
				ID:          model.ID,
				Provider:    offer.Provider,
				Agent:       offer.Agent,
				DisplayName: model.DisplayName,
			}
		} else if model.DisplayName != "" {
			entry.DisplayName = model.DisplayName
		}
		out = append(out, entry)
	}
	return out
}

// DefaultModelCatalog returns the models pandorx knows, grouped by the agent
// that offers them.
//
// The prices are the ones of the family each model belongs to: the provider
// publishes a price per model and pandorx does not query the network to know
// it, so the number is the estimate of the family and not a quote.
func DefaultModelCatalog() []ModelCatalogEntry {
	return []ModelCatalogEntry{
		// Claude Code: `claude --print --output-format text --model <id>`
		{
			ID:                  "claude-opus-4-8",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Opus 4.8",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-opus-4-6",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Opus 4.6",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-5",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Sonnet 5",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"orchestrator", "implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-4-6",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Sonnet 4.6",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-4-5",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Sonnet 4.5",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-haiku-4-5",
			Provider:            ProviderClaude,
			Agent:               AgentClaude,
			DisplayName:         "Claude Haiku 4.5",
			InputCostPerMToken:  1.00,
			OutputCostPerMToken: 5.00,
			RecommendedRoles:    []string{"reviewer"},
			MaxContextTokens:    200000,
		},
		// Codex: `codex exec --model <id>`
		{
			ID:                  "gpt-6.1-sol",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 6.1 Sol",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"orchestrator", "implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-6-sol",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 6 Sol",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-6-luna",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 6 Luna",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-6-astra",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 6 Astra",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-5.6-sol",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 5.6 Sol",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-5.6-luna",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 5.6 Luna",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-5.6-terra",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 5.6 Terra",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "gpt-5.5",
			Provider:            ProviderCodex,
			Agent:               AgentCodex,
			DisplayName:         "GPT 5.5",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"reviewer"},
			MaxContextTokens:    128000,
		},
		// Antigravity: `agy --output-format text --model <id> --print=<prompt>`
		//
		// These are the ids the agent answers with, in the order it answers
		// with them. The list is the fallback of the screen: the live source
		// wins when it answers, and these are what the person sees when it
		// does not.
		{
			ID:                  "gemini-4-argon-medium",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 4 Argon (Medium)",
			InputCostPerMToken:  2.00,
			OutputCostPerMToken: 12.00,
			RecommendedRoles:    []string{"orchestrator"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "gemini-4-argon-high",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 4 Argon (High)",
			InputCostPerMToken:  2.00,
			OutputCostPerMToken: 12.00,
			RecommendedRoles:    []string{"orchestrator", "reviewer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "gemini-4-argon-low",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 4 Argon (Low)",
			InputCostPerMToken:  2.00,
			OutputCostPerMToken: 12.00,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "gemini-3.8-flash-high",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 3.8 Flash (High)",
			InputCostPerMToken:  0.30,
			OutputCostPerMToken: 2.50,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "gemini-3.8-flash-medium",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 3.8 Flash (Medium)",
			InputCostPerMToken:  0.30,
			OutputCostPerMToken: 2.50,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "gemini-3.8-flash-low",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Gemini 3.8 Flash (Low)",
			InputCostPerMToken:  0.30,
			OutputCostPerMToken: 2.50,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "claude-opus-5-5-low",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Opus 5.5 (Low)",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-opus-5-5-medium",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Opus 5.5 (Medium)",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-opus-5-5-high",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Opus 5.5 (High)",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator", "reviewer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-5-5-low",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Sonnet 5.5 (Low)",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-5-5-medium",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Sonnet 5.5 (Medium)",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "claude-sonnet-5-5-high",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "Claude Sonnet 5.5 (High)",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			// The price of the family is an estimate, and this model has no
			// family in pandorx: it enters without a price, like a model
			// that just arrived.
			ID:                  "gpt-oss-120b-medium",
			Provider:            ProviderAntigravity,
			Agent:               AgentAntigravity,
			DisplayName:         "GPT-OSS 120B (Medium)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		// MiniMax: the ids of the MiniMax Code agent, which is where
		// the lineup was read. The runtime that executes them is the
		// MiniMax API, and the adapter passes the id to it verbatim.
		{
			ID:                  "MiniMax-M3",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M3",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"orchestrator", "implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "MiniMax-M3.1-Flash",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M3.1 Flash",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "MiniMax-M2.7",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M2.7",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "MiniMax-M2.5",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M2.5",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "MiniMax-M2.1",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M2.1",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "MiniMax-M2",
			Provider:            ProviderMiniMax,
			Agent:               AgentMCode,
			DisplayName:         "MiniMax M2",
			InputCostPerMToken:  0.20,
			OutputCostPerMToken: 1.10,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    200000,
		},
		// OpenCode: modelos gratuitos ($0.00 / $0.00).
		{
			ID:                  "opencode/big-pickle",
			Provider:            ProviderOpenCode,
			Agent:               AgentOpenCode,
			DisplayName:         "OpenCode Big Pickle (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"orchestrator", "implementer", "reviewer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "opencode/minimax-m2.5-free",
			Provider:            ProviderOpenCode,
			Agent:               AgentOpenCode,
			DisplayName:         "MiniMax M2.5 Free (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"orchestrator", "implementer", "reviewer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "opencode/mimo-v2-pro-free",
			Provider:            ProviderOpenCode,
			Agent:               AgentOpenCode,
			DisplayName:         "MiMo v2 Pro Free (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "opencode/nemotron-3-super-free",
			Provider:            ProviderOpenCode,
			Agent:               AgentOpenCode,
			DisplayName:         "Nemotron 3 Super Free (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    128000,
		},
		// JetBrains Junie CLI: models prefixed with junie/ so role resolution
		// routes through the Junie CLI adapter without colliding with native CLIs.
		{
			ID:                  "junie/gemini-3.7-flash",
			Provider:            ProviderJunie,
			Agent:               AgentJunie,
			DisplayName:         "Junie Gemini 3.7 Flash",
			InputCostPerMToken:  0.30,
			OutputCostPerMToken: 2.50,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    1000000,
		},
		{
			ID:                  "junie/claude-sonnet-5-5",
			Provider:            ProviderJunie,
			Agent:               AgentJunie,
			DisplayName:         "Junie Claude Sonnet 5.5",
			InputCostPerMToken:  3.00,
			OutputCostPerMToken: 15.00,
			RecommendedRoles:    []string{"orchestrator", "implementer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "junie/claude-opus-5-5",
			Provider:            ProviderJunie,
			Agent:               AgentJunie,
			DisplayName:         "Junie Claude Opus 5.5",
			InputCostPerMToken:  5.00,
			OutputCostPerMToken: 25.00,
			RecommendedRoles:    []string{"orchestrator", "reviewer"},
			MaxContextTokens:    200000,
		},
		{
			ID:                  "junie/gpt-5.3-codex",
			Provider:            ProviderJunie,
			Agent:               AgentJunie,
			DisplayName:         "Junie GPT-5.3 Codex",
			InputCostPerMToken:  1.25,
			OutputCostPerMToken: 10.00,
			RecommendedRoles:    []string{"implementer"},
			MaxContextTokens:    128000,
		},
		{
			ID:                  "junie/junie-lite",
			Provider:            ProviderJunie,
			Agent:               AgentJunie,
			DisplayName:         "Junie Lite",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    128000,
		},
		// Devin CLI: models prefixed with devin/ so role resolution routes
		// through the Devin adapter, aligned with opencode/ and junie/.
		//
		// The $0 prices and the "(Gratis)" mark hold only while Cognition
		// includes the SWE family in the plan at no extra cost: SWE-2 Flash
		// on the Free plan, and SWE-2, SWE-2.1 and SWE-2 Flash on Pro, Max
		// and Teams. When the family stops being free, these entries must
		// carry the real price and lose the mark. Frontier models outside
		// the family are passed with --model and get no entry until needed.
		{
			ID:                  "devin/swe-2",
			Provider:            ProviderDevin,
			Agent:               AgentDevin,
			DisplayName:         "Devin SWE-2 (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"orchestrator", "implementer"},
			MaxContextTokens:    262000,
		},
		{
			ID:                  "devin/swe-2-1",
			Provider:            ProviderDevin,
			Agent:               AgentDevin,
			DisplayName:         "Devin SWE-2.1 (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"orchestrator", "reviewer"},
			MaxContextTokens:    262000,
		},
		{
			ID:                  "devin/swe-2-flash",
			Provider:            ProviderDevin,
			Agent:               AgentDevin,
			DisplayName:         "Devin SWE-2 Flash (Gratis)",
			InputCostPerMToken:  0.00,
			OutputCostPerMToken: 0.00,
			RecommendedRoles:    []string{"implementer", "reviewer"},
			MaxContextTokens:    262000,
		},
	}
}
