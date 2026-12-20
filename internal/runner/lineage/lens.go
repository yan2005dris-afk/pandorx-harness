// Package lineage holds the core types of pandorx: lens enums, state
// machine, findings, step records, and lineage artifacts compatible with
// the gentle-ai review-integration v2 contract where applicable.
//
// Schema IDs in this package follow the gentle-ai convention so artifacts
// emitted by pandorx are interoperable with the gentle-ai ecosystem.
package lineage

import (
	"fmt"
	"strings"
)

// Lens is the typed perspective a reviewer step takes on an artifact.
//
// The canonical set is the five Pandorx native lenses declared by ADR 0024:
//
//	"specs-contract"          : every specification S1..Sn of the plan has
//	                            observable verification evidence, and the
//	                            input/output contracts of the plan hold.
//	"reuse-cohesion"          : the change reuses what the repository already
//	                            has instead of reinventing it.
//	"complexity-clarity"      : functions stay short, single-purpose and
//	                            readable.
//	"security-resilience"     : validation is strict, failures are closed,
//	                            credentials stay safe.
//	"adversarial-invariants"  : boundary conditions, concurrency and the
//	                            declared domain invariants hold.
//
// A single reviewer step may emit zero, one, or many LensResults, each
// tagged with its Lens so a downstream tool can filter findings by
// perspective.
type Lens string

const (
	// The five Pandorx native lenses (ADR 0024). These are canonical.
	LensSpecsContract         Lens = "specs-contract"
	LensReuseCohesion         Lens = "reuse-cohesion"
	LensComplexityClarity     Lens = "complexity-clarity"
	LensSecurityResilience    Lens = "security-resilience"
	LensAdversarialInvariants Lens = "adversarial-invariants"

	// Domain lenses (ADR 0029). These are valid review perspectives scoped
	// to specific project types (e.g., frontend). They are NOT native: a
	// profile must declare them explicitly for them to run.
	LensA11y        Lens = "a11y"
	LensResponsive  Lens = "responsive"
	LensPerformance Lens = "performance"
)

// NativeLenses returns the five Pandorx native review lenses, in the order
// ADR 0024 declares them.
func NativeLenses() []Lens {
	return []Lens{
		LensSpecsContract,
		LensReuseCohesion,
		LensComplexityClarity,
		LensSecurityResilience,
		LensAdversarialInvariants,
	}
}

// DomainLenses returns the domain-specific review lenses declared by ADR 0029.
// These lenses are valid but not native: a profile must declare them explicitly.
func DomainLenses() []Lens {
	return []Lens{
		LensA11y,
		LensResponsive,
		LensPerformance,
	}
}

// SupportedLenses returns every lens pandorx can label: the five canonical
// native lenses plus any domain lenses declared by ADR 0029. The returned
// slice is fresh on every call, so callers may mutate it freely.
func SupportedLenses() []Lens {
	native := NativeLenses()
	domain := DomainLenses()
	out := make([]Lens, 0, len(native)+len(domain))
	out = append(out, native...)
	out = append(out, domain...)
	return out
}

// AllLensStrings returns the same list as SupportedLenses but with plain
// strings, for convenience when matching gentle-ai's stringly-typed slices.
func AllLensStrings() []string {
	supported := SupportedLenses()
	out := make([]string, len(supported))
	for i, l := range supported {
		out[i] = string(l)
	}
	return out
}

// Valid reports whether l is one of the known lenses.
func (l Lens) Valid() bool {
	for _, x := range SupportedLenses() {
		if x == l {
			return true
		}
	}
	return false
}

// Native reports whether l is one of the Pandorx native lenses.
func (l Lens) Native() bool {
	for _, x := range NativeLenses() {
		if x == l {
			return true
		}
	}
	return false
}

