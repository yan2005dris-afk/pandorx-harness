package domain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Valid dictamen outcomes according to PDD methodology.
const (
	DictamenApproved           = "approved"
	DictamenCorrectionRequired = "correction_required"
	DictamenEscalated          = "escalated"
)

// ReviewReport represents the parsed and validated review.md artifact.
type ReviewReport struct {
	WorkItem     string
	Dictamen     string
	Specs        []SpecReport
	Findings     []FindingReport
	Adversarial  string
	Verification string
}

// SpecReport represents an evaluated spec in review.md.
type SpecReport struct {
	ID     string
	Passed bool
	Status string
	Detail string
}

// FindingReport represents a single finding in review.md.
type FindingReport struct {
	ID           string
	Title        string
	Location     string
	Spec         string
	Defect       string
	Impact       string
	SuggestedFix string
	Severity     string
	RawLines     []string
}

// ReviewValidationError represents an error validating review.md.
type ReviewValidationError struct {
	Message string
}

func (e *ReviewValidationError) Error() string {
	return e.Message
}

var (
	headerRe       = regexp.MustCompile(`(?m)^#\s+Review\s+—\s+(.+)$`)
	h2Re           = regexp.MustCompile(`(?m)^##\s+(.+)$`)
	specLineRe     = regexp.MustCompile(`(?m)^-\s*(S\d+)\s*([✅❌]|cumplida|incumplida|passed|failed)(.*)$`)
	findingH3Re    = regexp.MustCompile(`^###\s+(F\d+)\s*—\s*(.+)$`)
	locationAttrRe = regexp.MustCompile(`(?i)^-\s*\*\*(?:Dónde|Donde|Location):\*\*\s*(.+)$`)
	specAttrRe     = regexp.MustCompile(`(?i)^-\s*\*\*(?:Spec):\*\*\s*(.+)$`)
	planSpecRe     = regexp.MustCompile(`(?i)(?:^|[^\w])(S\d+)(?:[^\w]|$)`)
	// planSpecDeclaredRe matches only DECLARED specs: bullet items ("- S1: ..." or "- **S1:** ...")
	// or headings ("## S1 ..." / "### S1 ..."). Prose mentions are excluded.
	planSpecDeclaredRe    = regexp.MustCompile(`(?m)^[\s]*[-*]\s+\*?\*?\s*(S\d+)\s*\*?\*?\s*:|(?m)^#{1,6}\s+\*?\*?\s*(S\d+)\s*\*?\*?(?:\s|$)`)
	universalInvariantRe  = regexp.MustCompile(`(?i)\b(idempoten(?:t|ce|cia|te)|round[- ]?trip|monotonic(?:ity|idad|o)|property[- ]?based|pbt|universal\s+invariant|invariante\s+universal)\b`)
	adversarialEvidenceRe = regexp.MustCompile(`(?i)(pandorx\s+test\s+properties|rapid\.Check|-rapid\.|iterations|iteraciones|seed|semilla|counterexample|contraejemplo|property|propiedad|shrunk|shrinking|\bpass\b|\bfail\b|\bok\b)`)
)

