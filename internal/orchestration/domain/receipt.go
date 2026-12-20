package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// RiskLevel is the typed risk assessment of a candidate under review.
// Mirrors gentle-ai/reviewtransaction.RiskLevel.
type RiskLevel string

const (
	RiskLevelLow      RiskLevel = "low"
	RiskLevelMedium   RiskLevel = "medium"
	RiskLevelHigh     RiskLevel = "high"
	RiskLevelCritical RiskLevel = "critical"
)

// Valid reports whether r is a known risk level.
func (r RiskLevel) Valid() bool {
	switch r {
	case RiskLevelLow, RiskLevelMedium, RiskLevelHigh, RiskLevelCritical:
		return true
	}
	return false
}

// Counters is the cumulative evidence count the Lineage carries. The
// shape mirrors gentle-ai/reviewtransaction.Counters.
type Counters struct {
	// LensesSelected is how many lens slots ran during review.
	LensesSelected int `json:"lenses_selected"`
	// FindingsTotal is the total number of findings across all lens results.
	FindingsTotal int `json:"findings_total"`
	// FindingsCritical / FindingsMajor / FindingsMinor / FindingsInfo
	// partition FindingsTotal by severity.
	FindingsCritical int `json:"findings_critical,omitempty"`
	FindingsMajor    int `json:"findings_major,omitempty"`
	FindingsMinor    int `json:"findings_minor,omitempty"`
	FindingsInfo     int `json:"findings_info,omitempty"`
	// CorrectionAttempts is how many implementer reruns have happened.
	CorrectionAttempts int `json:"correction_attempts"`
	// CorrectionChangedLines is the running total of lines modified
	// during corrections; capped by sdomain.MaxCorrectionChangedLines.
	CorrectionChangedLines int `json:"correction_changed_lines"`
	// OrchestratorTokensIn is the cumulative input tokens consumed by
	// orchestrator steps across the flow.
	OrchestratorTokensIn int `json:"orchestrator_tokens_in,omitempty"`
	// OrchestratorTokensOut is the cumulative output tokens produced by
	// orchestrator steps across the flow.
	OrchestratorTokensOut int `json:"orchestrator_tokens_out,omitempty"`
	// OrchestratorCostUSD is the cumulative cost (USD) of orchestrator
	// steps across the flow.
	OrchestratorCostUSD float64 `json:"orchestrator_cost_usd,omitempty"`
}

// StepKind is what typed role produced a StepRecord.
type StepKind string

const (
	StepKindOrchestrator StepKind = "orchestrator"
	StepKindPlanner      StepKind = "planner"
	StepKindPlanReview   StepKind = "plan_review"
	StepKindImplementer  StepKind = "implementer"
	StepKindLens         StepKind = "lens"
	StepKindCorrection   StepKind = "correction"
)

// ReviewWorkspace binds the reviewed workspace to a paused work step.
type ReviewWorkspace struct {
	Baseline string `json:"baseline"`
	// BaselineRef points at the full baseline observation when the persisted
	// payload keeps it by reference instead of inline. A legacy record has no
	// reference and keeps the whole observation in Baseline, so a reader
	// prefers the reference and falls back to the field (ADR 0047 D5).
	BaselineRef *sdomain.ArtifactRef `json:"baseline_ref,omitempty"`
	StateHash   string               `json:"state_hash"`
}

