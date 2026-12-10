package delegate

import (
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func projectWorkspace(cfg Config) string {
	if cfg.ProjectWorkspace != "" {
		return cfg.ProjectWorkspace
	}
	return cfg.WorkspaceDir
}

func sqlitePlanInstructions(cfg Config, slug string) string {
	workspace := " --workspace " + shellArgument(projectWorkspace(cfg))
	database := ""
	if cfg.ProjectDBPath != "" {
		database = " --db " + shellArgument(cfg.ProjectDBPath)
	}
	return "## PDD plan and project memory\n" +
		"The approved plan is in the project SQLite board. Before starting, run:\n" +
		"pandorx task show " + shellArgument(slug) + workspace + database + " --json\n" +
		"Use the plan_markdown field for the requirements and scope. " +
		"The workspace argument identifies the project database; keep code changes in your assigned worktree. " +
		"For relevant decisions, conventions, or contracts, query the same project with:\n" +
		"pandorx memory search '<focused search terms>'" + workspace + database + " --source memory"
}

func sqliteReviewPrompt(cfg Config, ticket *project.WorkLogEntry, canRead bool) string {
	if canRead {
		return sqlitePlanInstructions(cfg, ticket.ID)
	}
	return "## PDD plan from the project SQLite board\n" + ticket.Body
}

func shellArgument(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
