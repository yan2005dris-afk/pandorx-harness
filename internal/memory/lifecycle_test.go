package memory_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

type lifecycleStoreFake struct {
	decisions      map[string]memory.Decision
	putErr         error
	supersedeCalls int
}

func newLifecycleStoreFake(decisions ...memory.Decision) *lifecycleStoreFake {
	store := &lifecycleStoreFake{decisions: make(map[string]memory.Decision)}
	for _, decision := range decisions {
		store.decisions[decision.ID] = decision
	}
	return store
}

func (s *lifecycleStoreFake) GetDecision(_ context.Context, id string) (*memory.Decision, error) {
	decision, ok := s.decisions[id]
	if !ok {
		return nil, nil
	}
	copy := decision
	return &copy, nil
}

func (s *lifecycleStoreFake) ListDecisions(context.Context) ([]memory.Decision, error) {
	out := make([]memory.Decision, 0, len(s.decisions))
	for _, decision := range s.decisions {
		out = append(out, decision)
	}
	return out, nil
}

func (s *lifecycleStoreFake) PutDecision(_ context.Context, decision *memory.Decision) error {
	if s.putErr != nil {
		return s.putErr
	}
	s.decisions[decision.ID] = *decision
	return nil
}

func memoryDecision(id string, state memory.MemoryState) memory.Decision {
	importance := 0.8
	return memory.Decision{
		Schema: memory.SchemaDecision, ID: id, Category: memory.CategoryConvention, Title: id, Content: "memory body",
		State: state, Provenance: memory.MemoryProvenanceAgent, Source: memory.ProvenanceDerived,
		Evidence: []string{"internal/project/decision.go"}, Importance: &importance,
	}
}

func TestLifecycleTransitionValidatesAndRecordsReason(t *testing.T) {
	tests := []struct {
		name     string
		action   string
		state    memory.MemoryState
		reason   string
		want     memory.MemoryState
		wantErr  string
		wantProv memory.MemoryProvenance
	}{
		{name: "confirm proposal", action: "confirm", state: memory.MemoryStateProposed, want: memory.MemoryStateApproved, wantProv: memory.MemoryProvenanceHumanConfirmed},
		{name: "discard proposal", action: "discard", state: memory.MemoryStateProposed, reason: "not adopted", want: memory.MemoryStateRejected},
		{name: "deprecate approved", action: "deprecate", state: memory.MemoryStateApproved, reason: "replaced in practice", want: memory.MemoryStateDeprecated},
		{name: "cannot confirm approved", action: "confirm", state: memory.MemoryStateApproved, wantErr: "requires proposed"},
		{name: "discard needs reason", action: "discard", state: memory.MemoryStateProposed, wantErr: "reason is required"},
		{name: "cannot deprecate rejected", action: "deprecate", state: memory.MemoryStateRejected, reason: "old", wantErr: "cannot deprecate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newLifecycleStoreFake(memoryDecision("rule", tc.state))
			got, err := memory.NewLifecycleService(store).Transition(context.Background(), "rule", tc.action, tc.reason)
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
	d := memoryDecision("legacy-pattern", memory.MemoryStateApproved)
	d.NeedsReview = true
	d.OriginalCategory = memory.Category("pattern")
	d.MigrationVersion = 2
	store := newLifecycleStoreFake(d)
	got, previous, err := memory.NewLifecycleService(store).Reclassify(context.Background(), d.ID, memory.CategoryProposal, "this is an unadopted idea", "Yandris Rivera Torres", false)
	if err != nil {
		t.Fatalf("Reclassify: %v", err)
	}
	if previous != memory.CategoryConvention || got.Category != memory.CategoryProposal || got.NeedsReview {
		t.Fatalf("reclassified result = previous:%q current:%q needs_review:%v", previous, got.Category, got.NeedsReview)
	}
	if got.ReviewedBy != "Yandris Rivera Torres" || got.ReviewedAt == nil || got.ReviewReason != "this is an unadopted idea" {
		t.Fatalf("review audit = %#v", got)
	}

	proposed := memoryDecision("proposal", memory.MemoryStateProposed)
	store = newLifecycleStoreFake(proposed)
	got, _, err = memory.NewLifecycleService(store).Reclassify(context.Background(), proposed.ID, memory.CategoryDecision, "confirmed after review", "reviewer", true)
	if err != nil {
		t.Fatalf("Reclassify with confirmation: %v", err)
	}
	if got.State != memory.MemoryStateApproved || got.Provenance != memory.MemoryProvenanceHumanConfirmed || got.Source != memory.ProvenanceConfirmed {
		t.Fatalf("confirmed reclassification = state:%q provenance:%q source:%q", got.State, got.Provenance, got.Source)
	}

	deprecated := memoryDecision("deprecated-rule", memory.MemoryStateDeprecated)
	store = newLifecycleStoreFake(deprecated)
	got, _, err = memory.NewLifecycleService(store).Reclassify(context.Background(), deprecated.ID, memory.CategoryConvention, "reviewed but remains inactive", "reviewer", false)
	if err != nil {
		t.Fatalf("Reclassify deprecated without confirmation: %v", err)
	}
	if got.State != memory.MemoryStateDeprecated {
		t.Fatalf("reclassification without confirmation changed deprecated state to %q", got.State)
	}
	store = newLifecycleStoreFake(deprecated)
	got, _, err = memory.NewLifecycleService(store).Reclassify(context.Background(), deprecated.ID, memory.CategoryConvention, "reviewed and explicitly restored", "reviewer", true)
	if err != nil {
		t.Fatalf("Reclassify deprecated with explicit confirmation: %v", err)
	}
	if got.State != memory.MemoryStateApproved || got.Provenance != memory.MemoryProvenanceHumanConfirmed {
		t.Fatalf("explicit reactivation = state:%q provenance:%q", got.State, got.Provenance)
	}
}

func TestLifecycleReviewResultsAreStableAndVersionScoped(t *testing.T) {
	a := memoryDecision("z-pending", memory.MemoryStateProposed)
	b := memoryDecision("a-pending", memory.MemoryStateProposed)
	m1 := memoryDecision("z-migrated-v2", memory.MemoryStateApproved)
	m1.NeedsReview, m1.OriginalCategory, m1.MigrationVersion = true, "pattern", 2
	m2 := memoryDecision("a-migrated-v2", memory.MemoryStateApproved)
	m2.NeedsReview, m2.OriginalCategory, m2.MigrationVersion = true, "pattern", 2
	m3 := memoryDecision("other-version", memory.MemoryStateApproved)
	m3.NeedsReview, m3.OriginalCategory, m3.MigrationVersion = true, "pattern", 3
	notReview := memoryDecision("not-review", memory.MemoryStateApproved)
	notReview.MigrationVersion = 2
	store := newLifecycleStoreFake(a, b, m1, m2, m3, notReview)
	svc := memory.NewLifecycleService(store)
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
	if migrated[0].OriginalCategory != "pattern" || migrated[0].ProvisionalCategory != memory.CategoryConvention || migrated[0].MigrationVersion != 2 {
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
	service := memory.NewLifecycleService(newLifecycleStoreFake())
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

var _ memory.MemoryLifecycleStore = (*lifecycleStoreFake)(nil)