// StepRecord is one immutable entry in a Lineage. It is the v0.1 pandorx
// equivalent of one provider invocation: orchestrator plan, implementer
// code, or one lens review. Schema ids are pandorx-internal because
// gentle-ai represents the same concept differently (lens context
// emissions vs receipts). A future v0.2 may collapse both schemas.
type StepRecord struct {
	Schema            string           `json:"schema"`
	StepID            string           `json:"step_id"`
	LineageID         string           `json:"lineage_id"`
	ParentStepID      string           `json:"parent_step_id,omitempty"`
	Sequence          int              `json:"sequence"`
	Kind              StepKind         `json:"kind"`
	Lens              Lens             `json:"lens,omitempty"` // empty for non-lens steps
	Provider          string           `json:"provider"`
	Model             string           `json:"model"`
	PromptHash        string           `json:"prompt_hash"`
	OutputHash        string           `json:"output_hash"`
	Output            string           `json:"output"`
	TokensIn          int              `json:"tokens_in,omitempty"`
	TokensOut         int              `json:"tokens_out,omitempty"`
	CostUSD           float64          `json:"cost_usd,omitempty"`
	TokensInMeasured  *bool            `json:"tokens_in_measured,omitempty"`
	TokensOutMeasured *bool            `json:"tokens_out_measured,omitempty"`
	CostMeasured      *bool            `json:"cost_measured,omitempty"`
	DurationMs        int64            `json:"duration_ms"`
	StartedAt         time.Time        `json:"started_at"`
	SealedAt          time.Time        `json:"sealed_at"`
	Identity          string           `json:"identity"`
	Findings          []Finding        `json:"findings,omitempty"`            // only for lens/correction steps
	ChangedLines      int              `json:"changed_lines,omitempty"`       // only for correction steps
	ProviderSessionID string           `json:"provider_session_id,omitempty"` // provider native conversation/session id
	ReviewWorkspace   *ReviewWorkspace `json:"review_workspace,omitempty"`

	// PackageID and PackageRef link the context manifest this step ran with
	// (ADR 0034 §9, ADR 0047 D5). They are additive: a step sealed before
	// them has neither and keeps its identity, while a step with a package
	// records the manifest's prompt_hash in PromptHash and points at the
	// persisted manifest by reference, never at its content.
	PackageID  string               `json:"package_id,omitempty"`
	PackageRef *sdomain.ArtifactRef `json:"package_ref,omitempty"`

	// OutputRef points at the full output in its owner's store and
	// OutputSummary declares how much of it the inline Output keeps. The
	// persistence that bounds the payload writes them; a record read whole
	// has the full Output, and a legacy record has neither field (ADR 0047
	// D5). OutputHash stays the identity of the whole source either way.
	OutputRef     *sdomain.ArtifactRef   `json:"output_ref,omitempty"`
	OutputSummary *sdomain.OutputSummary `json:"output_summary,omitempty"`

	// FailedAttempts lists the provider names that were tried and failed
	// with quota-exhaustion before the step succeeded (or all were exhausted).
	// Empty when no failover was triggered.
	FailedAttempts []string `json:"failed_attempts,omitempty"`
	// FallbackDecisions records the explicit fallback switches as sanitized
	// "from -> to (cause)" lines: provider names and a code, never output.
	FallbackDecisions []string `json:"fallback_decisions,omitempty"`
	// PracticeRefs lists the practice guidelines used in this step.
	PracticeRefs []PracticeRef `json:"practice_refs,omitempty"`

	// EstimatedTokens is the harness's own count of the call (prompt plus
	// output) and EstimateCounter identifies the counter that produced it.
	// They are additive: a legacy step without them stays unknown, never
	// zero, and its seal identity is unchanged (ADR 0046 D3).
	EstimatedTokens int    `json:"estimated_tokens,omitempty"`
	EstimateCounter string `json:"estimate_counter,omitempty"`

	// ProviderSession is the durable identity of the provider handle above:
	// its owner, provider, model and opening date (ADR 0048 D1). It is
	// outside the seal, so a step sealed before it keeps its identity (D9).
	ProviderSession *ProviderSession `json:"provider_session,omitempty"`
}

// ExecutionEntryOfStep projects one step onto the ledger (ADR 0046 D2/D3).
func ExecutionEntryOfStep(step *StepRecord) sdomain.ExecutionEntry {
	measured := step.CostUSD != 0
	if step.CostMeasured != nil {
		measured = *step.CostMeasured
	}
	return sdomain.ExecutionEntry{
		StepID:          step.StepID,
		EstimatedTokens: step.EstimatedTokens,
		CostUSD:         step.CostUSD,
		CostMeasured:    measured,
	}
}

