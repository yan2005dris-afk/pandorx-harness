package knowledge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type lifecycleStoreFake struct {
	decisions      map[string]project.Decision
	putErr         error
	supersedeCalls int
}

func newLifecycleStoreFake(decisions ...project.Decision) *lifecycleStoreFake {
	store := &lifecycleStoreFake{decisions: make(map[string]project.Decision)}
	for _, decision := range decisions {
		store.decisions[decision.ID] = decision
	}
	return store
}

func (s *lifecycleStoreFake) GetDecision(_ context.Context, id string) (*project.Decision, error) {
	decision, ok := s.decisions[id]
	if !ok {
		return nil, nil
	}
	copy := decision
	return &copy, nil
}

func (s *lifecycleStoreFake) ListDecisions(context.Context) ([]project.Decision, error) {
	out := make([]project.Decision, 0, len(s.decisions))
	for _, decision := range s.decisions {
		out = append(out, decision)
	}
	return out, nil
}

func (s *lifecycleStoreFake) PutDecision(_ context.Context, decision *project.Decision) error {
	if s.putErr != nil {
		return s.putErr
	}
	s.decisions[decision.ID] = *decision
	return nil
}

func memoryDecision(id string, state project.MemoryState) project.Decision {
	importance := 0.8
	return project.Decision{
		Schema: project.SchemaDecision, ID: id, Category: project.CategoryConvention, Title: id, Content: "memory body",
		State: state, Provenance: project.MemoryProvenanceAgent, Source: project.ProvenanceDerived,
		Evidence: []string{"internal/project/decision.go"}, Importance: &importance,
	}
}

func TestLifecycleTransitionValidatesAndRecordsReason(t *testing.T) {
	tests := []struct {
		name     string
		action   string
		state    project.MemoryState
		reason   string
		want     project.MemoryState
		wantErr  string
		wantProv project.MemoryProvenance
	}{
		{name: "confirm proposal", action: "confirm", state: project.MemoryStateProposed, want: project.MemoryStateApproved, wantProv: project.MemoryProvenanceHumanConfirmed},
		{name: "discard proposal", action: "discard", state: project.MemoryStateProposed, reason: "not adopted", want: project.MemoryStateRejected},
		{name: "deprecate approved", action: "deprecate", state: project.MemoryStateApproved, reason: "replaced in practice", want: project.MemoryStateDeprecated},
		{name: "cannot confirm approved", action: "confirm", state: project.MemoryStateApproved, wantErr: "requires proposed"},
		{name: "discard needs reason", action: "discard", state: project.MemoryStateProposed, wantErr: "reason is required"},
		{name: "cannot deprecate rejected", action: "deprecate", state: project.MemoryStateRejected, reason: "old", wantErr: "cannot deprecate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newLifecycleStoreFake(memoryDecision("rule", tc.state))
			got, err := knowledge.NewLifecycleService(store).Transition(context.Background(), "rule", tc.action, tc.reason)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Transition error = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Transition: %v", err)
			}
			if got.State != tc.want {
				t.Fatalf("state = %q, want %q", got.State, tc.want)
			}
			if tc.wantProv != "" && got.Provenance != tc.wantProv {
				t.Fatalf("provenance = %q, want %q", got.Provenance, tc.wantProv)
			}
			if tc.reason != "" && !strings.Contains(got.Justification, tc.reason) {
				t.Fatalf("reason was not retained: %q", got.Justification)
			}
		})
	}
}

