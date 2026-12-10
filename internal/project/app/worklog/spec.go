package worklog

import (
	"fmt"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// specSections maps the title of a section of the specification to the field
// it fills.
//
// The titles are recognized in the language the project writes in and in the
// language the CLI speaks, because a section a person wrote by hand and one
// a tool generated have to mean the same thing.
var specSections = map[string]specSection{
	"context":                  {field: "context", prose: true},
	"contexto":                 {field: "context", prose: true},
	"objective":                {field: "objective", prose: true},
	"objetivo":                 {field: "objective", prose: true},
	"requirements":             {field: "requirements"},
	"requerimientos":           {field: "requirements"},
	"acceptance criteria":      {field: "acceptance"},
	"acceptance":               {field: "acceptance"},
	"criterios de aceptacion":  {field: "acceptance"},
	"technical considerations": {field: "technical"},
	"consideraciones tecnicas": {field: "technical"},
	"tests":                    {field: "tests", grouped: true},
	"pruebas":                  {field: "tests", grouped: true},
	"references":               {field: "references"},
	"referencias":              {field: "references"},
	"deliverables":             {field: "deliverables"},
	"entregables":              {field: "deliverables"},
}

// normalizeTitle folds a section title so that the accents and the case do
// not decide what a section means: a person writing "Criterios de aceptacion"
// and a person writing "Criterios de aceptación" wrote the same section.
func normalizeTitle(title string) string {
	title = strings.ToLower(strings.TrimSpace(title))
	replacements := strings.NewReplacer(
		"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u",
		"Á", "a", "É", "e", "Í", "i", "Ó", "o", "Ú", "u",
		"ñ", "n", "Ñ", "n", "ü", "u", "Ü", "u",
	)
	return strings.Join(strings.Fields(replacements.Replace(title)), " ")
}

// specSection says where a section of the specification goes.
type specSection struct {
	field   string
	prose   bool
	grouped bool
}

// ParseSpec reads a specification written as markdown and returns it.
//
// The document is a sequence of sections, each one titled with a level two
// heading, and the items of a section are its bullets. A section of tests is
// grouped by its level three headings: the unitarias, the integracion, the
// e2e.
//
// A title that is not part of the specification is refused. Silently dropping
// what a person wrote is worse than refusing it: the person would believe the
// section travelled with the ticket, and it did not.
func ParseSpec(markdown string) (*project.WorkSpec, error) {
	spec := &project.WorkSpec{}
	lines := strings.Split(markdown, "\n")

	var (
		section      specSection
		sectionTitle string
		known        bool
		prose        []string
		items        []string
		groups       []project.WorkTestGroup
		groupKind    string
		groupItems   []string
	)

	flush := func() {
		if !known {
			return
		}
		switch section.field {
		case "context":
			spec.Context = strings.TrimSpace(strings.Join(prose, "\n"))
		case "objective":
			spec.Objective = strings.TrimSpace(strings.Join(prose, "\n"))
		case "requirements":
			spec.Requirements = append(spec.Requirements, items...)
		case "acceptance":
			spec.Acceptance = append(spec.Acceptance, items...)
		case "technical":
			spec.Technical = append(spec.Technical, items...)
		case "references":
			spec.References = append(spec.References, items...)
		case "deliverables":
			spec.Deliverables = append(spec.Deliverables, items...)
		case "tests":
			if groupKind != "" {
				groups = append(groups, project.WorkTestGroup{Kind: groupKind, Items: groupItems})
			}
			spec.Tests = append(spec.Tests, groups...)
		}
		prose, items, groups, groupKind, groupItems = nil, nil, nil, "", nil
	}

	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "## ") && !strings.HasPrefix(trimmed, "### ") {
			flush()
			title := normalizeTitle(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			resolved, ok := specSections[title]
			if !ok {
				return nil, fmt.Errorf("worklog: %q is not a section of the specification", title)
			}
			section, known = resolved, true
			sectionTitle = title
			continue
		}
		if strings.HasPrefix(trimmed, "### ") && known && !section.grouped {
			return nil, fmt.Errorf("worklog: the section %q has no groups", sectionTitle)
		}
		if strings.HasPrefix(trimmed, "### ") && known && section.grouped {
			if groupKind != "" {
				groups = append(groups, project.WorkTestGroup{Kind: groupKind, Items: groupItems})
			}
			groupKind = strings.TrimSpace(strings.TrimPrefix(trimmed, "### "))
			groupItems = nil
			continue
		}
		if !known || trimmed == "" {
			continue
		}
		if marker := itemMarker(trimmed); marker > 0 {
			item := strings.TrimSpace(trimmed[marker:])
			// A checkbox says that nobody checked it yet; the item is what
			// matters, and the state of the box belongs to the work.
			item = strings.TrimSpace(strings.TrimPrefix(item, "[ ]"))
			item = strings.TrimSpace(strings.TrimPrefix(item, "[x]"))
			item = strings.TrimSpace(strings.TrimPrefix(item, "[X]"))
			if item == "" {
				continue
			}
			if section.grouped {
				if groupKind == "" {
					return nil, fmt.Errorf("worklog: the tests of the section %q name no kind", sectionTitle)
				}
				groupItems = append(groupItems, item)
				continue
			}
			items = append(items, item)
			continue
		}
		if !section.prose {
			return nil, fmt.Errorf("worklog: the section %q holds prose, and it takes a list of items", sectionTitle)
		}
		prose = append(prose, trimmed)
	}
	flush()

	if err := spec.Validate(); err != nil {
		return nil, err
	}
	if spec.IsEmpty() {
		return nil, fmt.Errorf("worklog: the specification names no section")
	}
	return spec, nil
}

// itemMarker returns how many characters the marker of a list item takes, or
// zero when the line is not an item.
//
// The marker is not always two characters: an ordered list writes "10. ", and
// cutting a fixed two characters off would leave the rest of the number in
// front of the item.
func itemMarker(line string) int {
	for _, marker := range []string{"- ", "* ", "+ "} {
		if strings.HasPrefix(line, marker) {
			return len(marker)
		}
	}
	// An ordered list: "1. ", "2) ", "10. "
	digits := 0
	for digits < len(line) && line[digits] >= '0' && line[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits+1 >= len(line) {
		return 0
	}
	if (line[digits] == '.' || line[digits] == ')') && line[digits+1] == ' ' {
		return digits + 2
	}
	return 0
}