// Seal computes the Identity and SealedAt and writes them onto the record.
// Output is included in the canonical preimage so any tampering is detected
// by Verify(), even if OutputHash is rewritten consistently.
func (s *StepRecord) Seal() {
	outputHash := sha256.Sum256([]byte(s.Output))
	findingsCanonical := canonicalFindings(s.Findings)
	preimage := fmt.Sprintf(
		"schema=%s|step=%s|lineage=%s|parent=%s|seq=%d|kind=%s|lens=%s|"+
			"provider=%s|model=%s|prompt=%s|out_sha=%s|tin=%d|tout=%d|"+
			"cost=%.6f|dur=%d|started=%s|changed=%d|findings=%s",
		s.Schema, s.StepID, s.LineageID, s.ParentStepID, s.Sequence,
		s.Kind, s.Lens, s.Provider, s.Model, s.PromptHash,
		hex.EncodeToString(outputHash[:]), s.TokensIn, s.TokensOut,
		s.CostUSD, s.DurationMs,
		s.StartedAt.UTC().Format(time.RFC3339Nano), s.ChangedLines,
		findingsCanonical,
	)
	// Keep the original canonical identity for records without provenance
	// fields. This preserves hashes of persisted pre-telemetry receipts.
	if s.TokensInMeasured != nil || s.TokensOutMeasured != nil || s.CostMeasured != nil {
		preimage += fmt.Sprintf("|tin_measured=%v|tout_measured=%v|cost_measured=%v",
			measurementFlag(s.TokensInMeasured), measurementFlag(s.TokensOutMeasured), measurementFlag(s.CostMeasured))
	}
	// The own estimate is additive: a legacy record without it keeps its
	// original identity, and a record that carries it seals the value it was
	// counted with (ADR 0046 D3).
	if s.EstimatedTokens > 0 || s.EstimateCounter != "" {
		preimage += fmt.Sprintf("|estimated_tokens=%d|estimate_counter=%s", s.EstimatedTokens, s.EstimateCounter)
	}
	if s.ReviewWorkspace != nil {
		baselineHash := sha256.Sum256([]byte(s.ReviewWorkspace.Baseline))
		preimage += fmt.Sprintf("|review_baseline=%x|review_workspace=%s", baselineHash, s.ReviewWorkspace.StateHash)
	}
	// Prompt provenance is additive: a step without a package keeps the exact
	// preimage it was sealed with, and a step with one binds the manifest id
	// and the stored object it points at.
	if s.PackageID != "" || s.PackageRef != nil {
		preimage += fmt.Sprintf("|package_id=%s|package_ref=%s", s.PackageID, packageRefIdentity(s.PackageRef))
	}
	sum := sha256.Sum256([]byte(preimage))
	s.Identity = hex.EncodeToString(sum[:])
	s.SealedAt = time.Now().UTC()
}

func measurementFlag(value *bool) string {
	if value == nil {
		return "unset"
	}
	if *value {
		return "true"
	}
	return "false"
}

// packageRefIdentity is the stable part of a manifest reference: two
// references to the same stored bytes share owner and hash, whatever their
// media type or creation time says.
func packageRefIdentity(ref *sdomain.ArtifactRef) string {
	if ref == nil {
		return ""
	}
	return ref.Owner + "/" + ref.Hash
}

// OutputIsLegacy reports whether the step keeps its whole output inline,
// written before payload bounding existed (ADR 0047 D5). A bounded step
// carries a reference and a summary instead.
func (s *StepRecord) OutputIsLegacy() bool {
	return s != nil && s.OutputRef == nil && s.OutputSummary == nil
}

