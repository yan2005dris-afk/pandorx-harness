package run_flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// ContextPackageSchema is the versioned envelope of one provider call's
// context (ADR 0034 §1). A v1 reader ignores unknown fields.
const ContextPackageSchema = "pandorx.context_package/v1"

// ContextManifestOwner is the artifact owner of the persisted manifests.
const ContextManifestOwner = "context"

// ContextManifestMediaType is the media type of a persisted manifest: frozen
// metadata (ids, hashes, lengths and counts), never the prompt or its blocks.
const ContextManifestMediaType = "application/vnd.pandorx.context_package.v1+json"

// ErrContextManifestMissing reports a step that has no persisted manifest to
// read: a legacy step predates it and stays valid.
var ErrContextManifestMissing = errors.New("run_flow: context manifest missing")

// ContextManifestStore persists the frozen manifest of a provider call and
// returns the opaque reference identifying the stored bytes. It is an
// optional capability of a LineageSink.
type ContextManifestStore interface {
	SaveContextManifest(ctx context.Context, pkg *ContextPackage) (sdomain.ArtifactRef, error)
}

// CounterID identifies the estimator and is part of package identity.
const CounterID = "heuristic/v1"

// Budget ids and window sources: each token has one purpose (ADR 0034 §5,
// ADR 0045 D5).
const (
	BudgetMemoryRecall   = "memory.recall"
	BudgetMemoryTotal    = "memory.total"
	BudgetKnowledgeTotal = "knowledge.total"
	BudgetPackageTotal   = "package.total"
)

var ErrContextPackageOverBudget = errors.New("run_flow: context package over budget")

// ContextPackageOverBudgetError names the blocks and the excess.
type ContextPackageOverBudgetError struct {
	Budget, Required, Excess int
	Blocks                   []string
}

func (e *ContextPackageOverBudgetError) Error() string {
	return fmt.Sprintf("run_flow: context package over budget: blocks [%s] need %d tokens, budget %d, excess %d",
		strings.Join(e.Blocks, ", "), e.Required, e.Budget, e.Excess)
}

// Unwrap makes errors.Is(err, ErrContextPackageOverBudget) hold.
func (e *ContextPackageOverBudgetError) Unwrap() error { return ErrContextPackageOverBudget }

// Block channels: prompt blocks concatenate to the prompt, messages blocks are
// replayed history turns, and a session block is the provider's opaque id.
const (
	BlockChannelPrompt   = "prompt"
	BlockChannelMessages = "messages"
	BlockChannelSession  = "session"
)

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

// promptPart is one block before it is frozen: its text is hashed and counted
// and then discarded. budgets and truncation are what the producer reported
// about its own injection cap.
type promptPart struct {
	kind, channel, text string
	source              BlockSource
	budgets             []ContextBudgetUsage
	truncation          *BlockTruncation
}

// promptParts is the ordered list of blocks of one call. Empty pieces are not
// blocks, so joining reproduces the existing concatenation exactly.
type promptParts []promptPart

func (p *promptParts) add(kind, text string, source BlockSource) {
	if text != "" {
		*p = append(*p, promptPart{kind: kind, channel: BlockChannelPrompt, text: text, source: source})
	}
}

// addUsage is add with what the producer reported about its injection cap.
func (p *promptParts) addUsage(kind, text string, source BlockSource, budgets []ContextBudgetUsage) {
	p.add(kind, text, source)
	if len(budgets) > 0 {
		(*p)[len(*p)-1].budgets = budgets
	}
}

// join concatenates the prompt-channel blocks with the separator the live path
// already uses; messages and session blocks never enter the prompt.
func (p promptParts) join() string {
	texts := make([]string, 0, len(p))
	for _, part := range p {
		if part.channel == BlockChannelPrompt {
			texts = append(texts, part.text)
		}
	}
	return strings.Join(texts, "\n\n")
}

