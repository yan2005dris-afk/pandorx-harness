package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/delegation"
)

// consolidateCommands gives each family of commands one home, the way
// `pandorx status` replaced the status commands: knowledge, project memory,
// PDD documents, reviews, code analysis and the effective catalog. Every old
// name keeps working as a hidden alias for one release.
func consolidateCommands(root *cobra.Command) {
	// knowledge: the shared technical knowledge base.
	knowledge := &cobra.Command{Use: "knowledge", Short: "Search, store and sync the shared technical knowledge base"}
	knowledge.AddCommand(
		renamed(newSearchKnowledgeCmd(), "search"),
		knowledgeRememberCommand("remember", "Store shared technical knowledge with its source"),
		renamed(newSyncDocsCmd(), "sync"),
		newKnowledgeSeedCmd(),
	)
	root.AddCommand(knowledge)

	// memory: decisions, work log and relations of this project.
	memoryCommands := []*cobra.Command{
		projectMemoryRecordCommand("remember", "Store a structured project-memory declaration with caller provenance"),
		newMemoryReviewCmd(),
	}
	memoryCommands = append(memoryCommands, newMemoryLifecycleCommands()...)
	memoryCommands = append(memoryCommands,
		relationCommand("relate", "Link two records with a typed relation", createRelation),
		relationCommand("related", "Read one-hop incoming or outgoing record relations", relatedRecords),
	)
	mustFind(root, "memory").AddCommand(memoryCommands...)

	// pdd: every command over PDD documents.
	validate := &cobra.Command{Use: "validate", Short: "Validate PDD plans and review artifacts"}
	validate.AddCommand(
		renamed(newPlanValidateCmd(), "plan"),
		renamed(detach(NewReviewCmd(), "validate"), "review"),
	)
	search := &cobra.Command{Use: "search", Short: "Search PDD tasks and specs"}
	search.AddCommand(newSearchTasksCmd(), newSearchSpecsCmd())
	mustFind(root, "pdd").AddCommand(renamed(newPlanScaffoldCmd(), "scaffold"), validate, search)

	// review: decisions at the review checkpoint, and re-running the lenses.
	mustFind(root, "review").AddCommand(renamed(detach(NewLineageCmd(), "review"), "rerun"))
	// run: inspecting execution runs lives with the flow runner.
	mustFind(root, "run").AddCommand(newRunShowCmd(), newRunListCmd())
	// code: static analysis lives with the rest of the code commands.
	mustFind(root, "code").AddCommand(detach(NewReviewCmd(), "complexity"))
	// capability: the effective (merged) catalog next to the stored one.
	mustFind(root, "capability", "profile").AddCommand(
		catalogReportCommand("effective", "List effective roles, sources and available providers", delegation.ListRoles))
	mustFind(root, "capability", "skill").AddCommand(
		catalogReportCommand("effective", "List effective skill IDs and descriptions", delegation.ListAvailableSkills))
	// hooks: deterministic Git and agent lifecycle hooks under one group.
	hooks := &cobra.Command{Use: "hooks", Short: "Install and manage deterministic Git and agent hooks"}
	hooks.AddCommand(renamed(newInstallHooksCmd(), "install"))
	root.AddCommand(hooks)
	// sync: applying presets, verifying and reverting live under sync.
	mustFind(root, "sync").AddCommand(NewApplyCmd())

	for old, replacement := range map[string]string{
		"search-knowledge":    "pandorx knowledge search",
		"remember-knowledge":  "pandorx knowledge remember",
		"sync-docs":           "pandorx knowledge sync",
		"remember-project":    "pandorx memory remember",
		"create-relation":     "pandorx memory relate",
		"get-related-records": "pandorx memory related",
		"list-roles":          "pandorx capability profile effective",
		"list-skills":         "pandorx capability skill effective",
		"plan scaffold":       "pandorx pdd scaffold",
		"plan validate":       "pandorx pdd validate plan",
		"review validate":     "pandorx pdd validate review",
		"review complexity":   "pandorx code complexity",
		"search tasks":        "pandorx pdd search tasks",
		"search specs":        "pandorx pdd search specs",
		"lineage review":      "pandorx review rerun",
		"install-hooks":       "pandorx hooks install",
		"apply":               "pandorx sync apply",
	} {
		deprecatedAlias(mustFind(root, strings.Fields(old)...), replacement)
	}
	// The old groups only held what moved; internal/hook entrypoints stay callable but hidden from top-level help.
	for _, hidden := range []string{"plan", "search", "hook-guard", "trace", "test"} {
		mustFind(root, hidden).Hidden = true
	}
}

// mustFind returns the command at path; a missing one is a programming error.
func mustFind(root *cobra.Command, path ...string) *cobra.Command {
	c, _, err := root.Find(path)
	if err != nil || c == nil || c.Name() != path[len(path)-1] {
		panic(fmt.Sprintf("consolidate: command %q not found", strings.Join(path, " ")))
	}
	return c
}

// detach takes a freshly built subcommand out of its group so it can live in
// another one, without exporting its constructor.
func detach(group *cobra.Command, name string) *cobra.Command {
	c := mustFind(group, name)
	group.RemoveCommand(c)
	return c
}

// renamed gives cmd a new name and keeps the arguments of its usage line.
func renamed(cmd *cobra.Command, name string) *cobra.Command {
	if _, args, ok := strings.Cut(cmd.Use, " "); ok {
		cmd.Use = name + " " + args
	} else {
		cmd.Use = name
	}
	return cmd
}