// Verify recomputes the Identity and reports whether it matches. Returns
// nil on success.
func (s *StepRecord) Verify() error {
	if s.Identity == "" {
		return fmt.Errorf("step_record: not sealed (empty identity)")
	}
	clone := *s
	clone.Identity = ""
	clone.SealedAt = time.Time{}
	clone.Seal()
	if clone.Identity != s.Identity {
		return fmt.Errorf("step_record: identity mismatch")
	}
	return nil
}

// canonicalFindings returns a deterministic string representation of the
// findings for inclusion in the canonical preimage. Order is stable and
// each finding's own Validate() must hold; an invalid finding produces a
// sentinel so the hash differs.
func canonicalFindings(findings []Finding) string {
	if len(findings) == 0 {
		return ""
	}
	parts := make([]string, 0, len(findings))
	for _, f := range findings {
		if err := f.Validate(); err != nil {
			parts = append(parts, "INVALID")
			continue
		}
		proof := strings.Join(f.ProofRefs, ",")
		parts = append(parts, fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s",
			f.ID, f.Lens, f.Location, f.Severity, f.Claim,
			proof, f.EvidenceClass, f.CausalDisposition))
	}
	return strings.Join(parts, ";")
}

// LensResult is the per-lens outcome included in the terminal Receipt.
// Shape matches gentle-ai/reviewtransaction.LensResult.
type LensResult struct {
	Lens     Lens      `json:"lens"`
	Findings []Finding `json:"findings"`
}

// PracticeRef records one practice guideline used during a flow run.
type PracticeRef struct {
	ID   string `json:"id"`   // "practice:<profile>:<guideline_name>"
	Hash string `json:"hash"` // SHA-256 hex of the guideline content
}

// Validate returns an error if any Finding inside the result is invalid.
func (lr LensResult) Validate() error {
	if !lr.Lens.Valid() {
		return fmt.Errorf("lens_result: lens %q invalid", lr.Lens)
	}
	for _, f := range lr.Findings {
		if err := f.Validate(); err != nil {
			return fmt.Errorf("lens_result: %w", err)
		}
	}
	return nil
}

// CountsFindings returns the cumulative count breakdown for the result.
func (lr LensResult) CountsFindings() (total, critical, major, minor, info int) {
	for _, f := range lr.Findings {
		total++
		switch f.Severity {
		case SeverityCritical:
			critical++
		case SeverityMajor:
			major++
		case SeverityMinor:
			minor++
		case SeverityInfo:
			info++
		}
	}
	return
}

// Receipt is the terminal artifact of a Lineage. Newly emitted receipts use
// SchemaReceipt. LegacySchemaReceipt remains decodable and validatable so
// persisted historical lineages can still be inspected.
type Receipt struct {
	Schema               string                            `json:"schema"`
	LineageID            string                            `json:"lineage_id"`
	Generation           int                               `json:"generation"`
	PathsDigest          string                            `json:"paths_digest"`
	FixDeltaHash         string                            `json:"fix_delta_hash"`
	PolicyHash           string                            `json:"policy_hash"`
	LedgerHash           string                            `json:"ledger_hash"`
	EvidenceHash         string                            `json:"evidence_hash"`
	Counters             Counters                          `json:"counters"`
	RiskLevel            RiskLevel                         `json:"risk_level,omitempty"`
	SelectedLenses       []string                          `json:"selected_lenses,omitempty"`
	LensResults          []LensResult                      `json:"lens_results,omitempty"`
	ResolvedCapabilities []governance.ResolvedCapabilities `json:"resolved_capabilities,omitempty"`
	TerminalState        sdomain.State                     `json:"terminal_state"`
	CorrectionAttempts   int                               `json:"correction_attempts"`
	ChangedLines         int                               `json:"changed_lines,omitempty"`
	PracticeRefs         []PracticeRef                     `json:"practice_refs,omitempty"`
	PracticesDigest      string                            `json:"practices_digest"`
	// OrchestratorCostUSD is the cumulative cost (USD) of orchestrator steps
	// across the flow. It mirrors Counters.OrchestratorCostUSD for quick
	// access in the terminal artifact.
	OrchestratorCostUSD float64 `json:"orchestrator_cost_usd,omitempty"`
	// OrchestratorTokensIn is the cumulative input tokens consumed by
	// orchestrator steps across the flow.
	OrchestratorTokensIn int `json:"orchestrator_tokens_in,omitempty"`
	// OrchestratorTokensOut is the cumulative output tokens produced by
	// orchestrator steps across the flow.
	OrchestratorTokensOut int `json:"orchestrator_tokens_out,omitempty"`
	// Execution is the additive aggregate of the execution ledger (budget,
	// consumed and remaining; measured, estimated and unknown). Receipts
	// written before it existed omit it and keep their hash; the orchestrator
	// fields above are untouched (ADR 0046 D7).
	Execution *sdomain.ExecutionReport `json:"execution,omitempty"`
	// ReceiptHash seals the canonical JSON representation of every receipt
	// field except ReceiptHash itself. It is empty only for legacy receipts.
	ReceiptHash string `json:"receipt_hash,omitempty"`
}

