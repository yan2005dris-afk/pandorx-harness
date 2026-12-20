package provider

import (
	"encoding/json"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/config"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// ContextPackageSchema is the versioned envelope of one provider call's
// context (ADR 0034 §1). A v1 reader ignores unknown fields.
const ContextPackageSchema = "pandorx.context_package/v1"

// ContextPackage is the frozen metadata of one provider call (ADR 0034 §1,
// ADR 0045 D1): ids, hashes, lengths and counts, never block content.
type ContextPackage struct {
	Schema     string            `json:"schema"`
	PackageID  string            `json:"package_id"`
	PromptHash string            `json:"prompt_hash"`
	Producer   PackageProducer   `json:"producer"`
	Counter    string            `json:"counter"`
	Window     *ContextWindow    `json:"window,omitempty"`
	BudgetPlan []BudgetEntry     `json:"budget_plan,omitempty"`
	Blocks     []ContextBlock    `json:"blocks"`
	Variables  []ContextVariable `json:"variables,omitempty"`
	Totals     *PackageTotals    `json:"totals,omitempty"`
	// Reported holds provider counts after the call: volatile, never enforced.
	Reported    *ReportedUsage `json:"reported,omitempty"`
	PromptBytes int            `json:"prompt_bytes"`
	Warnings    []string       `json:"warnings,omitempty"`
	Degraded    bool           `json:"degraded"`
}

// ContextWindow is the window of the model that runs the call (ADR 0045 D5).
type ContextWindow struct {
	MaxTokens     int    `json:"max_tokens"`
	Source        string `json:"source"`
	PackageBudget *int   `json:"package_budget"`
}

// BudgetEntry is one named purpose of the budget plan (ADR 0034 §5).
type BudgetEntry struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Limit     int    `json:"limit"`
	Unit      string `json:"unit"`
	Scope     string `json:"scope"`
	AppliedAt string `json:"applied_at"`
	Origin    string `json:"origin"`
}

type BudgetCharge struct {
	ID        string `json:"id"`
	Used      int    `json:"used"`
	Remaining int    `json:"remaining"`
}

// BlockTruncation declares a cut block: policy, visible marker, dropped tokens.
type BlockTruncation struct {
	Policy        string `json:"policy"`
	Marker        string `json:"marker"`
	DroppedTokens int    `json:"dropped_tokens"`
}

type PackageTotals struct {
	EstimatedTokens int      `json:"estimated_tokens"`
	PackageBudget   *int     `json:"package_budget"`
	Dropped         []string `json:"dropped,omitempty"`
}

type ReportedUsage struct {
	TokensIn  int `json:"tokens_in,omitempty"`
	TokensOut int `json:"tokens_out,omitempty"`
}

// PackageProducer names who assembled the package. Execution fields stay
// opaque and nullable until A36.1 (ADR 0034 §9).
type PackageProducer struct {
	Surface          string   `json:"surface"`
	Role             string   `json:"role"`
	StepID           string   `json:"step_id"`
	ParentStepID     string   `json:"parent_step_id,omitempty"`
	LineageID        string   `json:"lineage_id"`
	ExecutionRunID   string   `json:"execution_run_id,omitempty"`
	TaskRevisionHash string   `json:"task_revision_hash,omitempty"`
	Provider         string   `json:"provider"`
	Model            string   `json:"model"`
	Flow             *FlowRef `json:"flow,omitempty"`
}

// FlowRef is the pinned template identity of A39 (ADR 0043 D1).
type FlowRef struct {
	orchestration.FlowIdentity
	Hash string `json:"hash"`
}

// ContextBlock is one ordered piece of context; Source is its only origin.
type ContextBlock struct {
	ID         string           `json:"id"`
	Kind       string           `json:"kind"`
	Channel    string           `json:"channel"`
	Position   int              `json:"position"`
	Source     BlockSource      `json:"source"`
	Tokens     int              `json:"tokens"`
	Budgets    []BudgetCharge   `json:"budgets,omitempty"`
	Truncation *BlockTruncation `json:"truncation,omitempty"`
	Hash       string           `json:"hash"`
	Bytes      int              `json:"bytes"`
}

// BlockSource is provenance by reference: Flow is the A39 identity of a
// template block, Turn* the A37 identity of a history turn and MemoryIDs the
// recall ids of a memory block (ADR 0045 D2).
type BlockSource struct {
	Owner     string   `json:"owner"`
	Ref       string   `json:"ref"`
	Origin    string   `json:"origin,omitempty"`
	Flow      *FlowRef `json:"flow,omitempty"`
	TurnID    string   `json:"turn_id,omitempty"`
	TurnRole  string   `json:"turn_role,omitempty"`
	TurnSeq   int      `json:"turn_sequence,omitempty"`
	TurnHash  string   `json:"turn_hash,omitempty"`
	MemoryIDs []string `json:"memory_ids,omitempty"`
}

// ContextVariable is the provenance of one variable attributed to the single
// block that carries it (ADR 0034 §2). State is resolved, unused, unresolved
// or empty.
type ContextVariable struct {
	Name      string `json:"name"`
	Mode      string `json:"mode"`
	State     string `json:"state"`
	Hash      string `json:"hash"`
	Bytes     int    `json:"bytes"`
	Tokens    int    `json:"tokens"`
	CountedIn string `json:"counted_in,omitempty"`
}