// Mandate returns the one-sentence mandate of the lens: what the lens is
// responsible for looking at. Empty for an unknown lens.
func (l Lens) Mandate() string {
	switch l {
	case LensSpecsContract:
		return "Checks that every specification S1..Sn of the plan has observable verification evidence, and that the input and output contracts of the plan are honored. Map each spec to a relevant observable check and flag missing or irrelevant evidence. When the plan declares a refactor behavior-neutral, the review compares the behavior before and after against the values it replaces, and a value that changed without a spec saying so is a finding." +
			" " + VerificationEvidenceInstructions +
			" Treat missing evidence as an unresolved check, never as a reproducible defect or proof of success. For a required inconclusive gate, emit a critical verification blocker in the findings so the flow escalates without a code correction. Identify it as an evidence gap, request a rerun or human decision, and preserve the command or job, observed result, and any output link in the finding evidence."
	case LensReuseCohesion:
		return "Checks that the change reuses the components the repository already has instead of reinventing them, and that it does not duplicate logic that belongs in a shared helper."
	case LensComplexityClarity:
		return "Checks that functions stay short, single-purpose and readable, and flags monster methods and deep nesting that need decomposition."
	case LensSecurityResilience:
		return "Checks that the change validates strictly, fails closed, keeps credentials safe, bounds sandbox operations and degrades gracefully when something fails."
	case LensAdversarialInvariants:
		return "Checks boundary conditions, concurrency and race conditions, and the declared domain invariants, including property-based verification where the invariants are stated."
	// Domain lenses (ADR 0029).
	case LensA11y:
		return "Checks accessibility compliance: WCAG criteria, semantic HTML, ARIA attributes, and keyboard navigation."
	case LensResponsive:
		return "Checks responsive design: breakpoints, fluid layouts, mobile-first patterns, and viewport handling."
	case LensPerformance:
		return "Checks frontend performance: bundle size, lazy loading, render optimization, and asset strategies."
	default:
		return ""
	}
}

// String satisfies fmt.Stringer.
func (l Lens) String() string { return string(l) }

// ParseLens parses a lens string case-insensitively. Returns an error if
// the string is empty or unknown; this makes typo'd lens names loud at
// flow-load time instead of silent at runtime.
func ParseLens(s string) (Lens, error) {
	normalized := strings.ToLower(strings.TrimSpace(s))
	if normalized == "" {
		return "", fmt.Errorf("empty lens")
	}
	l := Lens(normalized)
	if !l.Valid() {
		return "", fmt.Errorf("unknown lens %q (valid: %v)", s, SupportedLenses())
	}
	return l, nil
}

// Schema identifiers used across the domain. New Pandorx receipts use an
// independently versioned contract. Other integration schemas remain
// compatible with their existing Gentle AI contracts.
const (
	// SchemaReceipt is the canonical schema id for newly emitted Pandorx
	// lineage terminal artifacts.
	SchemaReceipt = "pandorx.review-receipt/v1"
	// legacySchemaReceipt identifies persisted receipts from the previous
	// Gentle AI-compatible format. It is accepted for historical reads only.
	legacySchemaReceipt = "gentle-ai.review-receipt/v1"

	// SchemaCorrectionPlanRequest is the schema id for a structured
	// correction plan request, compatible with
	// gentle-ai/review-correction-plan-request/v1.
	SchemaCorrectionPlanRequest = "gentle-ai.review-correction-plan-request/v1"

	// SchemaLensContextEmission is the schema id for a lens context
	// emission, compatible with gentle-ai/review-lens-context-emission/v1.
	SchemaLensContextEmission = "gentle-ai.review-lens-context-emission/v1"

	// SchemaStepRecord is a pandorx-internal schema id for one step in a
	// lineage (orchestrator, implementer, or a single lens). It is NOT
	// part of the gentle-ai contract; gentle-ai represents the equivalent
	// inside LensResult / LensContextEmission. We keep it explicit so the
	// lineage trace is self-describing.
	SchemaStepRecord = "pandorx.step-record/v1"
)