// flowRefOf reads the A39 pin of the lineage; a legacy lineage without a pin
// yields no flow reference instead of an invented identity.
func flowRefOf(lineage *orchestration.Lineage) *FlowRef {
	if lineage == nil || lineage.FlowName == "" || lineage.FlowHash == "" {
		return nil
	}
	return &FlowRef{
		FlowIdentity: orchestration.FlowIdentity{Schema: lineage.FlowSchema, Name: lineage.FlowName, Version: lineage.FlowVersion},
		Hash:         lineage.FlowHash,
	}
}

func stepTemplateSource(lineage *orchestration.Lineage, stepName string) BlockSource {
	origin := "flow:"
	if lineage != nil {
		origin += lineage.FlowName
	}
	return BlockSource{Owner: "run_flow", Ref: "StepSpec.PromptTemplate", Origin: origin + "/" + stepName, Flow: flowRefOf(lineage)}
}

func localSource(ref string) BlockSource { return BlockSource{Owner: "run_flow", Ref: ref} }

// memorySource points at the recall pre-hook and carries the ids the lineage
// recorded, never the memory text (ADR 0045 D2).
func memorySource(lineage *orchestration.Lineage) BlockSource {
	source := BlockSource{Owner: "recall", Ref: "RecallContextProvider"}
	if lineage == nil {
		return source
	}
	source.Origin = "lineage:" + lineage.ID + "/memory-recall"
	for i := len(lineage.MemoryRecallEvents) - 1; i >= 0; i-- {
		if ids := lineage.MemoryRecallEvents[i].IDs; len(ids) > 0 {
			source.MemoryIDs = append([]string(nil), ids...)
			break
		}
	}
	return source
}

// freezePackage assembles, validates and freezes the package of one call
// before dispatch. The same inputs produce the same package_id and
// prompt_hash, so a retry of the attempt reuses them (ADR 0045 D1).
// unresolved names the unknown placeholders the compatibility mode left
// literal; they are recorded as unresolved_unknown and degrade the package.
//
// It returns the package and the exact prompt it describes: the join of the
// blocks that survived the budget, which is what the caller must send.
func freezePackage(lineage *orchestration.Lineage, ref *orchestration.ProviderRef, role, stepID, parentStepID string, parts promptParts, vars map[string]string, unresolved []string, window ContextWindow) (*ContextPackage, string, error) {
	producer := PackageProducer{Surface: "flow", Role: role, StepID: stepID, ParentStepID: parentStepID, Flow: flowRefOf(lineage)}
	if lineage != nil {
		producer.LineageID = lineage.ID
		producer.ExecutionRunID = lineage.ExecutionRunID
		if lineage.FrozenTask != nil {
			producer.TaskRevisionHash = lineage.FrozenTask.PlanHash
		}
	}
	if ref != nil {
		producer.Provider, producer.Model = ref.Provider, ref.Model
	}
	pkg, prompt, err := assembleContextPackage(producer, parts, vars, unresolved, window)
	if err != nil {
		return nil, "", fmt.Errorf("%s: context package: %w", role, err)
	}
	return pkg, prompt, nil
}

// frozenCall is the manifest of one provider call, the exact prompt it
// describes and the reference it was persisted under (nil without a store).
type frozenCall struct {
	Package *ContextPackage
	Prompt  string
	Ref     *sdomain.ArtifactRef
}

// freezeCall freezes the manifest of one call and persists it by reference
// when the sink owns a manifest store. Persisting is part of freezing: a step
// never records a manifest reference it did not store.
func freezeCall(ctx context.Context, sink LineageSink, lineage *orchestration.Lineage, ref *orchestration.ProviderRef, role, stepID, parentStepID string, parts promptParts, vars map[string]string, unresolved []string, window ContextWindow) (*frozenCall, error) {
	pkg, prompt, err := freezePackage(lineage, ref, role, stepID, parentStepID, parts, vars, unresolved, window)
	if err != nil {
		return nil, err
	}
	call := &frozenCall{Package: pkg, Prompt: prompt}
	store, ok := sink.(ContextManifestStore)
	if !ok || store == nil {
		return call, nil
	}
	stored, err := store.SaveContextManifest(ctx, pkg)
	if err != nil {
		return nil, fmt.Errorf("%s: persist context manifest %s: %w", role, pkg.PackageID, err)
	}
	call.Ref = &stored
	return call, nil
}

