package domain

// SlashCommand defines one canonical Pandorx slash command that can be published
// into external agents' interactive command interfaces.
type SlashCommand struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Invocation  string `json:"invocation"`
}

// DefaultSlashCommands returns the canonical set of Pandorx slash commands:
// status, delegate, lineage, and wizard.
func DefaultSlashCommands() []SlashCommand {
	return []SlashCommand{
		{
			ID:          "status",
			Name:        "pandorx:status",
			Description: "Muestra el estado del proyecto, tareas activas y roles asignados.",
			Invocation:  "pandorx status",
		},
		{
			ID:          "delegate",
			Name:        "pandorx:delegate",
			Description: "Invoca la delegación de una tarea a un rol específico.",
			Invocation:  "pandorx delegate",
		},
		{
			ID:          "lineage",
			Name:        "pandorx:lineage",
			Description: "Muestra el historial y linaje de pasos del proyecto.",
			Invocation:  "pandorx lineage",
		},
		{
			ID:          "init",
			Name:        "pandorx:init",
			Description: "Inicializa el workspace y ejecuta el onboarding interactivo SQLite-first.",
			Invocation:  "pandorx init",
		},
	}
}
