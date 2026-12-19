package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func mkStep(t *testing.T, lineageID, parent string, seq int, kind StepKind) *StepRecord {
	t.Helper()
	id, err := NewStepID()
	if err != nil {
		t.Fatalf("NewStepID: %v", err)
	}
	s := &StepRecord{
		Schema:       SchemaStepRecord,
		StepID:       id,
		LineageID:    lineageID,
		ParentStepID: parent,
		Sequence:     seq,
		Kind:         kind,
		Provider:     "claude",
		Model:        "m",
		PromptHash:   governance.HashString("prompt"),
		OutputHash:   governance.HashString("out"),
		Output:       "out",
		DurationMs:   10,
		StartedAt:    time.Now().UTC(),
	}
	s.Seal()
	return s
}

func TestStepRecordSealAndVerify(t *testing.T) {
	s := mkStep(t, "lin-1", "", 0, StepKindOrchestrator)
	if err := s.Verify(); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if s.Identity == "" || s.SealedAt.IsZero() {
		t.Fatal("expected Identity and SealedAt to be set")
	}
}

func TestStepRecordVerifyDetectsOutputTampering(t *testing.T) {
	s := mkStep(t, "lin-1", "", 0, StepKindOrchestrator)
	s.Output = "tampered"
	if err := s.Verify(); err == nil {
		t.Fatal("expected Verify to fail after tampering")
	}
}

func TestStepRecordSealDeterministic(t *testing.T) {
	fixed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	mk := func() *StepRecord {
		s := &StepRecord{
			Schema:       SchemaStepRecord,
			StepID:       "s_fixedid00000000",
			LineageID:    "lin-1",
			ParentStepID: "",
			Sequence:     0,
			Kind:         StepKindOrchestrator,
			Provider:     "claude",
			Model:        "m",
			PromptHash:   governance.HashString("prompt"),
			OutputHash:   governance.HashString("out"),
			Output:       "out",
			DurationMs:   10,
			StartedAt:    fixed,
		}
		s.Seal()
		return s
	}
	a, b := mk(), mk()
	if a.Identity != b.Identity {
		t.Fatal("expected equal Identity for equal content")
	}
}

func TestStepRecordLegacyIdentityStillVerifies(t *testing.T) {
	fixed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := &StepRecord{
		Schema: SchemaStepRecord, StepID: "s_legacy", LineageID: "lin-legacy",
		Sequence: 0, Kind: StepKindOrchestrator, Provider: "claude", Model: "m",
		PromptHash: governance.HashString("prompt"), OutputHash: governance.HashString("out"),
		Output: "out", DurationMs: 10, StartedAt: fixed,
	}
	// This is the pre-telemetry canonical preimage used by persisted receipts.
	outputHash := sha256.Sum256([]byte(s.Output))
	preimage := fmt.Sprintf("schema=%s|step=%s|lineage=%s|parent=%s|seq=%d|kind=%s|lens=%s|provider=%s|model=%s|prompt=%s|out_sha=%s|tin=%d|tout=%d|cost=%.6f|dur=%d|started=%s|changed=%d|findings=%s",
		s.Schema, s.StepID, s.LineageID, s.ParentStepID, s.Sequence, s.Kind, s.Lens,
		s.Provider, s.Model, s.PromptHash, hex.EncodeToString(outputHash[:]), s.TokensIn,
		s.TokensOut, s.CostUSD, s.DurationMs, s.StartedAt.UTC().Format(time.RFC3339Nano),
		s.ChangedLines, canonicalFindings(s.Findings))
	sum := sha256.Sum256([]byte(preimage))
	s.Identity = hex.EncodeToString(sum[:])
	if err := s.Verify(); err != nil {
		t.Fatalf("legacy receipt identity must remain verifiable: %v", err)
	}
}

