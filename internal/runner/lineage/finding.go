package lineage

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// Severity is the typed impact assessment a Finding carries.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityMinor    Severity = "minor"
	SeverityMajor    Severity = "major"
	SeverityCritical Severity = "critical"
)

// Valid reports whether s is a known severity.
func (s Severity) Valid() bool {
	switch s {
	case SeverityInfo, SeverityMinor, SeverityMajor, SeverityCritical:
		return true
	}
	return false
}

// ParseSeverity parses a severity string case-insensitively.
func ParseSeverity(s string) (Severity, error) {
	v := Severity(strings.ToLower(strings.TrimSpace(s)))
	if !v.Valid() {
		return "", fmt.Errorf("unknown severity %q (valid: info|minor|major|critical)", s)
	}
	return v, nil
}

// EvidenceClass is the typed classification of how strong the evidence
// supporting a Finding is. Mirrors gentle-ai's EvidenceClass taxonomy.
type EvidenceClass string

const (
	// EvidenceClassDirect means the reviewer produced the failing output
	// themselves (e.g. it ran the code and observed the failure).
	EvidenceClassDirect EvidenceClass = "direct"
	// EvidenceClassIndirect means the reviewer inferred the issue from
	// patterns (code reading, similar past bugs, conventions).
	EvidenceClassIndirect EvidenceClass = "indirect"
	// EvidenceClassHeuristic means the issue was raised by a static rule
	// or linter, not by reasoning.
	EvidenceClassHeuristic EvidenceClass = "heuristic"
)

// Valid reports whether e is a known evidence class.
func (e EvidenceClass) Valid() bool {
	switch e {
	case EvidenceClassDirect, EvidenceClassIndirect, EvidenceClassHeuristic:
		return true
	}
	return false
}

// CausalDisposition describes how the finding relates to the change under
// review. Mirrors gentle-ai's CausalDisposition.
type CausalDisposition string

const (
	// CausalIntroduced means the change introduced the issue.
	CausalIntroduced CausalDisposition = "introduced"
	// CausalBehaviorActivated means pre-existing code now exhibits a bug
	// because of the change's interactions.
	CausalBehaviorActivated CausalDisposition = "behavior_activated"
	// CausalWorsened means a pre-existing minor issue is now worse.
	CausalWorsened CausalDisposition = "worsened"
	// CausalPreExisting means the issue was already present and the change
	// neither caused nor worsened it.
	CausalPreExisting CausalDisposition = "pre_existing"
)

// Valid reports whether c is a known disposition.
func (c CausalDisposition) Valid() bool {
	switch c {
	case CausalIntroduced, CausalBehaviorActivated, CausalWorsened, CausalPreExisting:
		return true
	}
	return false
}

// Finding is one structured observation emitted by a lens during review.
// The shape mirrors gentle-ai/reviewtransaction.Finding so the same JSON
// schemas validate both systems.
type Finding struct {
	ID                string            `json:"id"`
	Lens              Lens              `json:"lens"`
	Location          string            `json:"location"`
	Severity          Severity          `json:"severity"`
	Claim             string            `json:"claim"`
	ProofRefs         []string          `json:"proof_refs,omitempty"`
	Evidence          string            `json:"evidence,omitempty"`
	EvidenceClass     EvidenceClass     `json:"evidence_class,omitempty"`
	CausalDisposition CausalDisposition `json:"causal_disposition,omitempty"`
}

// Validate enforces the structural invariants a Finding must satisfy before
// being attached to a LensResult:
//
//   - ID is a non-empty "f_" prefix + 16 hex chars (gentle-ai convention)
//   - Lens is one of SupportedLenses
//   - Location is non-empty and matches a coarse file:line pattern
//   - Severity is valid
//   - EvidenceClass is valid when non-empty
//   - CausalDisposition is valid when non-empty
func (f Finding) Validate() error {
	if !findingIDPattern.MatchString(f.ID) {
		return fmt.Errorf("finding: ID %q must match pattern f_[0-9a-f]{16}", f.ID)
	}
	if !f.Lens.Valid() {
		return fmt.Errorf("finding: lens %q invalid", f.Lens)
	}
	if strings.TrimSpace(f.Location) == "" {
		return fmt.Errorf("finding: location is required")
	}
	if !locationPattern.MatchString(f.Location) {
		return fmt.Errorf("finding: location %q must match path:line pattern", f.Location)
	}
	if !f.Severity.Valid() {
		return fmt.Errorf("finding: severity %q invalid", f.Severity)
	}
	if f.EvidenceClass != "" && !f.EvidenceClass.Valid() {
		return fmt.Errorf("finding: evidence_class %q invalid", f.EvidenceClass)
	}
	if f.CausalDisposition != "" && !f.CausalDisposition.Valid() {
		return fmt.Errorf("finding: causal_disposition %q invalid", f.CausalDisposition)
	}
	return nil
}

// findingIDPattern matches "f_" followed by 16 lowercase hex characters.
// gentle-ai uses the same convention so finding ids are stable across
// systems.
var findingIDPattern = regexp.MustCompile(`^f_[0-9a-f]{16}$`)

// locationPattern accepts "<path>:<line>" with line >= 1, or just "<path>"
// for findings without a concrete location.
var locationPattern = regexp.MustCompile(`^[^:]+(:[1-9][0-9]*)?$`)

// NewFindingID generates a fresh finding id with the gentle-ai convention.
// 8 random bytes produce 16 hex chars.
func NewFindingID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "f_" + hex.EncodeToString(b[:]), nil
}