// ContextManifestOf reads the manifest a step ran with and checks it against
// the step seal: same package id and same prompt hash. Absence is a typed
// error, never an empty manifest.
func ContextManifestOf(ctx context.Context, registry *sdomain.ArtifactResolverRegistry, step *orchestration.StepRecord) (*ContextPackage, error) {
	if step == nil {
		return nil, fmt.Errorf("%w: nil step", ErrContextManifestMissing)
	}
	if step.PackageRef == nil {
		return nil, fmt.Errorf("%w: step %q has no manifest reference", ErrContextManifestMissing, step.StepID)
	}
	if registry == nil {
		return nil, fmt.Errorf("%w: no artifact registry for step %q", ErrContextManifestMissing, step.StepID)
	}
	content, err := registry.Resolve(ctx, *step.PackageRef)
	if err != nil {
		return nil, err
	}
	var pkg ContextPackage
	if err := json.Unmarshal(content, &pkg); err != nil {
		return nil, fmt.Errorf("%w: decode manifest %s: %w", sdomain.ErrArtifactCorrupt, step.PackageID, err)
	}
	if pkg.PackageID != step.PackageID || pkg.PromptHash != step.PromptHash {
		return nil, fmt.Errorf("%w: manifest %s does not match the seal of step %s", sdomain.ErrArtifactCorrupt, step.PackageID, step.StepID)
	}
	return &pkg, nil
}

// windowBudget is what the window leaves for the package after the output
// reserve and the safety margin (ADR 0045 D5).
func windowBudget(maxTokens int) int {
	return max(maxTokens-min(8192, maxTokens/4)-min(1024, maxTokens/16), 0)
}

// contextWindowFor resolves the window of the step's own model (ADR 0045 D5).
func (r RunFlowRequest) contextWindowFor(model string) ContextWindow {
	maxTokens := r.ModelContextWindows[model]
	if maxTokens <= 0 {
		return ContextWindow{Source: "unknown"}
	}
	budget := windowBudget(maxTokens)
	return ContextWindow{MaxTokens: maxTokens, Source: "catalog", PackageBudget: &budget}
}

// budgetPlan is the one plan: producer injection caps plus the package total.
func budgetPlan(window ContextWindow) []BudgetEntry {
	plan := []BudgetEntry{
		{ID: BudgetMemoryRecall, Kind: "injection", Limit: MemoryRecallBudgetTokens, Unit: "tokens", Scope: "per_package", AppliedAt: "recall.memory", Origin: "policy"},
		{ID: BudgetMemoryTotal, Kind: "injection", Limit: MemoryTotalBudgetTokens, Unit: "tokens", Scope: "per_package", AppliedAt: "recall.total", Origin: "policy"},
		{ID: BudgetKnowledgeTotal, Kind: "injection", Limit: KnowledgeTotalBudgetTokens, Unit: "tokens", Scope: "per_package", AppliedAt: "docretriever.knowledge", Origin: "policy"},
	}
	if window.PackageBudget != nil {
		plan = append(plan, BudgetEntry{ID: BudgetPackageTotal, Kind: "package", Limit: *window.PackageBudget, Unit: "tokens", Scope: "per_call", AppliedAt: "package.assemble", Origin: "catalog"})
	}
	return plan
}

// dropOrder is the declared discard order of ADR 0034 §5. Required blocks
// (step_template, role_mandate, task) never appear here.
var dropOrder = []string{"technical_knowledge", "memory", "plan_reference", "verification_evidence", "history"}

