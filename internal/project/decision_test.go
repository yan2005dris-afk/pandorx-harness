package project

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStageKeyRoundTrip(t *testing.T) {
	if len(Stages) != 8 {
		t.Fatalf("expected 8 stages, got %d", len(Stages))
	}
	for i, stage := range Stages {
		want := "stage:" + string(rune('0'+(i+1)/10)) + string(rune('0'+(i+1)%10))
		key, err := StageKey(stage)
		if err != nil {
			t.Fatalf("StageKey(%q): %v", stage, err)
		}
		if key != want {
			t.Fatalf("StageKey(%q) = %q, want %q", stage, key, want)
		}
		got, err := StageFromKey(key)
		if err != nil {
			t.Fatalf("StageFromKey(%q): %v", key, err)
		}
		if got != stage {
			t.Fatalf("StageFromKey(%q) = %q, want %q", key, got, stage)
		}
	}
}

func TestStageFromKeyRejectsUnknownKey(t *testing.T) {
	if _, err := StageFromKey("stage:99"); err == nil ||
		!strings.Contains(err.Error(), "not a stage key") {
		t.Fatalf("expected not a stage key, got %v", err)
	}
}

func TestDecisionValidate(t *testing.T) {
	base := func() *Decision {
		return &Decision{
			ID:       "stage:01",
			Category: CategoryDecision,
			Stage:    StageSystemNature,
			Title:    "Backend API",
			Content:  "The system serves other systems.",
			Source:   ProvenanceUser,
		}
	}
	cases := []struct {
		name    string
		mutate  func(*Decision)
		wantErr string
	}{
		{name: "valid", mutate: func(*Decision) {}},
		{name: "missing id", mutate: func(d *Decision) { d.ID = "" }, wantErr: "ID is required"},
		{name: "missing category", mutate: func(d *Decision) { d.Category = "" }, wantErr: "category is required"},
		{name: "unknown category", mutate: func(d *Decision) { d.Category = "nope" }, wantErr: "unknown category"},
		{name: "invalid memory state", mutate: func(d *Decision) { d.State = "unknown" }, wantErr: "unknown state"},
		{name: "invalid memory provenance", mutate: func(d *Decision) { d.Provenance = "unknown" }, wantErr: "unknown memory provenance"},
		{name: "missing source", mutate: func(d *Decision) { d.Source = "" }, wantErr: "source is required"},
		{name: "unknown source", mutate: func(d *Decision) { d.Source = "nope" }, wantErr: "unknown source"},
		{name: "missing title", mutate: func(d *Decision) { d.Title = "  " }, wantErr: "title is required"},
		{
			name:    "stage key must match the stage",
			mutate:  func(d *Decision) { d.ID = "stage:02" },
			wantErr: "must be stored under",
		},
		{
			name:    "derived decision must cite evidence",
			mutate:  func(d *Decision) { d.Source = ProvenanceDerived },
			wantErr: "must cite its evidence",
		},
		{
			name:    "a decision the human made cannot cite repository evidence",
			mutate:  func(d *Decision) { d.Evidence = []string{"go.mod"} },
			wantErr: "cannot cite repository evidence",
		},
		{
			name: "unsupported schema",
			mutate: func(d *Decision) {
				d.Schema = "pandorx.decision/v9"
			},
			wantErr: "unsupported schema",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := base()
			tc.mutate(d)
			err := d.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				if d.Schema != SchemaDecision {
					t.Fatalf("schema = %q, want %q", d.Schema, SchemaDecision)
				}
				if d.CreatedAt.IsZero() || d.UpdatedAt.IsZero() {
					t.Fatal("expected timestamps to be filled")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestDecisionValidateDefaultsLifecycleMetadata(t *testing.T) {
	d := &Decision{ID: "decision", Category: CategoryDecision, Title: "Decision", Source: ProvenanceDerived, Evidence: []string{"docs/decision.md"}}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if d.State != MemoryStateApproved {
		t.Fatalf("state = %q, want approved", d.State)
	}
	if d.Provenance != MemoryProvenanceRepositoryEvidence {
		t.Fatalf("provenance = %q, want repository_evidence", d.Provenance)
	}
}

func TestDecisionValidateAcceptsDerivedWithEvidence(t *testing.T) {
	d := &Decision{
		ID:       "stage:04",
		Category: CategoryDecision,
		Stage:    StageDataArchitecture,
		Title:    "Relational database",
		Source:   ProvenanceDerived,
		Evidence: []string{"go.mod:go.etcd.io/bbolt"},
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestDecisionValidateAcceptsConfirmedWithEvidence(t *testing.T) {
	// A confirmed decision carries the evidence it was confirmed against.
	d := &Decision{
		ID:       "stage:04",
		Category: CategoryDecision,
		Stage:    StageDataArchitecture,
		Title:    "Relational database",
		Source:   ProvenanceConfirmed,
		Evidence: []string{"go.mod:go.etcd.io/bbolt"},
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestSortStagesOrdersByStageNumber(t *testing.T) {
	decisions := []Decision{
		{ID: "stage:08", Stage: StageObservability},
		{ID: "stage:02", Stage: StageScopeMVP},
		{ID: "stage:05", Stage: StageAuthSecurity},
		{ID: "note", Category: CategoryPattern},
	}
	SortStages(decisions)
	want := []string{"stage:02", "stage:05", "stage:08", "note"}
	for i, id := range want {
		if decisions[i].ID != id {
			t.Fatalf("decisions[%d].ID = %q, want %q", i, decisions[i].ID, id)
		}
	}
}

func TestResolvedAndUnresolvedStages(t *testing.T) {
	decisions := []Decision{
		{ID: "stage:01", Stage: StageSystemNature},
		{ID: "stage:03", Stage: StageConcurrencyLoad},
		{ID: "note", Category: CategoryPattern},
	}
	resolved := ResolvedStages(decisions)
	if len(resolved) != 2 || resolved[0] != StageSystemNature || resolved[1] != StageConcurrencyLoad {
		t.Fatalf("resolved = %v", resolved)
	}
	unresolved := UnresolvedStages(decisions)
	if len(unresolved) != 6 {
		t.Fatalf("unresolved = %v", unresolved)
	}
	for _, stage := range unresolved {
		if stage == StageSystemNature || stage == StageConcurrencyLoad {
			t.Fatalf("resolved stage %q reported as unresolved", stage)
		}
	}
}

func TestDecisionFor(t *testing.T) {
	decisions := []Decision{
		{ID: "stage:01", Stage: StageSystemNature, Title: "Backend"},
	}
	got := DecisionFor(decisions, StageSystemNature)
	if got == nil || got.Title != "Backend" {
		t.Fatalf("DecisionFor = %v", got)
	}
	if DecisionFor(decisions, StageObservability) != nil {
		t.Fatal("expected nil for an unresolved stage")
	}
}

func TestDescribeStageCoversEveryStage(t *testing.T) {
	for _, stage := range Stages {
		if DescribeStage(stage) == "" {
			t.Fatalf("empty description for %q", stage)
		}
	}
}

func TestProjectStateValidate(t *testing.T) {
	s := &ProjectState{Phase: "implementation", Summary: "on the login flow"}
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if s.Schema != SchemaProjectState {
		t.Fatalf("schema = %q", s.Schema)
	}
	if s.UpdatedAt.IsZero() {
		t.Fatal("expected UpdatedAt to be filled")
	}
	if s.HasOpenWork() {
		t.Fatal("expected no open work")
	}
	s.OpenWorkIDs = []string{"wl_1"}
	if !s.HasOpenWork() {
		t.Fatal("expected open work")
	}
}

func TestWorkLogEntryValidate(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*WorkLogEntry)
		wantErr string
	}{
		{name: "valid", mutate: func(*WorkLogEntry) {}},
		{name: "missing id", mutate: func(e *WorkLogEntry) { e.ID = "" }, wantErr: "ID is required"},
		{name: "missing kind", mutate: func(e *WorkLogEntry) { e.Kind = "" }, wantErr: "kind is required"},
		{name: "unknown kind", mutate: func(e *WorkLogEntry) { e.Kind = "nope" }, wantErr: "unknown kind"},
		{name: "missing status", mutate: func(e *WorkLogEntry) { e.Status = "" }, wantErr: "status is required"},
		{name: "unknown status", mutate: func(e *WorkLogEntry) { e.Status = "nope" }, wantErr: "unknown status"},
		{name: "missing title", mutate: func(e *WorkLogEntry) { e.Title = "" }, wantErr: "title is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := &WorkLogEntry{
				ID:     "wl_1",
				Kind:   WorkKindTask,
				Title:  "Login with JWT",
				Status: WorkStatusInProgress,
			}
			tc.mutate(e)
			err := e.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				if e.Schema != SchemaWorkLogEntry {
					t.Fatalf("schema = %q", e.Schema)
				}
				if e.CreatedAt.IsZero() {
					t.Fatal("expected CreatedAt to be filled")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestWorkLogEntryIsOpen(t *testing.T) {
	cases := []struct {
		status WorkStatus
		want   bool
	}{
		{WorkStatusOpen, true},
		{WorkStatusInProgress, true},
		{WorkStatusBlocked, true},
		{WorkStatusDone, false},
	}
	for _, tc := range cases {
		e := &WorkLogEntry{Status: tc.status}
		if got := e.IsOpen(); got != tc.want {
			t.Fatalf("IsOpen(%q) = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestNormalizeLabel(t *testing.T) {
	if NormalizeLabel("  Auth ") != "auth" {
		t.Fatalf("NormalizeLabel = %q", NormalizeLabel("  Auth "))
	}
}

func TestDecisionTimestampsAreStable(t *testing.T) {
	d := &Decision{
		ID:       "stage:01",
		Category: CategoryDecision,
		Title:    "x",
		Source:   ProvenanceUser,
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	before := d.UpdatedAt
	time.Sleep(time.Millisecond)
	if err := d.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !d.UpdatedAt.Equal(before) {
		t.Fatalf("UpdatedAt changed on revalidation: %v -> %v", before, d.UpdatedAt)
	}
}

// TestDecisionJustificationAndGuardrailsRoundTrip preserves the new KDD
// fields through JSON marshal/unmarshal. They are optional: absent values
// must serialize as absent and deserialize as zero values.
func TestDecisionJustificationAndGuardrailsRoundTrip(t *testing.T) {
	d := &Decision{
		ID:       "stage:04",
		Category: CategoryDecision,
		Stage:    StageDataArchitecture,
		Title:    "Relational database",
		Content:  "The system uses PostgreSQL with transactional isolation.",
		Source:   ProvenanceUser,
		Justification: "Financial records must never be partially written; " +
			"reconciling divergent ledgers is the highest-cost failure mode.",
		Guardrails: []string{
			"Never remove transactional isolation from the payments ledger",
			"Never rename the `transaction_id` domain term to `payment_ref`",
		},
	}

	data, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"justification":"Financial records`) {
		t.Fatalf("justification not preserved in JSON:\n%s", data)
	}
	if !strings.Contains(string(data), `"guardrails":["Never remove transactional`) {
		t.Fatalf("guardrails not preserved in JSON:\n%s", data)
	}

	var decoded Decision
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Justification != d.Justification {
		t.Fatalf("justification roundtrip lost: %q", decoded.Justification)
	}
	if len(decoded.Guardrails) != len(d.Guardrails) {
		t.Fatalf("guardrails roundtrip lost: %v", decoded.Guardrails)
	}
	for i, g := range decoded.Guardrails {
		if g != d.Guardrails[i] {
			t.Fatalf("guardrail %d mismatch: %q vs %q", i, g, d.Guardrails[i])
		}
	}
}

// TestDecisionOmitsEmptyKddFields preserves retrocompatibility: decisions
// without justification or guardrails serialize without those keys.
func TestDecisionOmitsEmptyKddFields(t *testing.T) {
	d := &Decision{
		ID:       "stage:01",
		Category: CategoryDecision,
		Stage:    StageSystemNature,
		Title:    "Backend API",
		Content:  "The system serves other systems.",
		Source:   ProvenanceUser,
	}

	data, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(data), "justification") {
		t.Fatalf("justification should be omitted when empty: %s", data)
	}
	if strings.Contains(string(data), "guardrails") {
		t.Fatalf("guardrails should be omitted when empty: %s", data)
	}

	var decoded Decision
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Justification != "" {
		t.Fatalf("expected empty justification, got %q", decoded.Justification)
	}
	if len(decoded.Guardrails) != 0 {
		t.Fatalf("expected empty guardrails, got %v", decoded.Guardrails)
	}
}
