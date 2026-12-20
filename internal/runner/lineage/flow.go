package lineage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// FlowSchemaV1 is the flow template schema this binary understands. A spec
// without a schema is a legacy, unversioned template (ADR 0043 D1).
const FlowSchemaV1 = "pandorx.flow/v1"

// FlowHashVersion identifies the canonical encoding used by CanonicalHash.
// Changing the fields or their meaning must bump it.
const FlowHashVersion = "pandorx.flow.hash/v2"

// flowVersionPattern is the safe token a published version may use. It follows
// the capability identity convention: no spaces, no path separators.
var flowVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// ProviderRef is a named binding from a Role to a concrete (provider, model)
// pair. Multiple steps in a flow may share the same ProviderRef via Name.
type ProviderRef struct {
	Name      string `yaml:"name" json:"name"`
	Provider  string `yaml:"provider" json:"provider"`
	Model     string `yaml:"model" json:"model"`
	ProfileID string `yaml:"profile,omitempty" json:"profile,omitempty"`
}

// StepSpec is one node in a flow's directed graph. The v0.1 flow is
// linear: steps execute in declaration order. A future v0.2 may add
// branching on DependsOn.
//
// When Role is "reviewer" the step must declare one or more Lenses; those
// lenses become the SelectedLenses the lineage tracks. A PDD flow may include
// one planner step after the orchestrator and before any implementer. Legacy
// flows without a planner remain valid.
type StepSpec struct {
	Name           string            `yaml:"name" json:"name"`
	Role           string            `yaml:"role" json:"role"`
	ProviderRef    string            `yaml:"provider_ref" json:"provider_ref"`
	PromptTemplate string            `yaml:"prompt_template" json:"prompt_template"`
	Lenses         []string          `yaml:"lenses,omitempty" json:"lenses,omitempty"`
	DependsOn      []string          `yaml:"depends_on,omitempty" json:"depends_on,omitempty"`
	Vars           map[string]string `yaml:"vars,omitempty" json:"vars,omitempty"`
}

// FlowSpec is the parsed YAML representation of a flow.
type FlowSpec struct {
	// Schema and Version declare the identity of the template (ADR 0043 D1).
	// Both are optional: a legacy spec without them still loads. A version
	// never exists without a schema.
	Schema      string  `yaml:"schema,omitempty" json:"schema,omitempty"`
	Version     string  `yaml:"version,omitempty" json:"version,omitempty"`
	Name        string  `yaml:"name" json:"name"`
	Description string  `yaml:"description,omitempty" json:"description,omitempty"`
	MaxTokens   int     `yaml:"max_tokens,omitempty" json:"max_tokens,omitempty"`
	MaxCostUSD  float64 `yaml:"max_cost_usd,omitempty" json:"max_cost_usd,omitempty"`
	// MaxTurns caps the sealed steps of the execution (ADR 0046 D6). Zero
	// disables the cap, like the token and cost limits.
	MaxTurns int `yaml:"max_turns,omitempty" json:"max_turns,omitempty"`
	// Profiles is the explicit domain-profile override (`profile:` in the
	// YAML). It wins over autodetection; several are allowed (monorepo).
	Profiles  []string      `yaml:"profile,omitempty" json:"profile,omitempty"`
	Providers []ProviderRef `yaml:"providers" json:"providers"`
	Steps     []StepSpec    `yaml:"steps" json:"steps"`
	// ReviewPlan, when true, runs a single-pass QA review on each planner
	// draft before presenting it for human approval. It requires a planner
	// step and at least one reviewer step. Default is false.
	ReviewPlan bool `yaml:"review_plan,omitempty" json:"review_plan,omitempty"`
}

