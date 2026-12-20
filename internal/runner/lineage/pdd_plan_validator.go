package lineage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// MaxPlanFileSize defines the maximum allowed file size for reading a plan (2MB).
const MaxPlanFileSize = 2 * 1024 * 1024

// CanonicalSection defines a canonical plan section rule.
type CanonicalSection struct {
	Number int
	Prefix string
	Name   string
}

// CanonicalSections is the ordered list of 7 canonical sections required in a PDD plan.md.
var CanonicalSections = []CanonicalSection{
	{Number: 1, Prefix: "1.", Name: "Descripción y alcance"},
	{Number: 2, Prefix: "2.", Name: "Dependencias previas"},
	{Number: 3, Prefix: "3.", Name: "Specs numeradas"},
	{Number: 4, Prefix: "4.", Name: "Contrato de entrada"},
	{Number: 5, Prefix: "5.", Name: "Contrato de salida"},
	{Number: 6, Prefix: "6.", Name: "Seguridad y resiliencia"},
	{Number: 7, Prefix: "7.", Name: "Archivos afectados"},
}

// h2HeaderRe matches any Markdown H2 heading (starts with "## ").
var h2HeaderRe = regexp.MustCompile(`^##\s+(.+)$`)

// anyHeaderRe matches any Markdown heading (# through ######).
var anyHeaderRe = regexp.MustCompile(`^(#{1,6})\s+(.+)$`)

// PlanValidationError represents a validation error on plan structure.
type PlanValidationError struct {
	Message string
}

func (e *PlanValidationError) Error() string {
	return e.Message
}

// Task sizing taxonomy (Issue #240).
const (
	TaskSizeTrivial    = "S"
	TaskSizeStandard   = "M"
	TaskSizeLarge      = "L"
	TaskSizeExtraLarge = "XL"
)

// TaskSizing holds the delivery metadata parsed from plan Section 1.
type TaskSizing struct {
	// Size is normalized to S, M, L, XL, or "" when not declared.
	Size string
	// EstimatedLines is the first number found in the size line, or 0.
	EstimatedLines int
	// DeliveryStrategy is the raw value after "Estrategia de entrega:".
	DeliveryStrategy string
	// RequiresStacked is true when the size implies stacked PR delivery.
	RequiresStacked bool
}

// HasSize reports whether a Tamaño estimado line was declared.
func (s TaskSizing) HasSize() bool { return s.Size != "" }

// HasDelivery reports whether an Estrategia de entrega line was declared.
func (s TaskSizing) HasDelivery() bool { return strings.TrimSpace(s.DeliveryStrategy) != "" }

// isStackedDelivery reports whether the delivery strategy declares stacked
// PRs or Work Unit decomposition (gh-stack / chained PRs).
func isStackedDelivery(strategy string) bool {
	lower := strings.ToLower(strategy)
	return strings.Contains(lower, "stacked") ||
		strings.Contains(lower, "work unit") ||
		strings.Contains(lower, "gh-stack") ||
		strings.Contains(lower, "chained") ||
		strings.Contains(lower, "descomposici")
}

// IsStackedDelivery reports whether the delivery strategy declares stacked
// PRs or Work Unit decomposition (gh-stack / chained PRs).
func IsStackedDelivery(strategy string) bool {
	return isStackedDelivery(strategy)
}

var (
	tamanoEstimadoRe = regexp.MustCompile(`(?i)(?:Tama[ñn]o estimado|Estimated size)\s*:\s*(.+)`)
	estrategiaRe     = regexp.MustCompile(`(?i)(?:Estrategia de entrega|Delivery strategy)\s*:\s*(.+)`)
	// Size tokens are uppercase letters; case-sensitive on purpose so the
	// "l" in "líneas" (accent breaks the ASCII word boundary) never matches.
	sizeTokenRe      = regexp.MustCompile(`\b(XL|S|M|L)\b`)
	estimatedLinesRe = regexp.MustCompile(`(\d+)`)
)

