package run_flow

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/distill"
)

var (
	// ErrUnknownTemplateVariable is a placeholder the registry does not know
	// and the producer did not supply, in strict mode.
	ErrUnknownTemplateVariable = errors.New("run_flow: unknown template variable")
	// ErrMissingTemplateVariable is a required variable referenced by the
	// template with no value.
	ErrMissingTemplateVariable = errors.New("run_flow: missing template variable")
)

// VariablePolicy decides what happens to a placeholder the registry does not
// know. The zero value is strict: an unknown placeholder is an error.
type VariablePolicy struct {
	// Compatibility keeps the pre-registry behaviour: unknown placeholders
	// stay literal and are recorded as unresolved_unknown, degrading the
	// package. It is opt-in and temporary.
	Compatibility bool
}

// variablePolicy is the policy of this request.
func (r RunFlowRequest) variablePolicy() VariablePolicy {
	return VariablePolicy{Compatibility: r.LegacyTemplateVars}
}

// TemplateRender is the result of one substitution pass over a template.
type TemplateRender struct {
	Text string
	// Unresolved names the unknown placeholders left literal by the
	// compatibility mode, in first-appearance order and without repeats.
	Unresolved []string
}

// templatePlaceholder matches a {{ name }} placeholder.
var templatePlaceholder = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// renderTemplate substitutes {{name}} in a single pass over the template.
//
// A registered variable renders its value, or the empty string when it is
// optional and absent; a required one with no value fails. A name the registry
// does not know is accepted when the producer supplied it (a custom step var);
// otherwise strict mode fails and compatibility mode leaves it literal.
//
// Only the original template is scanned: placeholders inside injected values
// are never expanded, so content cannot inject a variable.
func renderTemplate(template string, vars map[string]string, policy VariablePolicy) (TemplateRender, error) {
	matches := templatePlaceholder.FindAllStringSubmatchIndex(template, -1)
	if len(matches) == 0 {
		return TemplateRender{Text: template}, nil
	}
	var out strings.Builder
	var unresolved []string
	seen := make(map[string]bool, len(matches))
	last := 0
	for _, match := range matches {
		name := template[match[2]:match[3]]
		out.WriteString(template[last:match[0]])
		last = match[1]
		value, provided := vars[name]
		spec, registered := orchestration.LookupTemplateVariable(name)
		switch {
		case registered && spec.Requirement == orchestration.TemplateVariableRequired && strings.TrimSpace(value) == "":
			return TemplateRender{}, fmt.Errorf("%w: %q", ErrMissingTemplateVariable, name)
		case registered && !provided:
			// Optional and absent: empty, never the literal placeholder.
		case !registered && !provided:
			if !policy.Compatibility {
				return TemplateRender{}, fmt.Errorf("%w: %q", ErrUnknownTemplateVariable, name)
			}
			if !seen[name] {
				unresolved = append(unresolved, name)
				seen[name] = true
			}
			out.WriteString(template[match[0]:match[1]])
		default:
			out.WriteString(value)
		}
	}
	out.WriteString(template[last:])
	return TemplateRender{Text: out.String(), Unresolved: unresolved}, nil
}

// The headings of the composite_legacy correction context.
const (
	correctionDiffHeading = "\n\n## Diff previo (salida anterior del Implementer)\n"
	correctionRefHeading  = "\n\n## Referencia del paso anterior\n"
)

// correctionContext is the composite_legacy value: the content the correction
// prompt used to receive through previous_output, under its own name while
// templates migrate.
func correctionContext(findings, diff, reference string) string {
	out := strings.TrimSpace(findings)
	if diff != "" {
		out += correctionDiffHeading + diff
	}
	if reference != "" {
		out += correctionRefHeading + reference
	}
	return out
}

// correctionVars is the typed variable set of a correction turn. previous_output
// is the reference only; the content has explicit names and the composite stays
// for templates written before the registry.
func correctionVars(rc renderContext, findings, previousOutput string) map[string]string {
	diff := distill.DiffOutput(strings.TrimSpace(previousOutput), 200)
	reference := rc.PreviousOutput.Render()
	findings = strings.TrimSpace(findings)
	vars := map[string]string{
		"task":               rc.Task,
		"previous_output":    reference,
		"previous_diff":      diff,
		"reviewer_findings":  findings,
		"reviewer_feedback":  findings,
		"correction_context": correctionContext(findings, diff, reference),
		"plan_feedback":      "",
		"lens":               rc.Lens.String(),
		"project_profile":    rc.ProjectProfile,
	}
	for k, v := range rc.Vars {
		vars[k] = v
	}
	return vars
}
