package run_flow

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// delegatedFlowGoldenHash is the canonical hash of the shipped delegated flow
// for the request below. A mismatch means the shape or a prompt changed: a
// published version is immutable, so bump delegatedFlowVersion by copying and
// update this constant with the reason (ADR 0043 D2).
const delegatedFlowGoldenHash = "sha256:5e54e7282f001ecddaffa430257d7a476f6ae537e5f056f56e60f48ec1bf2401"

// TestDelegatedFlowSpecDeclaresAVersionedIdentity pins that the synthesized
// delegated flow is a published template too: explicit identity and a
// reproducible hash for the same request.
func TestDelegatedFlowSpecDeclaresAVersionedIdentity(t *testing.T) {
	req := DelegatedRunRequest{
		LineageName: "delegate:implementer",
		Worker: DelegatedRole{
			Ref:     "worker",
			Profile: governance.AgentProfile{ID: "implementer", Version: "1", Provider: "claude", Model: "sonnet-4"},
		},
		Reviewer: DelegatedRole{
			Ref:     "reviewer",
			Profile: governance.AgentProfile{ID: "reviewer", Version: "1", Provider: "claude", Model: "opus-4"},
		},
		CorrectionPromptTemplate: "fix {{task}}",
		ReviewPromptTemplate:     "review {{task}} through {{lens}}",
		Lenses:                   []orchestration.Lens{orchestration.LensSpecsContract},
	}

	spec := delegatedFlowSpec(req)
	want := orchestration.FlowIdentity{
		Schema:  orchestration.FlowSchemaV1,
		Name:    "delegate:implementer",
		Version: delegatedFlowVersion,
	}
	if got := spec.Identity(); got != want {
		t.Fatalf("identity = %#v, want %#v", got, want)
	}
	first, err := spec.CanonicalHash()
	if err != nil {
		t.Fatalf("canonical hash: %v", err)
	}
	second, err := delegatedFlowSpec(req).CanonicalHash()
	if err != nil {
		t.Fatalf("canonical hash: %v", err)
	}
	if first != second {
		t.Fatalf("the same delegated flow hashed differently: %s != %s", first, second)
	}
	if first != delegatedFlowGoldenHash {
		t.Fatalf("the delegated flow changed: golden %s, now %s; publish a new delegatedFlowVersion and update delegatedFlowGoldenHash with the reason", delegatedFlowGoldenHash, first)
	}
}
