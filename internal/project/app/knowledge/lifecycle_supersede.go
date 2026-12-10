package knowledge

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type decisionSuperseder interface {
	SupersedeDecisions(context.Context, *project.Decision, *project.Decision) error
}

// SupersedeInput carries the replacement statement and why it replaces the
// current version. Structured replacements default to agent/proposed.
type SupersedeInput struct {
	Reason      string               `json:"reason"`
	Replacement RememberProjectInput `json:"replacement"`
}

// SupersedeResult links the retired record to its new version.
type SupersedeResult struct {
	Previous    *project.Decision `json:"previous"`
	Replacement *project.Decision `json:"replacement"`
}

// Supersede creates a new version and retires its predecessor atomically.
func (s *LifecycleService) Supersede(ctx context.Context, id string, input SupersedeInput) (*SupersedeResult, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("memory lifecycle: store is not initialized")
	}
	store, ok := s.store.(decisionSuperseder)
	if !ok {
		return nil, fmt.Errorf("memory lifecycle: store does not support atomic supersede")
	}
	id, input.Reason = strings.TrimSpace(id), strings.TrimSpace(input.Reason)
	if id == "" || input.Reason == "" {
		return nil, fmt.Errorf("memory lifecycle: id and supersede reason are required")
	}
	if strings.TrimSpace(input.Replacement.Title) == "" || strings.TrimSpace(input.Replacement.Content) == "" {
		return nil, fmt.Errorf("memory lifecycle: replacement title and content are required")
	}
	category := project.Category(NormalizeProjectCategory(input.Replacement.Category))
	if !validReclassifyCategory(category) {
		return nil, fmt.Errorf("memory lifecycle: unsupported replacement category %q", input.Replacement.Category)
	}
	provenance := input.Replacement.Provenance
	if provenance == "" {
		provenance = project.MemoryProvenanceAgent
	}
	if provenance != project.MemoryProvenanceAgent && provenance != project.MemoryProvenanceRepositoryEvidence && provenance != project.MemoryProvenanceHumanConfirmed {
		return nil, fmt.Errorf("memory lifecycle: unsupported replacement provenance %q", provenance)
	}
	if provenance != project.MemoryProvenanceHumanConfirmed && strings.TrimSpace(input.Replacement.SourceURL) == "" {
		return nil, fmt.Errorf("memory lifecycle: replacement source_url is required unless human_confirmed")
	}
	old, err := s.store.GetDecision(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("memory lifecycle: get %q: %w", id, err)
	}
	if old == nil {
		return nil, fmt.Errorf("memory lifecycle: memory %q not found", id)
	}
	if old.State == "" {
		old.State = project.MemoryStateApproved
	}
	if old.State == project.MemoryStateRejected || old.State == project.MemoryStateSuperseded {
		return nil, fmt.Errorf("memory lifecycle: cannot supersede %q memory", old.State)
	}
	decisions, err := s.store.ListDecisions(ctx)
	if err != nil {
		return nil, fmt.Errorf("memory lifecycle: list decisions: %w", err)
	}
	base, currentVersion := decisionVersion(old)
	for _, decision := range decisions {
		if version, ok := versionForID(decision.ID, base); ok && version > currentVersion {
			currentVersion = version
		}
	}
	version := currentVersion + 1
	now := time.Now().UTC()
	newID := fmt.Sprintf("%s-v%d", base, version)
	state, source := project.MemoryStateProposed, project.ProvenanceDerived
	var evidence []string
	if sourceURL := strings.TrimSpace(input.Replacement.SourceURL); sourceURL != "" {
		evidence = []string{sourceURL}
	}
	if provenance == project.MemoryProvenanceHumanConfirmed {
		state, source = project.MemoryStateApproved, project.ProvenanceUser
		if len(evidence) > 0 {
			source = project.ProvenanceConfirmed
		}
	}
	importance := project.DefaultImportance(category)
	replacement := &project.Decision{
		Schema: project.SchemaDecision, ID: newID, Version: version, Category: category,
		Title: strings.TrimSpace(input.Replacement.Title), Content: strings.TrimSpace(input.Replacement.Content),
		Justification: fmt.Sprintf("Supersedes %s: %s", old.ID, input.Reason), Source: source,
		Evidence: evidence, State: state, Provenance: provenance, Importance: &importance,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := replacement.Validate(); err != nil {
		return nil, fmt.Errorf("memory lifecycle: validate replacement: %w", err)
	}
	old.SupersededBy = newID
	old.State = project.MemoryStateSuperseded
	old.Justification = appendReason(old.Justification, input.Reason)
	old.UpdatedAt = now
	if err := store.SupersedeDecisions(ctx, old, replacement); err != nil {
		return nil, fmt.Errorf("memory lifecycle: supersede %q: %w", id, err)
	}
	return &SupersedeResult{Previous: old, Replacement: replacement}, nil
}

func decisionVersion(decision *project.Decision) (string, int) {
	base, version := decision.ID, decision.Version
	if version <= 0 {
		version = 1
	}
	if i := strings.LastIndex(decision.ID, "-v"); i > 0 {
		if parsed, err := strconv.Atoi(decision.ID[i+2:]); err == nil && parsed > 0 {
			base, version = decision.ID[:i], parsed
		}
	}
	return base, version
}

func versionForID(id, base string) (int, bool) {
	prefix := base + "-v"
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	version, err := strconv.Atoi(strings.TrimPrefix(id, prefix))
	return version, err == nil && version > 1
}