// applyPackageBudget drops optional blocks in the declared order.
func applyPackageBudget(parts promptParts, limit *int, counter *contextmgmt.HeuristicCounter) (promptParts, []string, error) {
	if limit == nil {
		return parts, nil, nil
	}
	var dropped []string
	for counter.CountTokens(parts.join()) > *limit {
		index := -1
		for _, kind := range dropOrder {
			for i, part := range parts {
				if part.kind == kind {
					index = i
					break
				}
			}
			if index >= 0 {
				break
			}
		}
		if index < 0 {
			kinds := make([]string, 0, len(parts))
			for _, part := range parts {
				kinds = append(kinds, part.kind)
			}
			required := counter.CountTokens(parts.join())
			return parts, dropped, &ContextPackageOverBudgetError{Budget: *limit, Required: required, Excess: required - *limit, Blocks: kinds}
		}
		part := parts[index]
		parts = append(parts[:index:index], parts[index+1:]...)
		dropped = append(dropped, part.kind+":"+contentHash(part.text))
	}
	return parts, dropped, nil
}

// assembleContextPackage hashes and counts each block, joins the prompt,
// attributes the variables and computes package_id and prompt_hash. It fails
// closed when the manifest does not explain its own prompt, and when the
// required blocks alone do not fit the model window (ADR 0045 D5).
//
// It returns the package and the prompt it explains: the join after the
// budget dropped what it declared, so the bytes hashed are the bytes sent.
func assembleContextPackage(producer PackageProducer, parts promptParts, vars map[string]string, unresolved []string, window ContextWindow) (*ContextPackage, string, error) {
	counter := contextmgmt.NewHeuristicCounter()
	pkg := &ContextPackage{Schema: ContextPackageSchema, Producer: producer, Counter: CounterID, Window: &window, BudgetPlan: budgetPlan(window)}
	var dropped []string
	var err error
	if parts, dropped, err = applyPackageBudget(parts, window.PackageBudget, counter); err != nil {
		return nil, "", err
	}
	prompt := parts.join()
	positions := make(map[string]int)
	for _, part := range parts {
		tokens := counter.CountTokens(part.text)
		pkg.Blocks = append(pkg.Blocks, ContextBlock{
			ID:         fmt.Sprintf("b%02d", len(pkg.Blocks)+1),
			Kind:       part.kind,
			Channel:    part.channel,
			Position:   positions[part.channel],
			Source:     part.source,
			Tokens:     tokens,
			Budgets:    blockCharges(part, tokens),
			Truncation: blockTruncation(part),
			Hash:       contentHash(part.text),
			Bytes:      len(part.text),
		})
		positions[part.channel]++
	}
	total := counter.CountTokens(prompt)
	pkg.PromptHash = contentHash(prompt)
	pkg.Variables = attributeVariables(vars, unresolved, parts, pkg, prompt)
	pkg.PromptBytes = len(prompt)
	pkg.Totals = &PackageTotals{EstimatedTokens: total, PackageBudget: window.PackageBudget, Dropped: dropped}
	packageID, err := pkg.canonicalID()
	if err != nil {
		return nil, "", err
	}
	pkg.PackageID = packageID
	if err := pkg.Validate(prompt); err != nil {
		return nil, "", err
	}
	return pkg, prompt, nil
}

// blockCharges records the producer's caps.
func blockCharges(part promptPart, tokens int) []BudgetCharge {
	charges := make([]BudgetCharge, 0, len(part.budgets))
	for _, usage := range part.budgets {
		used := min(usage.Used, usage.Limit)
		charges = append(charges, BudgetCharge{ID: usage.ID, Used: used, Remaining: usage.Limit - used})
	}
	if len(charges) == 0 && part.kind == "memory" {
		used := min(tokens, MemoryTotalBudgetTokens)
		charges = append(charges, BudgetCharge{ID: BudgetMemoryTotal, Used: used, Remaining: MemoryTotalBudgetTokens - used})
	}
	return charges
}

