package run_flow

import (
	"regexp"
	"strings"
)

// applyMDRequiredSections are the sections the Implementer must emit in its
// apply.md output so the lineage has verifiable evidence of what was done.
//
// These mirror the sections declared in DefaultImplementerPromptTemplate:
// ## Specs cubiertas, ## Archivos, ## Verificación.
var applyMDRequiredSections = []string{
	"## Specs cubiertas",
	"## Archivos",
	"## Verificación",
}

// sectionHeaderRe matches an apply.md section heading: lines starting with
// "## " (optionally followed by the section title).
var sectionHeaderRe = regexp.MustCompile(`(?m)^##\s+(.+)$`)

// validateApplyMDSections inspects the Implementer's output and returns the
// names of the required apply.md sections that are missing.
//
// An empty slice means all required sections are present. The check is
// lenient about trailing punctuation ("## Verificación:" vs "## Verificación")
// and case-insensitive.
func validateApplyMDSections(output string) []string {
	present := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		m := sectionHeaderRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		title := strings.TrimSpace(m[1])
		title = strings.TrimSuffix(title, ":")
		title = strings.TrimSpace(title)
		present[strings.ToLower(title)] = true
	}

	var missing []string
	for _, required := range applyMDRequiredSections {
		// required lleva el prefijo "## "; quitarlo para comparar con el
		// título extraído del output (que ya no lleva el prefijo).
		key := strings.TrimPrefix(required, "## ")
		key = strings.TrimSuffix(key, ":")
		key = strings.TrimSpace(key)
		key = strings.ToLower(key)
		if !present[key] {
			missing = append(missing, required)
		}
	}
	return missing
}

// detectPlanIncoherente reports whether the Implementer's output declares that
// the plan is incoherent or unrealizable and therefore the work item must
// stop and return to planning instead of continuing to implementation or
// review.
//
// The Implementer signals this with a dedicated section heading
// "## Plan incoherente" in its apply.md output.
func detectPlanIncoherente(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		m := sectionHeaderRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		title := strings.TrimSpace(m[1])
		title = strings.TrimSuffix(title, ":")
		title = strings.TrimSpace(title)
		if strings.EqualFold(title, "Plan incoherente") {
			return true
		}
	}
	return false
}

// applyMDMissingSectionError builds a structured error describing which
// apply.md sections the Implementer failed to emit.
type applyMDMissingSectionError struct {
	Missing []string
}

func (e *applyMDMissingSectionError) Error() string {
	names := make([]string, 0, len(e.Missing))
	for _, m := range e.Missing {
		names = append(names, "`"+m+"`")
	}
	return fmtApplyMDMissing(names)
}

func fmtApplyMDMissing(names []string) string {
	if len(names) == 1 {
		return "run_flow: implementer output is missing the required apply.md section " + names[0] +
			" (Specs cubiertas, Archivos, Verificación son obligatorias)"
	}
	return "run_flow: implementer output is missing the required apply.md sections " +
		strings.Join(names, ", ") +
		" (Specs cubiertas, Archivos, Verificación son obligatorias)"
}
