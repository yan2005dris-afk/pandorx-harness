package cli

import agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

// SlashCommand defines one canonical Pandorx slash command that can be published
// into external agents' interactive command interfaces.
type SlashCommand = agents.SlashCommand

// DefaultSlashCommands returns the canonical set of Pandorx slash commands:
// status, delegate, lineage, and wizard.
func DefaultSlashCommands() []agents.SlashCommand {
	return agents.DefaultSlashCommands()
}