// blockTruncation copies the producer's declared truncation.
func blockTruncation(part promptPart) *BlockTruncation {
	if part.truncation != nil {
		return part.truncation
	}
	for _, usage := range part.budgets {
		if usage.Truncated {
			return &BlockTruncation{Policy: "section_boundary", Marker: usage.Marker, DroppedTokens: usage.DroppedTokens}
		}
	}
	return nil
}

// attributeVariables records each variable once, attributed to the first block
// that carries its value. An empty value is empty, a value the template never
// rendered is unused, and a placeholder left literal is unresolved and
// degrades the package (ADR 0034 §4). Unknown placeholders left by the
// compatibility mode are recorded as unresolved_unknown.
func attributeVariables(vars map[string]string, unresolved []string, parts promptParts, pkg *ContextPackage, prompt string) []ContextVariable {
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	counter := contextmgmt.NewHeuristicCounter()
	out := make([]ContextVariable, 0, len(names)+len(unresolved))
	for _, name := range names {
		value := vars[name]
		variable := ContextVariable{Name: name, Mode: variableMode(name), Hash: contentHash(value), Bytes: len(value), Tokens: counter.CountTokens(value)}
		switch {
		case strings.TrimSpace(value) == "":
			variable.State = "empty"
		default:
			variable.State = "unused"
			for i, part := range parts {
				if part.channel == BlockChannelPrompt && strings.Contains(part.text, value) {
					variable.State, variable.CountedIn = "resolved", pkg.Blocks[i].ID
					break
				}
			}
			if variable.State == "unused" && strings.Contains(prompt, "{{"+name+"}}") {
				variable.State = "unresolved"
				pkg.Warnings = append(pkg.Warnings, "unresolved placeholder: "+name)
				pkg.Degraded = true
			}
		}
		out = append(out, variable)
	}
	for _, name := range unresolved {
		literal := "{{" + name + "}}"
		out = append(out, ContextVariable{
			Name:   name,
			Mode:   variableMode(name),
			State:  "unresolved_unknown",
			Hash:   contentHash(literal),
			Bytes:  len(literal),
			Tokens: counter.CountTokens(literal),
		})
		pkg.Warnings = append(pkg.Warnings, "unresolved unknown placeholder: "+name)
		pkg.Degraded = true
	}
	return out
}

func variableMode(name string) string {
	if spec, ok := orchestration.LookupTemplateVariable(name); ok {
		return string(spec.Mode)
	}
	return string(orchestration.TemplateVariableText)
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
		counter := contextmgmt.NewHeuristicCounter()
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
	packageID, err := p.canonicalID()
	if err != nil {
		return err
	}
	if packageID != p.PackageID {
		return fmt.Errorf("context package: package_id %q is not the canonical hash of the content", p.PackageID)
	}
	return nil
}

// canonicalID is the SHA-256 of the canonical JSON with the volatile fields
// removed (ADR 0034 §1): identical inputs produce the same id.
func (p *ContextPackage) canonicalID() (string, error) {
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
func contentHash(text string) string { return "sha256:" + governance.HashString(text) }

// HashPrompt is the versioned hash of exact prompt bytes, the same encoding a
// manifest's prompt_hash uses.
func HashPrompt(prompt string) string { return contentHash(prompt) }

// MatchesPrompt reports whether the frozen package describes these prompt
// bytes.
func (p *ContextPackage) MatchesPrompt(prompt string) bool {
	return p != nil && p.PromptHash == contentHash(prompt)
}

// recordReported keeps the provider's own counts for audit. It is volatile
// and never governs the budget application (ADR 0034 §5).
func (p *ContextPackage) recordReported(resp ProviderResponse) {
	if p != nil {
		p.Reported = &ReportedUsage{TokensIn: resp.TokensIn, TokensOut: resp.TokensOut}
	}
}