// sectionOneBody returns the body of Section 1 (between ## 1. and ## 2.).
func sectionOneBody(content string) string {
	lines := strings.Split(content, "\n")
	inSection := false
	var body []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := anyHeaderRe.FindStringSubmatch(trimmed)
		if len(m) == 3 && len(m[1]) == 2 {
			if matchSectionTitle(strings.TrimSpace(m[2]), CanonicalSections[0]) {
				inSection = true
				continue
			}
			if inSection && matchSectionTitle(strings.TrimSpace(m[2]), CanonicalSections[1]) {
				break
			}
			if inSection && strings.HasPrefix(strings.TrimSpace(m[2]), "2.") {
				break
			}
		}
		if inSection {
			body = append(body, line)
		}
	}
	return strings.Join(body, "\n")
}

// ParseTaskSizing extracts task sizing and delivery strategy metadata from
// Section 1 ("Descripción y alcance"). It never errors: absent declarations
// yield empty fields so archived legacy plans keep passing validation.
func ParseTaskSizing(content string) TaskSizing {
	body := sectionOneBody(content)
	var sizing TaskSizing

	if m := tamanoEstimadoRe.FindStringSubmatch(body); len(m) == 2 {
		value := strings.TrimSpace(m[1])
		// Estimated lines: first number mentioned, e.g. "~100-180".
		if n := estimatedLinesRe.FindStringSubmatch(value); len(n) == 2 {
			if v, err := strconv.Atoi(n[1]); err == nil {
				sizing.EstimatedLines = v
			}
		}
		// Prefer explicit token (XL wins over L, etc.).
		if t := sizeTokenRe.FindAllString(value, -1); len(t) > 0 {
			for _, tok := range t {
				u := strings.ToUpper(tok)
				if u == "XL" {
					sizing.Size = TaskSizeExtraLarge
					break
				}
				if u == "L" {
					sizing.Size = TaskSizeLarge
					break
				}
				if u == "M" {
					sizing.Size = TaskSizeStandard
				}
				if u == "S" && sizing.Size == "" {
					sizing.Size = TaskSizeTrivial
				}
			}
		}
		// Fall back to word form.
		if sizing.Size == "" {
			lower := strings.ToLower(value)
			switch {
			case strings.Contains(lower, "extra"):
				sizing.Size = TaskSizeExtraLarge
			case strings.Contains(lower, "large") || strings.Contains(lower, "grande"):
				sizing.Size = TaskSizeLarge
			case strings.Contains(lower, "standard") || strings.Contains(lower, "estándar") || strings.Contains(lower, "estandar"):
				sizing.Size = TaskSizeStandard
			case strings.Contains(lower, "trivial"):
				sizing.Size = TaskSizeTrivial
			}
		}
		// Infer from estimated high-end when no token matched, e.g. ">400".
		if sizing.Size == "" && sizing.EstimatedLines > 400 {
			sizing.Size = TaskSizeLarge
		}
	}

	if m := estrategiaRe.FindStringSubmatch(body); len(m) == 2 {
		sizing.DeliveryStrategy = strings.TrimSpace(m[1])
	}

	sizing.RequiresStacked = sizing.Size == TaskSizeLarge || sizing.Size == TaskSizeExtraLarge || sizing.EstimatedLines > 400
	return sizing
}

// ValidateTaskSizing enforces that large plans (L/XL or >400 lines) declare
// Stacked PRs / Work Unit decomposition. Missing sizing metadata is tolerated
// for backward compatibility with archived plans.
func ValidateTaskSizing(content string) error {
	sizing := ParseTaskSizing(content)
	if !sizing.RequiresStacked {
		return nil
	}
	if !isStackedDelivery(sizing.DeliveryStrategy) {
		return &PlanValidationError{
			Message: fmt.Sprintf("large plan (size %q, ~%d lines) must declare Stacked PRs or Work Unit decomposition in 'Estrategia de entrega', got %q",
				sizing.Size, sizing.EstimatedLines, sizing.DeliveryStrategy),
		}
	}
	return nil
}

// High-risk detection (Issue #242).
var (
	// highRiskFileTokens are the Section 7 markers that indicate a plan
	// touches storage, persistence, or state machinery.
	highRiskFileTokens = []string{"sqlite", "bbolt", "migration", "schema", "state.go"}
	// destructiveTestingKeywords are the Section 6 markers that indicate an
	// explicit Destructive Testing Plan (sandbox / ephemeral / rollback /
	// stress / concurrency / read-only). "destructiv" covers English
	// "destructive" and Spanish "destructiva/destructivo".
	destructiveTestingKeywords = []string{
		"sandbox", "ephemeral", "destructive", "destructiv", "rollback",
		"stress", "concurrency", "read-only", "read only", "readonly",
	}
)

