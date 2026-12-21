package capabilities

import "github.com/yan2005dris-afk/pandorx/internal/config"

// BuiltinRoles returns the roles pandorx ships.
//
// A role is a contract: the runtime that runs it, the model it runs on, and
// the capabilities it carries. The three roles follow the PDD execution order:
// orchestrator (planning, architecture, decomposition and delegation),
// implementer (implementation code and evidence), and reviewer (adversarial review).
// The approval between Orchestrator and Implementer belongs to the human, not to
// another agent role.
//
// The models are the defaults of the configuration, so the catalog and the
// configuration agree before anybody touches either. The provider of a role is
// the provider of its model in the model catalog, and a test keeps the two in
// agreement.
//
// A shipped role declares the skills that belong to its work. A skill is what
// says what "done" means for a kind of task, so it belongs to the roles whose
// work that is: the implementer writes the code and the reviewer judges it,
// and both need the same vocabulary of a finished frontend. The orchestrator
// brings none: its knowledge comes from decisions with provenance, not from
// a bundle of instructions.
//
// The tool allowlist is left empty on purpose: the semantics of an empty
// allowlist — no tool at all, or no restriction — have to be settled before
// the allowlist is enforced. Shipping a guess would either block the tools of
// the role or open them.
//
// Every shipped role says how much it explains and who it explains to. The
// orchestrator answers to the person, with the level that person's knowledge
// asks for. The implementer and the reviewer report to the orchestrator, and
// they report in full: what they found, what failed and what they did.
func BuiltinRoles() []AgentProfile {
	return []AgentProfile{
		{
			ID:          "orchestrator",
			Version:     "1.0.0",
			Description: "Plans the work, specifies architecture, breaks it down, and delegates the pieces to other agents.",
			Source:      "pandorx:builtin",
			Provider:    config.ProviderClaude,
			Model:       config.DefaultOrchestratorModel,
			Explanation: config.DefaultExplanationLevel,
			Audience:    config.AudiencePerson,
		},
		{
			ID:          "implementer",
			Version:     "1.0.0",
			Description: "Implementation work: writes the code, validates it, and escalates the decisions it may not take.",
			Source:      "pandorx:builtin",
			Provider:    config.ProviderAntigravity,
			Model:       config.DefaultImplementerModel,
			Explanation: config.ExplanationDetailed,
			Audience:    config.AudienceAgent,
			SkillIDs:    []string{"impeccable", "better-ui"},
			ToolAllowlist: []string{
				"search_memory",
				"search_lineage",
				"search_knowledge",
				"create_relation",
				"get_related_records",
				"sync_docs",
				"task_status",
				"next_task",
				"list_roles",
				"list_available_skills",
				"remember_knowledge",
				"remember_project",
				"list_work_items",
				"read_work_item",
			},
		},
		{
			ID:          "reviewer",
			Version:     "1.0.0",
			Description: "Review against the task, the plan, the tests and the edge cases, and fixes what is small.",
			Source:      "pandorx:builtin",
			Provider:    config.ProviderAntigravity,
			Model:       config.DefaultReviewerModel,
			Explanation: config.ExplanationDetailed,
			Audience:    config.AudienceAgent,
			SkillIDs:    []string{"impeccable", "better-ui"},
			ToolAllowlist: []string{
				"search_memory",
				"search_lineage",
				"search_knowledge",
				"create_relation",
				"get_related_records",
				"sync_docs",
				"task_status",
				"next_task",
				"list_roles",
				"list_available_skills",
				"remember_knowledge",
				"remember_project",
				"list_work_items",
				"read_work_item",
			},
		},
	}
}

// SkillsOfRoles returns the identifiers of the skills the roles given bring,
// in the order the roles come, without repeats.
//
// A skill that belongs to two roles is one skill: what the installer
// publishes is the union, and publishing it twice would be two files with the
// same name in the same place.
func SkillsOfRoles(roles []AgentProfile) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, role := range roles {
		for _, id := range role.SkillIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
