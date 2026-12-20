package run_flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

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
	SaveContextManifest(ctx context.Context, pkg *ContextPackage) (state.ArtifactRef, error)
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
	Ref     *state.ArtifactRef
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
func ContextManifestOf(ctx context.Context, registry *state.ArtifactResolverRegistry, step *orchestration.StepRecord) (*ContextPackage, error) {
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
		return nil, fmt.Errorf("%w: decode manifest %s: %w", state.ErrArtifactCorrupt, step.PackageID, err)
	}
	if pkg.PackageID != step.PackageID || pkg.PromptHash != step.PromptHash {
		return nil, fmt.Errorf("%w: manifest %s does not match the seal of step %s", state.ErrArtifactCorrupt, step.PackageID, step.StepID)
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
func applyPackageBudget(parts promptParts, limit *int, counter *state.HeuristicCounter) (promptParts, []string, error) {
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
	counter := state.NewHeuristicCounter()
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
	packageID, err := pkg.CanonicalID()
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
	counter := state.NewHeuristicCounter()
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
