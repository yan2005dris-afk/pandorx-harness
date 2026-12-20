package memory

import (
	"testing"
)

func TestReferenceValidate(t *testing.T) {
	tests := []struct {
		name string
		ref  Reference
		want bool
	}{
		{name: "project decision", ref: Reference{Scope: ScopeProject, Kind: KindDecision, ID: "architecture"}, want: true},
		{name: "pdd plan", ref: Reference{Scope: ScopeProject, Kind: KindPDDPlan, ID: "search-relations"}, want: true},
		{name: "external issue", ref: Reference{Scope: ScopeExternal, Kind: KindGitHubIssue, ID: "owner/repo#315"}, want: true},
		{name: "knowledge item", ref: Reference{Scope: ScopeKnowledge, Kind: KindKnowledgeItem, ID: "knowledge-uuid"}, want: true},
		{name: "unknown scope", ref: Reference{Scope: "machine", Kind: KindDecision, ID: "architecture"}},
		{name: "kind does not match scope", ref: Reference{Scope: ScopeKnowledge, Kind: KindDecision, ID: "architecture"}},
		{name: "missing id", ref: Reference{Scope: ScopeProject, Kind: KindDecision}},
		{name: "padded id", ref: Reference{Scope: ScopeProject, Kind: KindDecision, ID: " architecture "}},
		{name: "invalid github issue id", ref: Reference{Scope: ScopeExternal, Kind: KindGitHubIssue, ID: "315"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.ref.Validate()
			if (err == nil) != tt.want {
				t.Fatalf("Validate() error = %v, want valid=%t", err, tt.want)
			}
		})
	}
}

func TestRelationValidate(t *testing.T) {
	valid := Relation{
		Source:     Reference{Scope: ScopeProject, Kind: KindDecision, ID: "architecture"},
		Type:       RelationEvidencedBy,
		Target:     Reference{Scope: ScopeExternal, Kind: KindGitHubIssue, ID: "owner/repo#315"},
		Provenance: RelationsProvenanceUser,
	}
	tests := []struct {
		name     string
		relation Relation
		want     bool
	}{
		{name: "valid explicit relation", relation: valid, want: true},
		{name: "unknown relation type", relation: func() Relation { r := valid; r.Type = "mentions"; return r }()},
		{name: "self relation", relation: func() Relation { r := valid; r.Target = r.Source; return r }()},
		{name: "global cannot point into a project", relation: func() Relation {
			r := valid
			r.Source = Reference{Scope: ScopeKnowledge, Kind: KindKnowledgeItem, ID: "k1"}
			r.Target = Reference{Scope: ScopeProject, Kind: KindDecision, ID: "d1"}
			return r
		}()},
		{name: "missing provenance", relation: func() Relation { r := valid; r.Provenance = ""; return r }()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.relation.Validate()
			if (err == nil) != tt.want {
				t.Fatalf("Validate() error = %v, want valid=%t", err, tt.want)
			}
		})
	}
}