func TestLifecycleReclassifyWritesReviewAuditAndHonorsConfirm(t *testing.T) {
	d := memoryDecision("legacy-pattern", project.MemoryStateApproved)
	d.NeedsReview = true
	d.OriginalCategory = project.Category("pattern")
	d.MigrationVersion = 2
	store := newLifecycleStoreFake(d)
	got, previous, err := knowledge.NewLifecycleService(store).Reclassify(context.Background(), d.ID, project.CategoryProposal, "this is an unadopted idea", "Yandris Rivera Torres", false)
	if err != nil {
		t.Fatalf("Reclassify: %v", err)
	}
	if previous != project.CategoryConvention || got.Category != project.CategoryProposal || got.NeedsReview {
		t.Fatalf("reclassified result = previous:%q current:%q needs_review:%v", previous, got.Category, got.NeedsReview)
	}
	if got.ReviewedBy != "Yandris Rivera Torres" || got.ReviewedAt == nil || got.ReviewReason != "this is an unadopted idea" {
		t.Fatalf("review audit = %#v", got)
	}

	proposed := memoryDecision("proposal", project.MemoryStateProposed)
	store = newLifecycleStoreFake(proposed)
	got, _, err = knowledge.NewLifecycleService(store).Reclassify(context.Background(), proposed.ID, project.CategoryDecision, "confirmed after review", "reviewer", true)
	if err != nil {
		t.Fatalf("Reclassify with confirmation: %v", err)
	}
	if got.State != project.MemoryStateApproved || got.Provenance != project.MemoryProvenanceHumanConfirmed || got.Source != project.ProvenanceConfirmed {
		t.Fatalf("confirmed reclassification = state:%q provenance:%q source:%q", got.State, got.Provenance, got.Source)
	}

	deprecated := memoryDecision("deprecated-rule", project.MemoryStateDeprecated)
	store = newLifecycleStoreFake(deprecated)
	got, _, err = knowledge.NewLifecycleService(store).Reclassify(context.Background(), deprecated.ID, project.CategoryConvention, "reviewed but remains inactive", "reviewer", false)
	if err != nil {
		t.Fatalf("Reclassify deprecated without confirmation: %v", err)
	}
	if got.State != project.MemoryStateDeprecated {
		t.Fatalf("reclassification without confirmation changed deprecated state to %q", got.State)
	}
	store = newLifecycleStoreFake(deprecated)
	got, _, err = knowledge.NewLifecycleService(store).Reclassify(context.Background(), deprecated.ID, project.CategoryConvention, "reviewed and explicitly restored", "reviewer", true)
	if err != nil {
		t.Fatalf("Reclassify deprecated with explicit confirmation: %v", err)
	}
	if got.State != project.MemoryStateApproved || got.Provenance != project.MemoryProvenanceHumanConfirmed {
		t.Fatalf("explicit reactivation = state:%q provenance:%q", got.State, got.Provenance)
	}
}

func TestLifecycleReviewResultsAreStableAndVersionScoped(t *testing.T) {
	a := memoryDecision("z-pending", project.MemoryStateProposed)
	b := memoryDecision("a-pending", project.MemoryStateProposed)
	m1 := memoryDecision("z-migrated-v2", project.MemoryStateApproved)
	m1.NeedsReview, m1.OriginalCategory, m1.MigrationVersion = true, "pattern", 2
	m2 := memoryDecision("a-migrated-v2", project.MemoryStateApproved)
	m2.NeedsReview, m2.OriginalCategory, m2.MigrationVersion = true, "pattern", 2
	m3 := memoryDecision("other-version", project.MemoryStateApproved)
	m3.NeedsReview, m3.OriginalCategory, m3.MigrationVersion = true, "pattern", 3
	notReview := memoryDecision("not-review", project.MemoryStateApproved)
	notReview.MigrationVersion = 2
	store := newLifecycleStoreFake(a, b, m1, m2, m3, notReview)
	svc := knowledge.NewLifecycleService(store)
	pending, err := svc.ReviewPending(context.Background())
	if err != nil {
		t.Fatalf("ReviewPending: %v", err)
	}
	if len(pending) != 2 || pending[0].ID != "a-pending" || pending[1].ID != "z-pending" {
		t.Fatalf("pending IDs are not stable: %#v", pending)
	}
	migrated, err := svc.ReviewMigrated(context.Background(), 2)
	if err != nil {
		t.Fatalf("ReviewMigrated: %v", err)
	}
	if len(migrated) != 2 || migrated[0].ID != "a-migrated-v2" || migrated[1].ID != "z-migrated-v2" {
		t.Fatalf("version 2 migrated IDs are not stable: %#v", migrated)
	}
	if migrated[0].OriginalCategory != "pattern" || migrated[0].ProvisionalCategory != project.CategoryConvention || migrated[0].MigrationVersion != 2 {
		t.Fatalf("migrated projection = %#v", migrated[0])
	}
	all, err := svc.ReviewMigrated(context.Background(), 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all migrated = %#v, err %v", all, err)
	}
	if _, err := svc.ReviewMigrated(context.Background(), -1); err == nil {
		t.Fatal("negative version should fail")
	}
}

func TestLifecycleRejectsMissingRecordsAndUnsupportedActions(t *testing.T) {
	service := knowledge.NewLifecycleService(newLifecycleStoreFake())
	if _, err := service.Transition(context.Background(), "missing", "confirm", ""); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing transition error = %v", err)
	}
	if _, err := service.Transition(context.Background(), "x", "erase", "reason"); err == nil || !strings.Contains(err.Error(), "unsupported action") {
		t.Fatalf("unsupported transition error = %v", err)
	}
	if _, _, err := service.Reclassify(context.Background(), "x", "invalid", "reason", "reviewer", true); err == nil {
		t.Fatal("unsupported reclassify category should fail")
	}
}

var _ knowledge.MemoryLifecycleStore = (*lifecycleStoreFake)(nil)