// Seal computes and stores the immutable digest for a newly emitted receipt.
func (r *Receipt) Seal() error {
	if r == nil {
		return fmt.Errorf("receipt: cannot seal nil receipt")
	}
	if r.Schema != SchemaReceipt {
		return fmt.Errorf("receipt: cannot seal schema %q as a new Pandorx receipt", r.Schema)
	}
	digest, err := r.computeReceiptHash()
	if err != nil {
		return fmt.Errorf("receipt: compute digest: %w", err)
	}
	r.ReceiptHash = digest
	return nil
}

func (r Receipt) computeReceiptHash() (string, error) {
	r.ReceiptHash = ""
	canonical, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Validate enforces the schema, terminal-state, evidence, and digest
// invariants. Legacy receipts remain validatable but cannot be newly sealed.
//
//   - new receipts use SchemaReceipt and carry a verifiable receipt_hash
//   - LineageID non-empty
//   - TerminalState is one of sdomain.StateApproved / sdomain.StateEscalated / sdomain.StateInvalidated
//   - every SelectedLenses entry is a valid Lens
//   - every LensResult inside LensResults is structurally valid
func (r Receipt) Validate() error {
	legacy := false
	switch r.Schema {
	case SchemaReceipt:
		if strings.TrimSpace(r.ReceiptHash) == "" {
			return fmt.Errorf("receipt: receipt_hash required")
		}
		want, err := r.computeReceiptHash()
		if err != nil {
			return fmt.Errorf("receipt: compute digest: %w", err)
		}
		if r.ReceiptHash != want {
			return fmt.Errorf("receipt: digest mismatch")
		}
	case legacySchemaReceipt:
		// Historical receipts predate receipt_hash and use lens identifiers
		// that are not part of the current Pandorx lens catalog. Preserve them
		// for inspection without applying current-schema validation rules.
		legacy = true
	default:
		return fmt.Errorf("receipt: schema %q != %q", r.Schema, SchemaReceipt)
	}
	if strings.TrimSpace(r.LineageID) == "" {
		return fmt.Errorf("receipt: lineage_id required")
	}
	switch r.TerminalState {
	case sdomain.StateApproved, sdomain.StateEscalated, sdomain.StateInvalidated:
		// ok
	default:
		return fmt.Errorf("receipt: terminal_state %q not terminal", r.TerminalState)
	}
	if legacy {
		return nil
	}
	for _, l := range r.SelectedLenses {
		if !Lens(l).Valid() {
			return fmt.Errorf("receipt: selected_lenses contains unknown lens %q", l)
		}
	}
	for _, lr := range r.LensResults {
		if err := lr.Validate(); err != nil {
			return fmt.Errorf("receipt: %w", err)
		}
	}
	if r.RiskLevel != "" && !r.RiskLevel.Valid() {
		return fmt.Errorf("receipt: risk_level %q invalid", r.RiskLevel)
	}
	return nil
}