// sectionBodyByNumber returns the body of the given canonical section
// (between its H2 heading and the next canonical H2 heading).
func sectionBodyByNumber(content string, number int) string {
	if number < 1 || number > len(CanonicalSections) {
		return ""
	}
	target := CanonicalSections[number-1]
	lines := strings.Split(content, "\n")
	inSection := false
	var body []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := anyHeaderRe.FindStringSubmatch(trimmed)
		if len(m) == 3 && len(m[1]) == 2 {
			heading := strings.TrimSpace(m[2])
			if matchSectionTitle(heading, target) {
				inSection = true
				continue
			}
			if inSection {
				for _, sec := range CanonicalSections {
					if matchSectionTitle(heading, sec) {
						return strings.Join(body, "\n")
					}
				}
			}
		}
		if inSection {
			body = append(body, line)
		}
	}
	return strings.Join(body, "\n")
}

// SectionBodyByNumber returns the body of the given canonical section
// (between its H2 heading and the next canonical H2 heading).
func SectionBodyByNumber(content string, number int) string {
	return sectionBodyByNumber(content, number)
}

// IsHighRiskPlan reports whether Section 7 ('Archivos afectados') touches
// high-risk storage / state files (sqlite, bbolt, migration, schema,
// state.go).
func IsHighRiskPlan(content string) bool {
	lower := strings.ToLower(sectionBodyByNumber(content, 7))
	for _, tok := range highRiskFileTokens {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// HasDestructiveTestingStrategy reports whether Section 6 ('Seguridad y
// resiliencia') declares a concrete destructive/sandbox testing strategy
// (sandbox, ephemeral, destructive, rollback, stress, concurrency,
// read-only).
func HasDestructiveTestingStrategy(content string) bool {
	lower := strings.ToLower(sectionBodyByNumber(content, 6))
	for _, kw := range destructiveTestingKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// ValidateDestructiveTestingPlan enforces the Issue #242 rule: a plan that
// touches high-risk storage/state files must declare an explicit Destructive
// Testing Plan in Section 6. Callers gate this on strict mode so archived
// legacy plans keep passing non-strict validation.
func ValidateDestructiveTestingPlan(content string) error {
	if !IsHighRiskPlan(content) {
		return nil
	}
	if HasDestructiveTestingStrategy(content) {
		return nil
	}
	return &PlanValidationError{
		Message: "strict validation: plan touches high-risk storage/state files (sqlite, bbolt, migration, schema, state.go) but Section 6 'Seguridad y resiliencia' does not declare a Destructive Testing Plan; add an explicit destructive/sandbox testing strategy (sandbox, ephemeral, destructive, rollback, stress, concurrency, read-only) such as ephemeral sandbox validation, rollback checks, read-only disks, or lock contention tests",
	}
}

// ValidatePlanStrict validates a plan file with strict sizing rules:
// Section 1 must declare both 'Tamaño estimado:' and 'Estrategia de entrega:'.
func ValidatePlanStrict(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() > MaxPlanFileSize {
		return fmt.Errorf("plan file exceeds maximum size limit of %d bytes (was %d bytes)", MaxPlanFileSize, fi.Size())
	}
	lr := io.LimitReader(f, MaxPlanFileSize+1)
	content, err := io.ReadAll(lr)
	if err != nil {
		return err
	}
	if int64(len(content)) > MaxPlanFileSize {
		return fmt.Errorf("plan file exceeds maximum size limit of %d bytes", MaxPlanFileSize)
	}
	return ValidatePlanContentStrict(content)
}

// ValidatePlanContentStrict validates sections plus strict sizing metadata.
// Used by `pandorx plan validate --strict`. It requires Section 1
// to declare both sizing lines, and large plans to declare stacked delivery.
func ValidatePlanContentStrict(content []byte) error {
	return ValidatePlanContentWithOptions(content, true)
}

// ValidatePlanContentWithOptions validates sections and sizing rules.
// With strict=false, missing sizing lines are tolerated for backward
// compatibility with archived plans, but a declared L/XL without stacked
// delivery still fails. With strict=true, both sizing lines are required and
// high-risk plans (Section 7 touches sqlite/bbolt/migration/schema/state.go)
// must declare a Destructive Testing Plan in Section 6.
func ValidatePlanContentWithOptions(content []byte, strict bool) error {
	if _, err := ValidatePlanSections(string(content)); err != nil {
		return err
	}
	sizing := ParseTaskSizing(string(content))
	if strict {
		if !sizing.HasSize() {
			return &PlanValidationError{
				Message: "strict validation: Section 1 must declare 'Tamaño estimado:' (or 'Estimated size:') with value S, M, L, or XL",
			}
		}
		if !sizing.HasDelivery() {
			return &PlanValidationError{
				Message: "strict validation: Section 1 must declare 'Estrategia de entrega:' (or 'Delivery strategy:') with value commit, Single Pull Request, or Stacked PRs",
			}
		}
		if err := ValidateDestructiveTestingPlan(string(content)); err != nil {
			return err
		}
		if err := ValidateADR0020Layout(string(content)); err != nil {
			return err
		}
	}
	return ValidateTaskSizing(string(content))
}

// ValidatePlan validates a plan file located at path.
// It limits file size to MaxPlanFileSize to prevent resource exhaustion.
func ValidatePlan(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() > MaxPlanFileSize {
		return fmt.Errorf("plan file exceeds maximum size limit of %d bytes (was %d bytes)", MaxPlanFileSize, fi.Size())
	}

	lr := io.LimitReader(f, MaxPlanFileSize+1)
	content, err := io.ReadAll(lr)
	if err != nil {
		return err
	}
	if int64(len(content)) > MaxPlanFileSize {
		return fmt.Errorf("plan file exceeds maximum size limit of %d bytes", MaxPlanFileSize)
	}

	return ValidatePlanContent(content)
}

// ValidatePlanContent validates the raw bytes of a plan (non-strict sizing).
// Non-strict tolerates missing sizing lines (archived plans), but still
// rejects a declared L/XL without Stacked PRs / Work Unit decomposition.
func ValidatePlanContent(content []byte) error {
	return ValidatePlanContentWithOptions(content, false)
}

// ValidatePlanSections parses content and checks for the exact, ordered presence
// of the 7 canonical H2 sections. It returns the detected canonical section headings
// or a descriptive error indicating missing, unordered, or non-H2 headings.
func ValidatePlanSections(content string) ([]string, error) {
	if len(strings.TrimSpace(content)) == 0 {
		return nil, &PlanValidationError{Message: "plan content is empty"}
	}

	lines := strings.Split(content, "\n")
	type parsedHeading struct {
		level int
		text  string
		line  int
	}

	var allHeadings []parsedHeading
	for idx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := anyHeaderRe.FindStringSubmatch(trimmed); len(m) == 3 {
			allHeadings = append(allHeadings, parsedHeading{
				level: len(m[1]),
				text:  strings.TrimSpace(m[2]),
				line:  idx + 1,
			})
		}
	}

	// First, check if any canonical section title was defined with a non-H2 heading level.
	for _, h := range allHeadings {
		if h.level != 2 {
			for _, sec := range CanonicalSections {
				if matchSectionTitle(h.text, sec) {
					return nil, &PlanValidationError{
						Message: fmt.Sprintf("canonical section %d (%s) must be an H2 heading ('##'), but found H%d at line %d: %q",
							sec.Number, sec.Name, h.level, h.line, h.text),
					}
				}
			}
		}
	}

	// Filter H2 headings.
	var h2Headings []parsedHeading
	for _, h := range allHeadings {
		if h.level == 2 {
			h2Headings = append(h2Headings, h)
		}
	}

	var matchedSections []string
	expectedIdx := 0

	for _, h := range h2Headings {
		if expectedIdx >= len(CanonicalSections) {
			// All required sections already matched.
			break
		}
		expectedSec := CanonicalSections[expectedIdx]
		if matchSectionTitle(h.text, expectedSec) {
			matchedSections = append(matchedSections, h.text)
			expectedIdx++
			continue
		}

		// Check if this H2 matches any FUTURE or PREVIOUS canonical section out-of-order.
		for idx, sec := range CanonicalSections {
			if matchSectionTitle(h.text, sec) {
				if idx < expectedIdx {
					return nil, &PlanValidationError{
						Message: fmt.Sprintf("duplicate or repeated canonical section %d (%s) at line %d: %q",
							sec.Number, sec.Name, h.line, h.text),
					}
				}
				if idx > expectedIdx {
					return nil, &PlanValidationError{
						Message: fmt.Sprintf("canonical sections are out of order: expected section %d (%s), but encountered section %d (%s) at line %d: %q",
							expectedSec.Number, expectedSec.Name, sec.Number, sec.Name, h.line, h.text),
					}
				}
			}
		}
	}

	if expectedIdx < len(CanonicalSections) {
		missingSec := CanonicalSections[expectedIdx]
		return matchedSections, &PlanValidationError{
			Message: fmt.Sprintf("missing canonical section %d: '## %s %s'",
				missingSec.Number, missingSec.Prefix, missingSec.Name),
		}
	}

	return matchedSections, nil
}

// matchSectionTitle checks if text matches the expected canonical section.
// It handles forms like "1. Descripción y alcance" or "7. Archivos afectados (Rutas reales)".
func matchSectionTitle(text string, sec CanonicalSection) bool {
	clean := strings.TrimSpace(text)
	// Check prefix
	if !strings.HasPrefix(clean, sec.Prefix) {
		return false
	}
	afterPrefix := strings.TrimSpace(strings.TrimPrefix(clean, sec.Prefix))
	// Case-insensitive comparison of section name prefix
	if !strings.HasPrefix(strings.ToLower(afterPrefix), strings.ToLower(sec.Name)) {
		return false
	}
	return true
}

// Dummy check to ensure io and bytes packages are cleanly used if needed
var _ = bytes.Buffer{}
var _ = errors.New

// ADR 0020 layout validation (Issue #286).
//
// ADR 0020 §5 defines the layout blueprint for internal/<context>/:
// only canonical root files (types.go, doc.go, <context>.go, *_test.go)
// are allowed directly in the context root. Service / business-logic files
// must live in a capability sub-folder or the adapters drawer.
//
// adr0020RootFileRe matches Go files declared directly under a context root
// (e.g. internal/chat/compactor.go) that are NOT canonical root files.
var adr0020InternalRootRe = regexp.MustCompile(`(?m)^[\s]*[-*]?\s*\` + "`" + `?\s*internal/([^/]+)/([^/]+)\.go\s*` + "`" + `?\s*$`)

// adr0020CanonicalRootFiles is the allowlist of file names that are
// permitted directly in the context root per ADR 0020 §5.
var adr0020CanonicalRootFiles = map[string]bool{
	"types":   true,
	"doc":     true,
	"service": true,
}

// ValidateADR0020Layout parses Section 7 ("Archivos afectados") of the plan
// and rejects any Go file declared directly in a context root that is not
// a canonical root file (types.go, doc.go, <context>.go, service.go, or
// *_test.go). Files under <capability>/ or adapters/ sub-paths pass.
func ValidateADR0020Layout(content string) error {
	section7 := sectionBodyByNumber(content, 7)
	matches := adr0020InternalRootRe.FindAllStringSubmatch(section7, -1)
	if matches == nil {
		return nil
	}
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		contextName := m[1]
		fileName := m[2]
		// Test files are always allowed in the root.
		if strings.HasSuffix(fileName, "_test") {
			continue
		}
		// Canonical root files are allowed.
		if adr0020CanonicalRootFiles[fileName] {
			continue
		}
		// The context's own file (e.g. internal/chat/chat.go) is allowed.
		baseName := contextName
		if fileName == baseName {
			continue
		}
		return &PlanValidationError{
			Message: fmt.Sprintf(
				"ADR 0020 §5 layout violation: %s/%s.go declares a service file directly in the context root; move it to a capability sub-folder (e.g. internal/%s/<capability>/%s.go) or the adapters drawer",
				contextName, fileName, contextName, fileName),
		}
	}
	return nil
}
