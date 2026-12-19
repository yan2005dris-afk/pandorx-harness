package run_flow

import (
	"errors"
	"strings"
	"testing"
)

// TestRenderTemplate covers the typed substitution rules of S8: one pass,
// strict unknown, compatibility unknown, required missing and optional empty.
func TestRenderTemplate(t *testing.T) {
	cases := []struct {
		name           string
		template       string
		vars           map[string]string
		policy         VariablePolicy
		want           string
		wantErr        error
		wantUnresolved []string
	}{
		{"one pass", "A {{task}} B", map[string]string{"task": "{{lens}}"}, VariablePolicy{}, "A {{lens}} B", nil, nil},
		{"strict unknown", "Do {{nope}}", nil, VariablePolicy{}, "", ErrUnknownTemplateVariable, nil},
		{"compatibility unknown", "Do {{nope}} {{nope}}", nil, VariablePolicy{Compatibility: true}, "Do {{nope}} {{nope}}", nil, []string{"nope"}},
		{"required missing", "Do {{task}}", map[string]string{"task": " "}, VariablePolicy{}, "", ErrMissingTemplateVariable, nil},
		{"optional missing", "x{{previous_output}}y", nil, VariablePolicy{}, "xy", nil, nil},
		{"supplied custom var", "{{team}}", map[string]string{"team": "tabs"}, VariablePolicy{}, "tabs", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendered, err := renderTemplate(tc.template, tc.vars, tc.policy)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if rendered.Text != tc.want {
				t.Errorf("text = %q, want %q", rendered.Text, tc.want)
			}
			if strings.Join(rendered.Unresolved, ",") != strings.Join(tc.wantUnresolved, ",") {
				t.Errorf("unresolved = %#v, want %#v", rendered.Unresolved, tc.wantUnresolved)
			}
		})
	}
}

// TestCorrectionContextMatchesTheMigratedTemplate covers the migration: the
// composite_legacy value is what the explicit names render, so migrating a
// correction template keeps the content.
func TestCorrectionContextMatchesTheMigratedTemplate(t *testing.T) {
	reference := PreviousOutputRef{StepID: "st_prev", LineageID: "lin_1"}.Render()
	findings, diff := "missing nil check", "diff --git a/x.go b/x.go\n+fixed"
	migrated := "{{reviewer_findings}}" + correctionDiffHeading + "{{previous_diff}}" + correctionRefHeading + "{{previous_output}}"
	rendered, err := renderTemplate(migrated, map[string]string{
		"reviewer_findings": findings, "previous_diff": diff, "previous_output": reference,
	}, VariablePolicy{})
	if err != nil {
		t.Fatalf("render migrated: %v", err)
	}
	if legacy := correctionContext(findings, diff, reference); rendered.Text != legacy {
		t.Errorf("migrated = %q, want the legacy composite %q", rendered.Text, legacy)
	}
}

// TestCorrectionVarsKeepTheReferenceOnly covers S8: previous_output is the
// reference; the findings and the diff travel under their own names.
func TestCorrectionVarsKeepTheReferenceOnly(t *testing.T) {
	rc := renderContext{Task: "the task", PreviousOutput: PreviousOutputRef{StepID: "st_prev", LineageID: "lin_1"}}
	output := "diff --git a/x.go b/x.go\n+fixed"
	vars := correctionVars(rc, "missing nil check", output)

	if want := rc.PreviousOutput.Render(); vars["previous_output"] != want {
		t.Errorf("previous_output = %q, want the reference %q", vars["previous_output"], want)
	}
	if strings.Contains(vars["previous_output"], "missing nil check") || strings.Contains(vars["previous_output"], output) {
		t.Errorf("previous_output carries content: %q", vars["previous_output"])
	}
	if vars["reviewer_findings"] != "missing nil check" || vars["previous_diff"] != output {
		t.Errorf("explicit vars = %#v", vars)
	}
	if !strings.Contains(vars["correction_context"], "missing nil check") || !strings.Contains(vars["correction_context"], output) {
		t.Errorf("correction_context lost the content: %q", vars["correction_context"])
	}
}
