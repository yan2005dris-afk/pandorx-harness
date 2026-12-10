package run_flow

import (
	"os"
	"path/filepath"
	"strings"
)

// PlanningIntent identifies high-confidence design requests and an ambiguous
// prototype request, leaving ordinary changes on their current route.
func PlanningIntent(workspace, task string) (reason string, clarify bool) {
	task = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u").Replace(strings.ToLower(task))
	contains := func(phrases ...string) bool {
		for _, phrase := range phrases {
			if strings.Contains(task, phrase) {
				return true
			}
		}
		return false
	}
	if contains("no planifiques", "no es un proyecto nuevo", "not a new project") {
		return "", false
	}
	if contains("solo planifica", "solo planificacion", "planning only", "design only", "plan first", "define los contratos antes") {
		return "el pedido solicita diseñar antes de implementar", false
	}
	if contains("plan aprobado", "approved plan", "--ticket", "pdd/progress/", "pdd/plan/") {
		return "", false
	}
	build := contains("construir", "crear", "desarrollar", "empezar", "empecemos", "arrancar", "hagamos", "montar", "quiero hacer", "necesito", "build ", "create ", "start ")
	greenfield := contains("proyecto nuevo", "nuevo proyecto", "sistema nuevo", "nuevo sistema", "nuevo servicio", "servicio nuevo", "aplicacion nueva", "nueva aplicacion", "new project", "new system", "new app", "desde cero", "from scratch")
	if greenfield && build {
		return "el pedido inicia un proyecto o sistema nuevo", false
	}
	prototype := contains("prototipo", "prototype", "repo inicial", "early-stage")
	design := contains("diseñar", "definir", "arquitectura", "contratos", "design", "define", "architecture", "contracts")
	if prototype && design {
		return "el prototipo todavía necesita decisiones de diseño", false
	}
	if prototype && build && workspace != "" && !hasPlanningArtifacts(workspace) {
		return "el pedido menciona un prototipo y no se encontró un diseño previo", true
	}
	return "", false
}

func hasPlanningArtifacts(workspace string) bool {
	for _, relative := range []string{"docs/plan", "pdd/plan", "pdd/progress"} {
		dir := filepath.Join(workspace, filepath.FromSlash(relative))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				return true
			}
		}
	}
	return false
}

const PlanningClarification = "¿Quieres definir el diseño del prototipo antes de implementar?"

const PlanningScopeInstructions = "Planning phase: write only Markdown under docs/plan/. Document requirements, service responsibilities, contracts, data ownership and schema, frontend flows, and operation as applicable. Record open questions and ask for consequential decisions. Deliver the design for approval before implementation."
