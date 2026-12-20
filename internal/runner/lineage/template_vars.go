package lineage

// TemplateVariableMode is how a prompt template consumes a variable
// (ADR 0034 §4): a reference points at an artifact, content has its own name.
type TemplateVariableMode string

const (
	TemplateVariableText            TemplateVariableMode = "text"
	TemplateVariableReference       TemplateVariableMode = "reference"
	TemplateVariableDiff            TemplateVariableMode = "diff"
	TemplateVariableFindings        TemplateVariableMode = "findings"
	TemplateVariablePlan            TemplateVariableMode = "plan"
	TemplateVariableCompositeLegacy TemplateVariableMode = "composite_legacy"
)

// TemplateVariableRequirement says whether a template may omit the variable.
type TemplateVariableRequirement string

const (
	TemplateVariableRequired TemplateVariableRequirement = "required"
	TemplateVariableOptional TemplateVariableRequirement = "optional"
)

// TemplateVariable is one typed entry of the prompt variable registry: the
// contract between the engine that fills a template and the template that
// consumes it. A name means the same thing in every role.
type TemplateVariable struct {
	Name        string
	Mode        TemplateVariableMode
	Requirement TemplateVariableRequirement
	// Compatibility marks a name kept only for the migration window.
	Compatibility bool
}

// templateVariableRegistry is the declared set. Custom step vars are not
// listed: they are accepted because the producer supplies them by name.
var templateVariableRegistry = []TemplateVariable{
	{Name: "task", Mode: TemplateVariableText, Requirement: TemplateVariableRequired},
	{Name: "previous_output", Mode: TemplateVariableReference, Requirement: TemplateVariableOptional},
	{Name: "previous_diff", Mode: TemplateVariableDiff, Requirement: TemplateVariableOptional},
	{Name: "reviewer_findings", Mode: TemplateVariableFindings, Requirement: TemplateVariableOptional},
	{Name: "plan_output", Mode: TemplateVariablePlan, Requirement: TemplateVariableOptional},
	{Name: "plan_feedback", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "retrieved_context", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "project_profile", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "lens", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "lens_mandate", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "work", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "change", Mode: TemplateVariableText, Requirement: TemplateVariableOptional},
	{Name: "reviewer_feedback", Mode: TemplateVariableFindings, Requirement: TemplateVariableOptional, Compatibility: true},
	{Name: "correction_context", Mode: TemplateVariableCompositeLegacy, Requirement: TemplateVariableOptional, Compatibility: true},
}

// LookupTemplateVariable returns the registry entry for name.
func LookupTemplateVariable(name string) (TemplateVariable, bool) {
	for _, variable := range templateVariableRegistry {
		if variable.Name == name {
			return variable, true
		}
	}
	return TemplateVariable{}, false
}
