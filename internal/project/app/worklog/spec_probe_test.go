package worklog_test

// Durable probes of the specification of the work (S5).
//
// They assert the observable behavior of the parser: the whole template is
// read, the title does not decide what a section means, and what the parser
// does not understand is refused instead of being dropped in silence.

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
)

// probeSpecTemplate is the specification a person writes.
const probeSpecTemplate = `## Contexto

Currently the access token expires.

## Objetivo

Renew it without authenticating again.

## Requerimientos

- Create the endpoint.
- Validate the token.

## Criterios de aceptación

- [ ] A valid token renews it.
- [ ] An expired one does not.

## Consideraciones técnicas

- Use JWT.

## Pruebas

### Unitarias

- [ ] The valid token.

### Integración

- [ ] The endpoint.

## Referencias

- ADR 0007

## Entregables

- [ ] The implementation.
`

// TestProbeTheSpecificationIsReadWhole covers the whole template: every
// section is filled, the acceptance criteria are the two items, the groups of
// tests are the two kinds with their items, and the checkbox is gone.
func TestProbeTheSpecificationIsReadWhole(t *testing.T) {
	spec, err := worklog.ParseSpec(probeSpecTemplate)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if spec.Context != "Currently the access token expires." {
		t.Errorf("the context is %q", spec.Context)
	}
	if spec.Objective != "Renew it without authenticating again." {
		t.Errorf("the objective is %q", spec.Objective)
	}
	if len(spec.Requirements) != 2 {
		t.Errorf("the requirements are %v, want two", spec.Requirements)
	}
	if len(spec.Acceptance) != 2 {
		t.Errorf("the acceptance criteria are %v, want two", spec.Acceptance)
	}
	for _, criterion := range spec.Acceptance {
		if strings.Contains(criterion, "[") {
			t.Errorf("the acceptance criteria keep the checkbox: %v", spec.Acceptance)
		}
	}
	if len(spec.Technical) != 1 {
		t.Errorf("the technical considerations are %v, want one", spec.Technical)
	}
	if len(spec.References) != 1 || spec.References[0] != "ADR 0007" {
		t.Errorf("the references are %v", spec.References)
	}
	if len(spec.Deliverables) != 1 {
		t.Errorf("the deliverables are %v, want one", spec.Deliverables)
	}
	if len(spec.Tests) != 2 {
		t.Fatalf("the groups of tests are %v, want two", spec.Tests)
	}
	if spec.Tests[0].Kind != "Unitarias" || len(spec.Tests[0].Items) != 1 {
		t.Errorf("the first group of tests is %+v", spec.Tests[0])
	}
	if spec.Tests[1].Kind != "Integración" || len(spec.Tests[1].Items) != 1 {
		t.Errorf("the second group of tests is %+v", spec.Tests[1])
	}
}

// TestProbeTheTitleDoesNotDecideWhatASectionMeans covers the titles: the
// accents and the case do not decide, and the language does not either.
func TestProbeTheTitleDoesNotDecideWhatASectionMeans(t *testing.T) {
	for _, title := range []string{
		"Criterios de aceptación",
		"criterios de aceptacion",
		"CRITERIOS DE ACEPTACIÓN",
		"Acceptance criteria",
	} {
		spec, err := worklog.ParseSpec("## " + title + "\n\n- [ ] algo\n")
		if err != nil {
			t.Errorf("the title %q was refused: %v", title, err)
			continue
		}
		if len(spec.Acceptance) != 1 || spec.Acceptance[0] != "algo" {
			t.Errorf("the title %q filled %v", title, spec.Acceptance)
		}
	}
}

// TestProbeAnUnknownSectionIsRefused covers the rule: a title that is not
// part of the specification is refused, because silently dropping what a
// person wrote is worse than refusing it.
func TestProbeAnUnknownSectionIsRefused(t *testing.T) {
	_, err := worklog.ParseSpec("## Contexto\n\nsomething\n\n## Inventado\n\n- algo\n")
	if err == nil {
		t.Fatal("expected the unknown section to be refused")
	}
	if !strings.Contains(err.Error(), "inventado") {
		t.Errorf("the error does not name the section: %v", err)
	}
}

// TestProbeAFileWithoutASectionIsRefused covers the same rule for a document
// that names no section at all: a specification that says nothing is not a
// specification, and recording it in silence is the failure the rule names.
func TestProbeAFileWithoutASectionIsRefused(t *testing.T) {
	if _, err := worklog.ParseSpec("this is not a specification\n"); err == nil {
		t.Error("expected a document without a section to be refused")
	}
}

// TestProbeTheTestsOfASectionWithoutAKindAreRefused covers the groups of
// tests: the tests of a section that names no kind do not fit the
// specification, and they are not dropped in silence.
func TestProbeTheTestsOfASectionWithoutAKindAreRefused(t *testing.T) {
	_, err := worklog.ParseSpec("## Pruebas\n\n- [ ] the valid token\n")
	if err == nil {
		t.Error("expected the tests without a kind to be refused")
	}
}