// Validate enforces the v0.1 invariants:
//
//   - Name non-empty, at least one step
//   - exactly one Orchestrator step (no deps)
//   - exactly one Implementer step (depends on orchestrator)
//   - zero or one Planner step; when present it follows the Orchestrator and
//     precedes every Implementer
//   - zero or more Reviewer steps; if any exist, at least one Implementer
//     must precede them in declaration order
//   - all ProviderRefs referenced by steps are declared
//   - reviewer steps must declare one or more lenses; every lens must be
//     valid; the union of lenses across reviewer steps is the lineage's
//     SelectedLenses
//   - duplicate lens names within a single reviewer step are rejected
func (f *FlowSpec) Validate() error {
	if f.Name == "" {
		return fmt.Errorf("flow: name is required")
	}
	if err := f.validateTemplateIdentity(); err != nil {
		return err
	}
	if f.MaxTokens < 0 {
		return fmt.Errorf("flow %q: max_tokens must be non-negative, got %d", f.Name, f.MaxTokens)
	}
	if f.MaxCostUSD < 0 {
		return fmt.Errorf("flow %q: max_cost_usd must be non-negative, got %v", f.Name, f.MaxCostUSD)
	}
	if f.MaxTurns < 0 {
		return fmt.Errorf("flow %q: max_turns must be non-negative, got %d", f.Name, f.MaxTurns)
	}
	if len(f.Steps) == 0 {
		return fmt.Errorf("flow %q: at least one step is required", f.Name)
	}

	providersByName := make(map[string]ProviderRef, len(f.Providers))
	for _, p := range f.Providers {
		if p.Name == "" {
			return fmt.Errorf("flow %q: provider ref missing name", f.Name)
		}
		if _, dup := providersByName[p.Name]; dup {
			return fmt.Errorf("flow %q: duplicate provider ref %q", f.Name, p.Name)
		}
		if p.Provider == "" {
			return fmt.Errorf("flow %q: provider ref %q missing provider", f.Name, p.Name)
		}
		if p.Model == "" {
			return fmt.Errorf("flow %q: provider ref %q missing model", f.Name, p.Name)
		}
		providersByName[p.Name] = p
	}

	stepsByName := make(map[string]StepSpec, len(f.Steps))
	orchestratorCount := 0
	plannerCount := 0
	implementerCount := 0
	reviewerCount := 0
	seenOrchestrator := false
	seenImplementer := false
	seenLenses := make(map[string]struct{}) // dedup across all reviewer steps

	for i, s := range f.Steps {
		if s.Name == "" {
			return fmt.Errorf("flow %q: step %d missing name", f.Name, i)
		}
		if _, dup := stepsByName[s.Name]; dup {
			return fmt.Errorf("flow %q: duplicate step name %q", f.Name, s.Name)
		}
		role := strings.ToLower(strings.TrimSpace(s.Role))
		switch role {
		case "orchestrator":
			orchestratorCount++
			seenOrchestrator = true
			if len(s.DependsOn) != 0 {
				return fmt.Errorf("flow %q: orchestrator step %q must not depend on other steps",
					f.Name, s.Name)
			}
		case "planner":
			plannerCount++
			if !seenOrchestrator {
				return fmt.Errorf("flow %q: planner step %q must follow orchestrator", f.Name, s.Name)
			}
			if seenImplementer {
				return fmt.Errorf("flow %q: planner step %q must precede implementer", f.Name, s.Name)
			}
		case "implementer":
			implementerCount++
		case "reviewer":
			reviewerCount++
		default:
			return fmt.Errorf("flow %q: step %q has unknown role %q (valid: orchestrator|implementer|reviewer)",
				f.Name, s.Name, s.Role)
		}
		s.Role = role
		if _, ok := providersByName[s.ProviderRef]; !ok {
			return fmt.Errorf("flow %q: step %q references unknown provider_ref %q",
				f.Name, s.Name, s.ProviderRef)
		}
		if s.PromptTemplate == "" {
			return fmt.Errorf("flow %q: step %q missing prompt_template", f.Name, s.Name)
		}

		if role == "reviewer" {
			if !seenImplementer {
				return fmt.Errorf("flow %q: reviewer step %q appears before any implementer",
					f.Name, s.Name)
			}
			if len(s.Lenses) == 0 {
				return fmt.Errorf("flow %q: reviewer step %q must declare at least one lens",
					f.Name, s.Name)
			}
			stepLenses := make(map[string]struct{}, len(s.Lenses))
			for _, raw := range s.Lenses {
				l, err := ParseLens(raw)
				if err != nil {
					return fmt.Errorf("flow %q: step %q: %w", f.Name, s.Name, err)
				}
				if _, dup := stepLenses[string(l)]; dup {
					return fmt.Errorf("flow %q: step %q declares lens %q more than once",
						f.Name, s.Name, l)
				}
				stepLenses[string(l)] = struct{}{}
				if _, dup := seenLenses[string(l)]; dup {
					return fmt.Errorf("flow %q: lens %q declared by more than one reviewer step",
						f.Name, l)
				}
				seenLenses[string(l)] = struct{}{}
			}
		}

		stepsByName[s.Name] = s
		if role == "implementer" {
			seenImplementer = true
		}
	}

	for _, s := range f.Steps {
		for _, dep := range s.DependsOn {
			if _, ok := stepsByName[dep]; !ok {
				return fmt.Errorf("flow %q: step %q depends on unknown step %q",
					f.Name, s.Name, dep)
			}
		}
	}

	if orchestratorCount != 1 {
		return fmt.Errorf("flow %q: exactly one orchestrator step required, found %d",
			f.Name, orchestratorCount)
	}
	if plannerCount > 1 {
		return fmt.Errorf("flow %q: at most one planner step allowed, found %d", f.Name, plannerCount)
	}
	if implementerCount < 1 {
		return fmt.Errorf("flow %q: at least one implementer step required", f.Name)
	}
	if reviewerCount < 1 {
		return fmt.Errorf("flow %q: at least one reviewer step required (otherwise no bounded review)", f.Name)
	}

	if f.ReviewPlan {
		if plannerCount == 0 {
			return fmt.Errorf("flow %q: review_plan requires a planner step", f.Name)
		}
		if reviewerCount == 0 {
			return fmt.Errorf("flow %q: review_plan requires at least one reviewer step", f.Name)
		}
	}

	// Build the resolved lens list in deterministic order.
	lenses := make([]string, 0, len(seenLenses))
	for k := range seenLenses {
		lenses = append(lenses, k)
	}
	sort.Strings(lenses)

	// Normalize: sort each reviewer's lenses so the runtime order is
	// deterministic regardless of YAML authoring order.
	for i := range f.Steps {
		if f.Steps[i].Role == "reviewer" {
			ls := append([]string(nil), f.Steps[i].Lenses...)
			sort.Strings(ls)
			f.Steps[i].Lenses = ls
		}
	}

	return nil
}