// contextPrecedence is the one global rank of ADR 0034 §3: every role order is
// a subsequence of it, so the rank replaces positional concatenation (M2).
var contextPrecedence = []string{
	"role_instructions", "role_mandate", "project_profile", "memory",
	"technical_knowledge", "step_template", "verification_evidence",
	"orchestrator_guidance", "plan_verification", "plan_reference",
	"capability_sentence", "history", "provider_session",
}

func precedenceRank(kind string) (int, bool) {
	for i, name := range contextPrecedence {
		if name == kind {
			return i, true
		}
	}
	return 0, false
}

// Validate checks the schema, the reconstruction invariant (prompt_hash over
// prompt), the global precedence order, block and variable uniqueness, budget
// accounting, and that package_id is the canonical hash of the content.
func (p *ContextPackage) Validate(prompt string) error {
	if p == nil {
		return fmt.Errorf("context package: nil")
	}
	if p.Schema != ContextPackageSchema {
		return fmt.Errorf("context package: schema %q, want %q", p.Schema, ContextPackageSchema)
	}
	if p.Producer.Surface == "" || p.Producer.Role == "" || p.Producer.StepID == "" || p.Producer.LineageID == "" {
		return fmt.Errorf("context package: producer needs surface, role, step_id and lineage_id")
	}
	if p.PromptHash != contentHash(prompt) {
		return fmt.Errorf("context package: prompt_hash %q does not match the prompt bytes", p.PromptHash)
	}
	seenIDs, seenSources, positions := map[string]bool{}, map[string]bool{}, map[string]int{}
	lastRank := -1
	for _, block := range p.Blocks {
		source := block.Kind + "\x00" + block.Source.Ref
		switch {
		case block.ID == "" || block.Kind == "":
			return fmt.Errorf("context package: block needs id and kind")
		case seenIDs[block.ID]:
			return fmt.Errorf("context package: duplicate block id %q", block.ID)
		case seenSources[source]:
			return fmt.Errorf("context package: duplicate source %q for kind %q", block.Source.Ref, block.Kind)
		case block.Position != positions[block.Channel]:
			return fmt.Errorf("context package: block %q position %d, want %d", block.ID, block.Position, positions[block.Channel])
		}
		seenIDs[block.ID], seenSources[source] = true, true
		positions[block.Channel]++
		if rank, known := precedenceRank(block.Kind); known {
			if rank < lastRank {
				return fmt.Errorf("context package: block %q kind %q is out of the global precedence", block.ID, block.Kind)
			}
			lastRank = rank
		}
	}
	limits := map[string]int{}
	for _, budget := range p.BudgetPlan {
		if budget.ID == "" || budget.Limit < 0 || limits[budget.ID] != 0 {
			return fmt.Errorf("context package: invalid budget %q", budget.ID)
		}
		limits[budget.ID] = budget.Limit
	}
	for _, block := range p.Blocks {
		for _, charge := range block.Budgets {
			limit := limits[charge.ID]
			if limit == 0 || charge.Used < 0 || charge.Used > limit || charge.Remaining != limit-charge.Used {
				return fmt.Errorf("context package: block %q has an invalid charge on %q", block.ID, charge.ID)
			}
		}
	}
	if p.Totals != nil {
		counter := state.NewHeuristicCounter()
		if p.Totals.EstimatedTokens != counter.CountTokens(prompt) || (p.Totals.PackageBudget != nil && p.Totals.EstimatedTokens > *p.Totals.PackageBudget) {
			return fmt.Errorf("context package: totals do not match the prompt")
		}
	}
	seenVars := map[string]bool{}
	for _, variable := range p.Variables {
		switch {
		case seenVars[variable.Name]:
			return fmt.Errorf("context package: duplicate variable %q", variable.Name)
		case variable.CountedIn != "" && !seenIDs[variable.CountedIn]:
			return fmt.Errorf("context package: variable %q counted in unknown block %q", variable.Name, variable.CountedIn)
		case variable.State == "resolved" && variable.CountedIn == "":
			return fmt.Errorf("context package: resolved variable %q has no counted_in", variable.Name)
		}
		seenVars[variable.Name] = true
	}
	packageID, err := p.CanonicalID()
	if err != nil {
		return err
	}
	if packageID != p.PackageID {
		return fmt.Errorf("context package: package_id %q is not the canonical hash of the content", p.PackageID)
	}
	return nil
}

// CanonicalID is the SHA-256 of the canonical JSON with the volatile fields
// removed (ADR 0034 §1): identical inputs produce the same id.
func (p *ContextPackage) CanonicalID() (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("context package: encode: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", fmt.Errorf("context package: decode: %w", err)
	}
	for _, name := range []string{"package_id", "warnings", "degraded", "reported"} {
		delete(fields, name)
	}
	canonical, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("context package: encode canonical: %w", err)
	}
	return contentHash(string(canonical)), nil
}

// contentHash is the versioned SHA-256 every hash in the package uses.
func contentHash(text string) string { return "sha256:" + config.HashString(text) }

// HashPrompt is the versioned hash of exact prompt bytes, the same encoding a
// manifest's prompt_hash uses.
func HashPrompt(prompt string) string { return contentHash(prompt) }

// MatchesPrompt reports whether the frozen package describes these prompt
// bytes.
func (p *ContextPackage) MatchesPrompt(prompt string) bool {
	return p != nil && p.PromptHash == contentHash(prompt)
}

// RecordReported keeps the provider's own counts for audit. It is volatile
// and never governs the budget application (ADR 0034 §5).
func RecordReported(p *ContextPackage, resp ProviderResponse) {
	if p != nil {
		p.Reported = &ReportedUsage{TokensIn: resp.TokensIn, TokensOut: resp.TokensOut}
	}
}
