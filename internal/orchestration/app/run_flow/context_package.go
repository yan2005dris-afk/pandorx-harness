package run_flow

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// ContextPackageSchema is the versioned envelope of one provider call's
// context (ADR 0034 §1). A v1 reader ignores unknown fields.
const ContextPackageSchema = "pandorx.context_package/v1"

// CounterID identifies the estimator and is part of package identity.
const CounterID = "heuristic/v1"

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
	Schema      string            `json:"schema"`
	PackageID   string            `json:"package_id"`
	PromptHash  string            `json:"prompt_hash"`
	Producer    PackageProducer   `json:"producer"`
	Counter     string            `json:"counter"`
	Blocks      []ContextBlock    `json:"blocks"`
	Variables   []ContextVariable `json:"variables,omitempty"`
	PromptBytes int               `json:"prompt_bytes"`
	Warnings    []string          `json:"warnings,omitempty"`
	Degraded    bool              `json:"degraded"`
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
	ID       string      `json:"id"`
	Kind     string      `json:"kind"`
	Channel  string      `json:"channel"`
	Position int         `json:"position"`
	Source   BlockSource `json:"source"`
	Tokens   int         `json:"tokens"`
	Hash     string      `json:"hash"`
	Bytes    int         `json:"bytes"`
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
// and then discarded.
type promptPart struct {
	kind, channel, text string
	source              BlockSource
}

// promptParts is the ordered list of blocks of one call. Empty pieces are not
// blocks, so joining reproduces the existing concatenation exactly.
type promptParts []promptPart

func (p *promptParts) add(kind, text string, source BlockSource) {
	if text != "" {
		*p = append(*p, promptPart{kind: kind, channel: BlockChannelPrompt, text: text, source: source})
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
func freezePackage(lineage *orchestration.Lineage, ref *orchestration.ProviderRef, role, stepID, parentStepID string, parts promptParts, vars map[string]string) (*ContextPackage, error) {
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
	pkg, err := assembleContextPackage(producer, parts, vars)
	if err != nil {
		return nil, fmt.Errorf("%s: context package: %w", role, err)
	}
	return pkg, nil
}

// assembleContextPackage hashes and counts each block, joins the prompt bytes,
// attributes the variables and computes package_id and prompt_hash. It fails
// closed when the manifest does not explain its own prompt.
func assembleContextPackage(producer PackageProducer, parts promptParts, vars map[string]string) (*ContextPackage, error) {
	counter := contextmgmt.NewHeuristicCounter()
	pkg := &ContextPackage{Schema: ContextPackageSchema, Producer: producer, Counter: CounterID}
	positions := make(map[string]int)
	for _, part := range parts {
		pkg.Blocks = append(pkg.Blocks, ContextBlock{
			ID:       fmt.Sprintf("b%02d", len(pkg.Blocks)+1),
			Kind:     part.kind,
			Channel:  part.channel,
			Position: positions[part.channel],
			Source:   part.source,
			Tokens:   counter.CountTokens(part.text),
			Hash:     contentHash(part.text),
			Bytes:    len(part.text),
		})
		positions[part.channel]++
	}
	prompt := parts.join()
	pkg.PromptHash = contentHash(prompt)
	pkg.Variables = attributeVariables(vars, parts, pkg, prompt)
	pkg.PromptBytes = len(prompt)
	packageID, err := pkg.canonicalID()
	if err != nil {
		return nil, err
	}
	pkg.PackageID = packageID
	if err := pkg.Validate(prompt); err != nil {
		return nil, err
	}
	return pkg, nil
}

// attributeVariables records each variable once, attributed to the first block
// that carries its value. An empty value is empty, a value the template never
// rendered is unused, and a placeholder left literal is unresolved and
// degrades the package (ADR 0034 §4).
func attributeVariables(vars map[string]string, parts promptParts, pkg *ContextPackage, prompt string) []ContextVariable {
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	counter := contextmgmt.NewHeuristicCounter()
	out := make([]ContextVariable, 0, len(names))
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
	return out
}

func variableMode(name string) string {
	switch name {
	case "previous_output":
		return "reference"
	case "previous_diff":
		return "diff"
	case "reviewer_findings":
		return "findings"
	case "plan_output":
		return "plan"
	default:
		return "text"
	}
}

// Validate checks the schema, the reconstruction invariant (prompt_hash over
// prompt), the global precedence order, block and variable uniqueness, and
// that package_id is the canonical hash of the content.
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
	for _, name := range []string{"package_id", "warnings", "degraded"} {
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

// MatchesPrompt reports whether the frozen package describes these prompt
// bytes.
func (p *ContextPackage) MatchesPrompt(prompt string) bool {
	return p != nil && p.PromptHash == contentHash(prompt)
}