func TestStepRecordLegacyJSONDecodesWithoutMeasurementFlags(t *testing.T) {
	fixed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	legacy := &StepRecord{
		Schema: SchemaStepRecord, StepID: "s_legacy_json", LineageID: "lin-legacy-json",
		Sequence: 0, Kind: StepKindOrchestrator, Provider: "claude", Model: "m",
		PromptHash: governance.HashString("prompt"), OutputHash: governance.HashString("out"),
		Output: "out", TokensIn: 12, TokensOut: 4, CostUSD: 0.25, DurationMs: 10, StartedAt: fixed,
	}
	legacy.Seal() // No provenance flags: this is the legacy identity preimage.

	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy step: %v", err)
	}
	if strings.Contains(string(raw), "tokens_in_measured") || strings.Contains(string(raw), "tokens_out_measured") || strings.Contains(string(raw), "cost_measured") {
		t.Fatalf("legacy JSON unexpectedly contains measurement fields: %s", raw)
	}

	var decoded StepRecord
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal legacy step: %v", err)
	}
	if decoded.TokensIn != 12 || decoded.TokensOut != 4 || decoded.CostUSD != 0.25 {
		t.Fatalf("legacy metrics changed on decode: %+v", decoded)
	}
	if decoded.TokensInMeasured != nil || decoded.TokensOutMeasured != nil || decoded.CostMeasured != nil {
		t.Fatalf("absent legacy measurement flags must remain unknown: %+v", decoded)
	}
	if err := decoded.Verify(); err != nil {
		t.Fatalf("legacy identity must verify after JSON decode: %v", err)
	}
}

func TestStepRecordMeasuredIdentityIsDeterministic(t *testing.T) {
	fixed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	makeRecord := func() *StepRecord {
		in, out, cost := true, false, true
		s := &StepRecord{
			Schema: SchemaStepRecord, StepID: "s_measured", LineageID: "lin-measured",
			Sequence: 0, Kind: StepKindOrchestrator, Provider: "claude", Model: "m",
			PromptHash: governance.HashString("prompt"), OutputHash: governance.HashString("out"),
			Output: "out", DurationMs: 10, StartedAt: fixed,
			TokensInMeasured: &in, TokensOutMeasured: &out, CostMeasured: &cost,
		}
		s.Seal()
		return s
	}
	if first, second := makeRecord(), makeRecord(); first.Identity != second.Identity {
		t.Fatalf("measured receipt identity must be deterministic: %q != %q", first.Identity, second.Identity)
	}
}

func TestStepRecordPackageProvenanceIsAdditive(t *testing.T) {
	legacy := mkStep(t, "lin-pkg", "", 0, StepKindImplementer)
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy step: %v", err)
	}
	if strings.Contains(string(raw), "package_id") || strings.Contains(string(raw), "package_ref") {
		t.Fatalf("legacy step JSON gained package fields: %s", raw)
	}
	var decoded StepRecord
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal legacy step: %v", err)
	}
	if decoded.PackageID != "" || decoded.PackageRef != nil {
		t.Fatalf("absent package provenance must decode empty: %+v", decoded)
	}
	if err := decoded.Verify(); err != nil {
		t.Fatalf("legacy identity must verify after JSON decode: %v", err)
	}

	ref := sdomain.ArtifactRef{
		Schema: sdomain.ArtifactRefSchemaV1, Owner: "context",
		Hash: sdomain.ArtifactHash([]byte("manifest")), MediaType: "application/json",
		Size: 8, CreatedAt: decoded.StartedAt,
	}
	withPackage := decoded
	withPackage.PackageID = "pkg_1"
	withPackage.PackageRef = &ref
	withPackage.Seal()
	if withPackage.Identity == legacy.Identity {
		t.Fatal("recording the manifest must change the identity")
	}
	if err := withPackage.Verify(); err != nil {
		t.Fatalf("step with manifest does not verify: %v", err)
	}
}

func TestLensResultValidate(t *testing.T) {
	id, _ := NewFindingID()
	good := Finding{
		ID: id, Lens: LensSpecsContract, Location: "x.go:1", Severity: SeverityMajor,
	}
	bad := good
	bad.Lens = Lens("nope")

	if err := (LensResult{Lens: LensSpecsContract, Findings: []Finding{good}}).Validate(); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
	if err := (LensResult{Lens: LensSpecsContract, Findings: []Finding{bad}}).Validate(); err == nil {
		t.Fatal("expected error for bad finding")
	}
}