// ValidateReviewArtifact parses and strictly validates the canonical review.md content.
func ValidateReviewArtifact(content string) (ReviewReport, error) {
	var report ReviewReport
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return report, &ReviewValidationError{Message: "review content is empty"}
	}

	// 1. Encabezado # Review — <work-item>
	hMatches := headerRe.FindStringSubmatch(content)
	if len(hMatches) < 2 || strings.TrimSpace(hMatches[1]) == "" {
		return report, &ReviewValidationError{Message: "missing header: must contain '# Review — <work-item>'"}
	}
	report.WorkItem = strings.TrimSpace(hMatches[1])

	// Split by H2 sections
	sections := parseH2Sections(content)

	// 2. Sección ## Dictamen
	dictamenContent, ok := sections["dictamen"]
	if !ok || strings.TrimSpace(dictamenContent) == "" {
		return report, &ReviewValidationError{Message: "missing '## Dictamen' section"}
	}
	dictamen := extractDictamen(dictamenContent)
	if dictamen != DictamenApproved && dictamen != DictamenCorrectionRequired && dictamen != DictamenEscalated {
		return report, &ReviewValidationError{
			Message: fmt.Sprintf("invalid dictamen %q: must be one of 'approved', 'correction_required', 'escalated'", dictamen),
		}
	}
	report.Dictamen = dictamen

	// 3. Sección ## Specs
	specsContent, ok := sections["specs"]
	if !ok {
		// Also allow "cobertura del spec" as an alias found in some templates
		specsContent, ok = sections["cobertura del spec"]
	}
	if !ok {
		return report, &ReviewValidationError{Message: "missing '## Specs' section"}
	}
	specs, err := parseSpecs(specsContent)
	if err != nil {
		return report, err
	}
	if len(specs) == 0 {
		return report, &ReviewValidationError{Message: "section '## Specs' must contain at least one spec (e.g. '- S1 ✅')"}
	}
	report.Specs = specs

	// 4. Sección ## Findings (required if dictamen == correction_required)
	findingsContent, hasFindings := sections["findings"]
	if !hasFindings {
		findingsContent, hasFindings = sections["hallazgos"]
	}
	if dictamen == DictamenCorrectionRequired {
		if !hasFindings {
			return report, &ReviewValidationError{Message: "missing '## Findings' section required when dictamen is 'correction_required'"}
		}
		findings, err := parseFindings(findingsContent)
		if err != nil {
			return report, err
		}
		if len(findings) == 0 {
			return report, &ReviewValidationError{Message: "section '## Findings' must contain at least one finding when dictamen is 'correction_required'"}
		}
		for _, f := range findings {
			if strings.TrimSpace(f.Location) == "" {
				return report, &ReviewValidationError{Message: fmt.Sprintf("finding %s is missing location ('Dónde: <path>:<line>')", f.ID)}
			}
			if strings.TrimSpace(f.Spec) == "" {
				return report, &ReviewValidationError{Message: fmt.Sprintf("finding %s is missing spec ('Spec: S<n>')", f.ID)}
			}
		}
		report.Findings = findings
	} else if hasFindings && strings.TrimSpace(findingsContent) != "" {
		findings, _ := parseFindings(findingsContent)
		report.Findings = findings
	}

	// 5. Sección ## Adversarial (optional in standalone validation; required by cross-validation when plan declares universal invariants)
	if advContent, hasAdv := sections["adversarial"]; hasAdv {
		report.Adversarial = strings.TrimSpace(advContent)
	}

	// 6. Sección ## Verificación observada
	verifContent, ok := sections["verificación observada"]
	if !ok {
		verifContent, ok = sections["verificacion observada"]
	}
	if !ok {
		return report, &ReviewValidationError{Message: "missing '## Verificación observada' section"}
	}
	trimmedVerif := strings.TrimSpace(verifContent)
	if trimmedVerif == "" {
		return report, &ReviewValidationError{Message: "empty '## Verificación observada' section: must contain verification commands and output"}
	}
	report.Verification = trimmedVerif

	return report, nil
}

// ValidateCrossItemReview checks cross-coverage between plan.md, apply.md (optional), and review.md.
func ValidateCrossItemReview(planContent, applyContent, reviewContent string) error {
	planSpecs := ExtractSpecsFromText(planContent)
	if len(planSpecs) == 0 {
		return errors.New("no S<n> specs found in plan content")
	}

	reviewReport, err := ValidateReviewArtifact(reviewContent)
	if err != nil {
		return fmt.Errorf("invalid review artifact: %w", err)
	}

	reviewSpecMap := make(map[string]bool)
	for _, s := range reviewReport.Specs {
		reviewSpecMap[s.ID] = true
	}

	for _, spec := range planSpecs {
		if !reviewSpecMap[spec] {
			return fmt.Errorf("spec %s declared in plan is missing from review.md audit", spec)
		}
	}

	if strings.TrimSpace(applyContent) != "" {
		applySpecs := ExtractSpecsFromText(applyContent)
		applySpecMap := make(map[string]bool)
		for _, s := range applySpecs {
			applySpecMap[s] = true
		}
		for _, spec := range planSpecs {
			if !applySpecMap[spec] {
				return fmt.Errorf("spec %s declared in plan is missing from apply.md implementation evidence", spec)
			}
		}
	}

	if PlanDeclaresUniversalInvariants(planContent) {
		if strings.TrimSpace(reviewReport.Adversarial) == "" {
			return errors.New("plan declares universal invariants (idempotence/roundtrip/monotonicity/PBT), but review.md is missing a non-empty '## Adversarial' section")
		}
		if !adversarialEvidenceRe.MatchString(reviewReport.Adversarial) {
			return errors.New("section '## Adversarial' in review.md must cite verifiable property assertions, iterations/seed, or counterexamples")
		}
	}

	return nil
}

// PlanDeclaresUniversalInvariants reports whether the plan text mentions universal
// properties (idempotence, roundtrip, monotonicity, or property-based testing).
func PlanDeclaresUniversalInvariants(planContent string) bool {
	return universalInvariantRe.MatchString(planContent)
}