// ResolvedLenses returns the sorted union of lenses declared across every
// reviewer step. Callers() must have run Validate().
func (f *FlowSpec) ResolvedLenses() []Lens {
	seen := make(map[string]struct{})
	for _, s := range f.Steps {
		if s.Role != "reviewer" {
			continue
		}
		for _, raw := range s.Lenses {
			l, _ := ParseLens(raw)
			seen[string(l)] = struct{}{}
		}
	}
	out := make([]Lens, 0, len(seen))
	for k := range seen {
		out = append(out, Lens(k))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// LoadFlowSpec reads a YAML file from path, parses it, and validates.
func LoadFlowSpec(path string) (*FlowSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read flow spec: %w", err)
	}
	return ParseFlowSpec(raw)
}

// ParseFlowSpec unmarshals + validates a YAML byte slice.
func ParseFlowSpec(raw []byte) (*FlowSpec, error) {
	var spec FlowSpec
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("parse flow spec: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return nil, fmt.Errorf("invalid flow spec: %w", err)
	}
	return &spec, nil
}

// validateTemplateIdentity enforces the versioned-template contract of ADR
// 0043 D1: a legacy spec may omit both fields, but a version never exists
// without a known schema and must be a safe token.
func (f *FlowSpec) validateTemplateIdentity() error {
	schema := strings.TrimSpace(f.Schema)
	version := strings.TrimSpace(f.Version)
	if schema == "" {
		if version != "" {
			return fmt.Errorf("flow %q: version %q requires schema %q", f.Name, version, FlowSchemaV1)
		}
		return nil
	}
	if schema != FlowSchemaV1 {
		return fmt.Errorf("flow %q: unknown schema %q (supported: %q)", f.Name, schema, FlowSchemaV1)
	}
	if version == "" {
		return fmt.Errorf("flow %q: schema %q requires a version", f.Name, schema)
	}
	if !flowVersionPattern.MatchString(version) {
		return fmt.Errorf("flow %q: version %q contains unsafe characters", f.Name, version)
	}
	f.Schema = schema
	f.Version = version
	return nil
}

// FlowIdentity is the declared identity of a flow template. A legacy template
// has an empty schema and version.
type FlowIdentity struct {
	Schema  string `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Identity returns the declared template identity. Schema and version are
// normalized the way Validate does; the name is kept verbatim because the
// lineage matches it exactly.
func (f FlowSpec) Identity() FlowIdentity {
	return FlowIdentity{
		Schema:  strings.TrimSpace(f.Schema),
		Name:    f.Name,
		Version: strings.TrimSpace(f.Version),
	}
}

// CheckSameVersion enforces that a published version is immutable (ADR 0043
// D2): two templates that declare the same identity must carry the same
// content hash. Changing a template means copying it under a new version, so a
// different identity is not a mutation and returns nil.
func (f FlowSpec) CheckSameVersion(published FlowSpec) error {
	if f.Identity() != published.Identity() {
		return nil
	}
	mine, err := f.CanonicalHash()
	if err != nil {
		return err
	}
	theirs, err := published.CanonicalHash()
	if err != nil {
		return err
	}
	if mine != theirs {
		id := f.Identity()
		return fmt.Errorf("flow %q version %q is immutable: content hash %s does not match the published %s",
			id.Name, id.Version, mine, theirs)
	}
	return nil
}

// CanonicalHash returns the versioned SHA-256 of the normalized,
// execution-relevant content of the flow (ADR 0043 D1).
//
// Two specs that execute the same hash the same: providers are sorted by name,
// lenses and dependencies are sorted, and vars are sorted by key. Steps keep
// their declaration order because it is the execution order. Description is
// excluded because it changes nothing at run time. A legacy spec without
// schema or version still hashes.
func (f FlowSpec) CanonicalHash() (string, error) {
	payload, err := json.Marshal(canonicalizeFlow(f))
	if err != nil {
		return "", fmt.Errorf("flow %q: encode canonical hash: %w", f.Name, err)
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

type canonicalFlow struct {
	Format     string              `json:"format"`
	Schema     string              `json:"schema"`
	Version    string              `json:"version"`
	Name       string              `json:"name"`
	Providers  []canonicalProvider `json:"providers"`
	Steps      []canonicalStep     `json:"steps"`
	Profiles   []string            `json:"profiles"`
	MaxTokens  int                 `json:"max_tokens"`
	MaxCostUSD float64             `json:"max_cost_usd"`
	MaxTurns   int                 `json:"max_turns"`
	ReviewPlan bool                `json:"review_plan"`
}

type canonicalProvider struct {
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	ProfileID string `json:"profile,omitempty"`
}

type canonicalStep struct {
	Name           string         `json:"name"`
	Role           string         `json:"role"`
	ProviderRef    string         `json:"provider_ref"`
	PromptTemplate string         `json:"prompt_template"`
	Lenses         []string       `json:"lenses"`
	DependsOn      []string       `json:"depends_on"`
	Vars           []canonicalVar `json:"vars"`
}

type canonicalVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func canonicalizeFlow(f FlowSpec) canonicalFlow {
	id := f.Identity()
	out := canonicalFlow{
		Format:     FlowHashVersion,
		Schema:     id.Schema,
		Version:    id.Version,
		Name:       id.Name,
		Profiles:   sortedStrings(f.Profiles),
		MaxTokens:  f.MaxTokens,
		MaxCostUSD: f.MaxCostUSD,
		MaxTurns:   f.MaxTurns,
		ReviewPlan: f.ReviewPlan,
	}
	out.Providers = make([]canonicalProvider, 0, len(f.Providers))
	for _, p := range f.Providers {
		out.Providers = append(out.Providers, canonicalProvider{
			Name:      p.Name,
			Provider:  p.Provider,
			Model:     p.Model,
			ProfileID: p.ProfileID,
		})
	}
	sort.Slice(out.Providers, func(i, j int) bool {
		a, b := out.Providers[i], out.Providers[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.ProfileID < b.ProfileID
	})
	out.Steps = make([]canonicalStep, 0, len(f.Steps))
	for _, s := range f.Steps {
		step := canonicalStep{
			Name:           s.Name,
			Role:           strings.ToLower(strings.TrimSpace(s.Role)),
			ProviderRef:    s.ProviderRef,
			PromptTemplate: strings.TrimSpace(s.PromptTemplate),
			Lenses:         canonicalLenses(s.Lenses),
			DependsOn:      sortedStrings(s.DependsOn),
			Vars:           make([]canonicalVar, 0, len(s.Vars)),
		}
		keys := make([]string, 0, len(s.Vars))
		for k := range s.Vars {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			step.Vars = append(step.Vars, canonicalVar{Name: k, Value: s.Vars[k]})
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}

// canonicalLenses normalizes lenses the way ParseLens does, so a template that
// only differs in lens case or padding keeps its identity.
func canonicalLenses(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, strings.ToLower(strings.TrimSpace(v)))
	}
	sort.Strings(out)
	return out
}

func sortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
