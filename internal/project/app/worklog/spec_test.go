package worklog_test

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
)

// specExample is the specification a person writes.
const specExample = `## Contexto

Actualmente el access token expira y el usuario debe iniciar sesión
nuevamente. Se necesita implementar un mecanismo de renovación de sesión.

## Objetivo

Permitir que un usuario obtenga un nuevo access token utilizando
un refresh token válido sin volver a autenticarse.

## Requerimientos

- Crear endpoint ` + "`POST /auth/refresh`" + `.
- Validar el refresh token.
- Verificar que la sesión asociada siga activa.

## Criterios de aceptación

- [ ] Un refresh token válido permite obtener un nuevo access token.
- [ ] Un refresh token expirado devuelve ` + "`401 Unauthorized`" + `.
- [ ] Existen pruebas unitarias para los casos principales.

## Consideraciones técnicas

- Utilizar JWT.
- No almacenar el access token en base de datos.

## Pruebas

### Unitarias

- [ ] Refresh token válido.
- [ ] Token expirado.

### Integración

- [ ] ` + "`POST /auth/refresh`" + ` exitoso.

## Referencias

- ADR 0007

## Entregables

- [ ] Implementación backend.
- [ ] Tests.
`

// TestParseSpecReadsTheSectionsOfTheSpecification covers the whole template: the
// prose sections, the lists, the acceptance criteria, the groups of tests and
// the rest.
func TestParseSpecReadsTheSectionsOfTheSpecification(t *testing.T) {
	spec, err := worklog.ParseSpec(specExample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if !strings.Contains(spec.Context, "access token expira") {
		t.Errorf("the context is %q", spec.Context)
	}
	if !strings.Contains(spec.Objective, "nuevo access token") {
		t.Errorf("the objective is %q", spec.Objective)
	}
	if len(spec.Requirements) != 3 {
		t.Errorf("the requirements are %v, want three", spec.Requirements)
	}
	if len(spec.Acceptance) != 3 {
		t.Errorf("the acceptance criteria are %v, want three", spec.Acceptance)
	}
	if strings.Contains(strings.Join(spec.Acceptance, " "), "[ ]") {
		t.Errorf("the acceptance criteria keep the checkbox: %v", spec.Acceptance)
	}
	if len(spec.Technical) != 2 {
		t.Errorf("the technical considerations are %v, want two", spec.Technical)
	}
	if len(spec.References) != 1 || spec.References[0] != "ADR 0007" {
		t.Errorf("the references are %v", spec.References)
	}
	if len(spec.Deliverables) != 2 {
		t.Errorf("the deliverables are %v, want two", spec.Deliverables)
	}

	if len(spec.Tests) != 2 {
		t.Fatalf("the groups of tests are %v, want two", spec.Tests)
	}
	if spec.Tests[0].Kind != "Unitarias" || len(spec.Tests[0].Items) != 2 {
		t.Errorf("the first group of tests is %+v", spec.Tests[0])
	}
	if spec.Tests[1].Kind != "Integración" || len(spec.Tests[1].Items) != 1 {
		t.Errorf("the second group of tests is %+v", spec.Tests[1])
	}
}

// TestParseSpecRefusesAnUnknownSection covers the rule: a title that is not
// part of the specification is refused, because silently dropping what a
// person wrote is worse than refusing it.
func TestParseSpecRefusesAnUnknownSection(t *testing.T) {
	_, err := worklog.ParseSpec("## Contexto\n\nsomething\n\n## Inventado\n\n- algo\n")
	if err == nil {
		t.Fatal("expected the unknown section to be refused")
	}
	if !strings.Contains(err.Error(), "inventado") {
		t.Errorf("the error does not name the section: %v", err)
	}
}

// TestParseSpecReadsTheSectionsInEnglishAndInSpanish covers the title: the
// accents and the case do not decide what a section means.
func TestParseSpecReadsTheSectionsInEnglishAndInSpanish(t *testing.T) {
	for _, title := range []string{"Criterios de aceptación", "criterios de aceptacion", "CRITERIOS DE ACEPTACIÓN", "Acceptance criteria"} {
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

// TestParseSpecReadsTheItemsOfAnOrderedList covers the marker of an ordered
// list: it is not always two characters, and cutting a fixed two off would
// leave the rest of the number in front of the item.
func TestParseSpecReadsTheItemsOfAnOrderedList(t *testing.T) {
	spec, err := worklog.ParseSpec("## Criterios de aceptacion\n\n1. Uno\n2) Dos\n9. Nueve\n10. Diez\n11. Once\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []string{"Uno", "Dos", "Nueve", "Diez", "Once"}
	if len(spec.Acceptance) != len(want) {
		t.Fatalf("the criteria are %v, want %v", spec.Acceptance, want)
	}
	for i, item := range spec.Acceptance {
		if item != want[i] {
			t.Errorf("the criterion %d is %q, want %q", i, item, want[i])
		}
	}
}