// ExtractSpecsFromText finds all unique S<n> spec mentions in the given text,
// sorted by index. It matches any occurrence of S<n> (e.g. "S1", "S12") in the
// text, including prose mentions like "we covered S1 and S2". For consumers that
// need only DECLARED specs (bullet items or headings), use ExtractDeclaredSpecsFromText.
func ExtractSpecsFromText(text string) []string {
	seen := make(map[string]bool)
	var result []string
	matches := planSpecRe.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		id := strings.ToUpper(m[1])
		if id != "" && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		var numI, numJ int
		fmt.Sscanf(result[i], "S%d", &numI)
		fmt.Sscanf(result[j], "S%d", &numJ)
		if numI != numJ {
			return numI < numJ
		}
		return result[i] < result[j]
	})
	return result
}

// ExtractDeclaredSpecsFromText finds all uniquely DECLARED S<n> specs in the
// given text, sorted by index. A spec is considered declared when it appears as
// a bullet item ("- S1: ..." or "- **S1:** ...") or a heading ("## S1 ..." /
// "### S1 ...") — not merely mentioned in prose. Use this function when validating
// that a review references only specs the plan actually declared, to avoid false
// positives from prose like "we covered S1 and S2".
func ExtractDeclaredSpecsFromText(text string) []string {
	seen := make(map[string]bool)
	var result []string
	matches := planSpecDeclaredRe.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		// The regex has two alternatives, each with its own capture group.
		// The spec ID is in whichever group matched (m[1] or m[2]).
		var id string
		for i := 1; i < len(m); i++ {
			if m[i] != "" {
				id = strings.ToUpper(m[i])
				break
			}
		}
		if id != "" && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		var numI, numJ int
		fmt.Sscanf(result[i], "S%d", &numI)
		fmt.Sscanf(result[j], "S%d", &numJ)
		if numI != numJ {
			return numI < numJ
		}
		return result[i] < result[j]
	})
	return result
}

func parseH2Sections(content string) map[string]string {
	sections := make(map[string]string)
	lines := strings.Split(content, "\n")
	var currentSection string
	var currentLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			if currentSection != "" {
				sections[currentSection] = strings.Join(currentLines, "\n")
			}
			currentSection = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			currentLines = nil
		} else if currentSection != "" {
			currentLines = append(currentLines, line)
		}
	}
	if currentSection != "" {
		sections[currentSection] = strings.Join(currentLines, "\n")
	}
	return sections
}

func extractDictamen(text string) string {
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		trimmed := strings.ToLower(strings.TrimSpace(line))
		// strip markdown formatting like **approved** or `approved`
		trimmed = strings.Trim(trimmed, "*` \t")
		if strings.Contains(trimmed, DictamenApproved) {
			return DictamenApproved
		}
		if strings.Contains(trimmed, DictamenCorrectionRequired) {
			return DictamenCorrectionRequired
		}
		if strings.Contains(trimmed, DictamenEscalated) {
			return DictamenEscalated
		}
	}
	return strings.TrimSpace(text)
}

func parseSpecs(text string) ([]SpecReport, error) {
	lines := strings.Split(text, "\n")
	var specs []SpecReport
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		m := specLineRe.FindStringSubmatch(trimmed)
		if len(m) >= 3 {
			id := strings.ToUpper(m[1])
			statusSymbol := m[2]
			passed := statusSymbol == "✅" || statusSymbol == "cumplida" || statusSymbol == "passed"
			detail := strings.TrimSpace(m[3])
			detail = strings.TrimPrefix(detail, "—")
			detail = strings.TrimPrefix(detail, "-")
			detail = strings.TrimSpace(detail)

			specs = append(specs, SpecReport{
				ID:     id,
				Passed: passed,
				Status: statusSymbol,
				Detail: detail,
			})
		}
	}
	return specs, nil
}

func parseFindings(text string) ([]FindingReport, error) {
	lines := strings.Split(text, "\n")
	var findings []FindingReport
	var current *FindingReport

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := findingH3Re.FindStringSubmatch(trimmed); len(m) >= 3 {
			if current != nil {
				findings = append(findings, *current)
			}
			current = &FindingReport{
				ID:    m[1],
				Title: strings.TrimSpace(m[2]),
			}
			continue
		}

		if current == nil {
			continue
		}

		current.RawLines = append(current.RawLines, line)
		if m := locationAttrRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			current.Location = strings.TrimSpace(m[1])
		} else if m := specAttrRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			current.Spec = strings.TrimSpace(m[1])
		}
	}

	if current != nil {
		findings = append(findings, *current)
	}

	return findings, nil
}
