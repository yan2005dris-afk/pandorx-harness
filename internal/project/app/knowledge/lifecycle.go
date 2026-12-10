package knowledge

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// MemoryLifecycleStore is the project-memory persistence surface used by
// lifecycle commands.
type MemoryLifecycleStore interface {
	GetDecision(context.Context, string) (*project.Decision, error)
	ListDecisions(context.Context) ([]project.Decision, error)
	PutDecision(context.Context, *project.Decision) error
}

// LifecycleService validates and applies human-directed memory transitions.
type LifecycleService struct {
	store MemoryLifecycleStore
	now   func() time.Time
}

func NewLifecycleService(store MemoryLifecycleStore) *LifecycleService {
	return &LifecycleService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// Transition changes the lifecycle state of one record. confirm approves a
// proposal; discard rejects it; deprecate removes it from default recall.
func (s *LifecycleService) Transition(ctx context.Context, id, action, reason string) (*project.Decision, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("memory lifecycle: store is not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("memory lifecycle: id is required")
	}
	if action != "confirm" && strings.TrimSpace(reason) == "" {
		return nil, fmt.Errorf("memory lifecycle: reason is required for %s", action)
	}
	if action != "confirm" && action != "discard" && action != "deprecate" {
		return nil, fmt.Errorf("memory lifecycle: unsupported action %q", action)
	}
	d, err := s.store.GetDecision(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("memory lifecycle: get %q: %w", id, err)
	}
	if d == nil {
		return nil, fmt.Errorf("memory lifecycle: memory %q not found", id)
	}
	if d.State == "" {
		d.State = project.MemoryStateApproved
	}
	switch action {
	case "confirm":
		if d.State != project.MemoryStateProposed {
			return nil, fmt.Errorf("memory lifecycle: confirm requires proposed state, got %q", d.State)
		}
		d.State = project.MemoryStateApproved
		d.Provenance = project.MemoryProvenanceHumanConfirmed
		d.Source = project.ProvenanceConfirmed
	case "discard":
		if d.State == project.MemoryStateRejected || d.State == project.MemoryStateDeprecated || d.State == project.MemoryStateSuperseded {
			return nil, fmt.Errorf("memory lifecycle: cannot discard %q memory", d.State)
		}
		d.State = project.MemoryStateRejected
	case "deprecate":
		if d.State == project.MemoryStateRejected || d.State == project.MemoryStateDeprecated || d.State == project.MemoryStateSuperseded {
			return nil, fmt.Errorf("memory lifecycle: cannot deprecate %q memory", d.State)
		}
		d.State = project.MemoryStateDeprecated
	}
	if reason != "" {
		d.Justification = appendReason(d.Justification, reason)
	}
	d.UpdatedAt = s.now().UTC()
	if err := s.store.PutDecision(ctx, d); err != nil {
		return nil, fmt.Errorf("memory lifecycle: update %q: %w", id, err)
	}
	return d, nil
}

// Reclassify changes a category and resolves migration review metadata. When
// confirm is true, the record is explicitly made eligible for automatic recall.
func (s *LifecycleService) Reclassify(ctx context.Context, id string, category project.Category, reason, reviewedBy string, confirm bool) (*project.Decision, project.Category, error) {
	if s == nil || s.store == nil {
		return nil, "", fmt.Errorf("memory lifecycle: store is not initialized")
	}
	id = strings.TrimSpace(id)
	reason = strings.TrimSpace(reason)
	if id == "" || reason == "" {
		return nil, "", fmt.Errorf("memory lifecycle: id and reason are required")
	}
	if !validReclassifyCategory(category) {
		return nil, "", fmt.Errorf("memory lifecycle: unsupported category %q", category)
	}
	d, err := s.store.GetDecision(ctx, id)
	if err != nil {
		return nil, "", fmt.Errorf("memory lifecycle: get %q: %w", id, err)
	}
	if d == nil {
		return nil, "", fmt.Errorf("memory lifecycle: memory %q not found", id)
	}
	if d.State == project.MemoryStateRejected || d.State == project.MemoryStateSuperseded {
		return nil, "", fmt.Errorf("memory lifecycle: cannot reclassify %q memory", d.State)
	}
	previous := d.Category
	d.Category = category
	d.NeedsReview = false
	d.ReviewedBy = strings.TrimSpace(reviewedBy)
	if d.ReviewedBy == "" {
		return nil, "", fmt.Errorf("memory lifecycle: reviewer identity is required")
	}
	now := s.now().UTC()
	d.ReviewedAt = &now
	d.ReviewReason = reason
	if confirm {
		d.State = project.MemoryStateApproved
		d.Provenance = project.MemoryProvenanceHumanConfirmed
		d.Source = project.ProvenanceConfirmed
	}
	d.UpdatedAt = now
	if err := s.store.PutDecision(ctx, d); err != nil {
		return nil, "", fmt.Errorf("memory lifecycle: reclassify %q: %w", id, err)
	}
	return d, previous, nil
}

// MigratedReview is the stable CLI projection of a row awaiting classification.
type MigratedReview struct {
	ID                  string           `json:"id"`
	Title               string           `json:"title"`
	OriginalCategory    project.Category `json:"original_category"`
	ProvisionalCategory project.Category `json:"provisional_category"`
	MigrationVersion    int              `json:"migration_version"`
}

// ReviewPending returns proposed records in stable ID order.
func (s *LifecycleService) ReviewPending(ctx context.Context) ([]project.Decision, error) {
	decisions, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]project.Decision, 0)
	for _, d := range decisions {
		if d.State == project.MemoryStateProposed {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// ReviewMigrated returns migration-marked records in stable ID order. Version
// zero means all migration versions; positive values filter exactly that version.
func (s *LifecycleService) ReviewMigrated(ctx context.Context, version int) ([]MigratedReview, error) {
	if version < 0 {
		return nil, fmt.Errorf("memory lifecycle: migration version cannot be negative")
	}
	decisions, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MigratedReview, 0)
	for _, d := range decisions {
		if !d.NeedsReview || d.MigrationVersion <= 0 || (version > 0 && d.MigrationVersion != version) {
			continue
		}
		out = append(out, MigratedReview{ID: d.ID, Title: d.Title, OriginalCategory: d.OriginalCategory, ProvisionalCategory: d.Category, MigrationVersion: d.MigrationVersion})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *LifecycleService) list(ctx context.Context) ([]project.Decision, error) {
	if s == nil || s.store == nil {
		return nil, fmt.Errorf("memory lifecycle: store is not initialized")
	}
	decisions, err := s.store.ListDecisions(ctx)
	if err != nil {
		return nil, fmt.Errorf("memory lifecycle: list decisions: %w", err)
	}
	return decisions, nil
}

func validReclassifyCategory(category project.Category) bool {
	switch category {
	case project.CategoryDecision, project.CategoryConvention, project.CategoryProposal, project.CategoryGotcha, project.CategoryConstraint, project.CategoryHistory, project.CategoryProcedure, project.CategoryOther, project.CategoryGitProfile:
		return true
	default:
		return false
	}
}

func appendReason(current, reason string) string {
	current = strings.TrimSpace(current)
	reason = strings.TrimSpace(reason)
	if current == "" {
		return reason
	}
	return current + "\n\nLifecycle update: " + reason
}