func TestReceiptValidateRequiresTerminalState(t *testing.T) {
	r := Receipt{
		Schema:        SchemaReceipt,
		LineageID:     "lin-1",
		TerminalState: sdomain.StatePlanning,
	}
	if err := r.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if err := r.Validate(); err == nil {
		t.Fatal("expected error for non-terminal state")
	}
	r.TerminalState = sdomain.StateApproved
	if err := r.Seal(); err != nil {
		t.Fatalf("Seal approved receipt: %v", err)
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("expected valid, got %v", err)
	}
}

func TestReceiptValidateRequiresSchemaID(t *testing.T) {
	r := Receipt{
		LineageID:     "lin-1",
		TerminalState: sdomain.StateApproved,
	}
	if err := r.Validate(); err == nil {
		t.Fatal("expected schema mismatch error")
	}
}

func TestReceiptValidateRejectsUnknownLens(t *testing.T) {
	r := Receipt{
		Schema:         SchemaReceipt,
		LineageID:      "lin-1",
		TerminalState:  sdomain.StateApproved,
		SelectedLenses: []string{"review-foo"},
	}
	if err := r.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if err := r.Validate(); err == nil {
		t.Fatal("expected unknown lens error")
	}
}

func TestReceiptUsesPandorxSchemaAndSealsCanonicalPayload(t *testing.T) {
	r := Receipt{
		Schema:         SchemaReceipt,
		LineageID:      "lin-native",
		TerminalState:  sdomain.StateApproved,
		SelectedLenses: []string{string(LensSpecsContract)},
		LensResults:    []LensResult{{Lens: LensSpecsContract}},
	}
	if SchemaReceipt != "pandorx.review-receipt/v1" {
		t.Fatalf("SchemaReceipt = %q", SchemaReceipt)
	}
	if err := r.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !strings.HasPrefix(r.ReceiptHash, "sha256:") {
		t.Fatalf("receipt_hash = %q, want sha256 digest", r.ReceiptHash)
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("Validate sealed receipt: %v", err)
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal sealed receipt: %v", err)
	}
	var decoded Receipt
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal sealed receipt: %v", err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("Validate round-tripped receipt: %v", err)
	}

	decoded.LensResults[0].Lens = LensSecurityResilience
	if err := decoded.Validate(); err == nil {
		t.Fatal("Validate accepted a receipt whose lens evidence changed after sealing")
	}
}

func TestLegacyReceiptCanStillBeDecodedAndInspected(t *testing.T) {
	r := Receipt{
		Schema:         legacySchemaReceipt,
		LineageID:      "lin-legacy",
		TerminalState:  sdomain.StateApproved,
		SelectedLenses: []string{"review-risk", "review-resilience"},
		LensResults: []LensResult{{
			Lens: Lens("review-risk"),
		}},
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal legacy receipt: %v", err)
	}
	var decoded Receipt
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode legacy receipt: %v", err)
	}
	if decoded.Schema != legacySchemaReceipt {
		t.Fatalf("legacy schema changed while decoding: %q", decoded.Schema)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("Validate legacy receipt: %v", err)
	}
}

// TestReceiptWithoutExecutionKeepsItsHash pins ADR 0046 D7: the optional
// aggregate does not change the hash of a receipt written before it existed.
func TestReceiptWithoutExecutionKeepsItsHash(t *testing.T) {
	legacy := Receipt{Schema: SchemaReceipt, LineageID: "lin-old", TerminalState: sdomain.StateApproved}
	raw, err := json.Marshal(legacy)
	if err != nil || strings.Contains(string(raw), "execution") {
		t.Fatalf("legacy payload = %s, err = %v", raw, err)
	}
	sum := sha256.Sum256(raw)
	var decoded Receipt
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded.ReceiptHash = "sha256:" + hex.EncodeToString(sum[:])
	if err := decoded.Validate(); err != nil {
		t.Fatalf("a pre-aggregate receipt stopped validating: %v", err)
	}
}
