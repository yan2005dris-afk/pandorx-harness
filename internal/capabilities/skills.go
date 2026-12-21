package capabilities

import "embed"

//go:embed assets/pandorx/references/*.md
var PandorxReferenceFiles embed.FS

// pandorxSkillBody is the canonical body of the skill that explains how an
// agent drives pandorx through its MCP server.
//
//go:embed assets/rtk/SKILL.md
var rtkSkillBody []byte

//go:embed assets/pandorx/SKILL.md
var pandorxSkillBody []byte

//go:embed assets/pandorx/SKILL_NATIVE.md
var pandorxNativeSkillBody []byte

//go:embed assets/skills/delegate.md
var pandorxDelegateSkillBody []byte

//go:embed assets/skills/delegate_native.md
var pandorxNativeDelegateSkillBody []byte

//go:embed assets/skills/status.md
var pandorxStatusSkillBody []byte

//go:embed assets/skills/search.md
var pandorxSearchSkillBody []byte

//go:embed assets/skills/sync.md
var pandorxSyncSkillBody []byte

//go:embed assets/skills/init.md
var pandorxInitSkillBody []byte

//go:embed assets/pandorx/OPERATING_INSTRUCTIONS.md
var pandorxOperatingInstructionsBody []byte

// OperatingInstructionsBody returns the embedded standard operating instructions
// guide for Pandorx.
func OperatingInstructionsBody() []byte {
	return pandorxOperatingInstructionsBody
}

// BuiltinSkillBody returns the body of a skill that ships inside the binary.
// Defaults to multi-provider delegation mode.
func BuiltinSkillBody(id string) ([]byte, bool) {
	return BuiltinSkillBodyForMode(id, true)
}

// BuiltinSkillBodyForMode returns the body of a builtin skill adapting dynamically
// to whether multi-provider delegation is enabled or single-provider native subagents
// mode is active.
func BuiltinSkillBodyForMode(id string, multiProvider bool) ([]byte, bool) {
	switch id {
	case "rtk":
		return rtkSkillBody, true
	case "pandorx":
		if !multiProvider {
			return pandorxNativeSkillBody, true
		}
		return pandorxSkillBody, true
	case "pandorx:delegate", "pandorx-delegate", "pandorx_delegate":
		if !multiProvider {
			return pandorxNativeDelegateSkillBody, true
		}
		return pandorxDelegateSkillBody, true
	case "pandorx:status", "pandorx-status", "pandorx_status":
		return pandorxStatusSkillBody, true
	case "pandorx:search", "pandorx-search", "pandorx_search":
		return pandorxSearchSkillBody, true
	case "pandorx:sync", "pandorx-sync", "pandorx_sync":
		return pandorxSyncSkillBody, true
	case "pandorx:init", "pandorx-init", "pandorx_init":
		return pandorxInitSkillBody, true
	default:
		return nil, false
	}
}

// ModularSkills returns the 5 canonical modular pandorx skills (`pandorx:delegate`,
// `pandorx:status`, `pandorx:search`, `pandorx:sync`, `pandorx:init`).
func ModularSkills() []Skill {
	return []Skill{
		{
			ID:          "pandorx:delegate",
			Version:     "1.0.0",
			Description: "Delegate tasks and sub-tasks to other agents in the pandorx ecosystem with traced lineage and bounded review.",
			Source:      "builtin:pandorx:delegate",
			Path:        "~/.agents/skills/pandorx-delegate/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
				"trigger": "pandorx delegate",
			},
		},
		{
			ID:          "pandorx:status",
			Version:     "1.0.0",
			Description: "Check the status of active work items, queued background jobs, and execution lineage.",
			Source:      "builtin:pandorx:status",
			Path:        "~/.agents/skills/pandorx-status/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
				"trigger": "pandorx status",
			},
		},
		{
			ID:          "pandorx:search",
			Version:     "1.0.0",
			Description: "Query project memory, architectural decisions, and the global 3-tier knowledge cascade.",
			Source:      "builtin:pandorx:search",
			Path:        "~/.agents/skills/pandorx-search/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
				"trigger": "pandorx memory search",
			},
		},
		{
			ID:          "pandorx:sync",
			Version:     "1.0.0",
			Description: "Synchronize technical documentation from Context7 into local knowledge storage and refresh agent configurations.",
			Source:      "builtin:pandorx:sync",
			Path:        "~/.agents/skills/pandorx-sync/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
				"trigger": "pandorx sync",
			},
		},
		{
			ID:          "pandorx:init",
			Version:     "1.0.0",
			Description: "Run 8-stage architectural onboarding, SQLite-first context initialization, and invariants discovery via pandorx init.",
			Source:      "builtin:pandorx:init",
			Path:        "~/.agents/skills/pandorx-init/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
				"trigger": "pandorx init",
			},
		},
	}
}

// BuiltinSkills returns the skills pandorx offers to install.
//
// A skill is a bundle of instructions an agent reads before doing the work:
// it is the one that says what "done" means for a kind of task. The person
// chooses the ones that belong to the work they do, and every one of them
// says in a line what it is for.
//
// The source is where the skill comes from, so the installer can fetch it
// without knowing anything about the skill itself.
//
// The path is where the body is, once it exists. A skill with a `local:`
// source is already on this machine and names its SKILL.md; a skill from a
// package has no path until the person installs it, and the installer reports
// that instead of publishing an empty one. A skill with a `builtin:` source
// carries its body inside the binary: it is published from there.
//
// Most of the skills are recommended: they are the ones that make the work of
// a frontend look like the work of a frontend, and there is no menu of skills
// where most of the entries are noise.
func BuiltinSkills() []Skill {
	skills := []Skill{
		{
			ID:           "impeccable",
			Version:      "4.1.1",
			Description:  "The whole frontend design workflow: shape, audit, polish, animate, color, typography.",
			Source:       "npm:impeccable",
			Path:         "~/.agents/skills/impeccable/SKILL.md",
			Recommended:  true,
			Dependencies: []string{"npx"},
			ProviderMetadata: map[string]string{
				"install": "npx -y skills add --global --yes pbakaus/impeccable",
				"license": "Apache-2.0",
			},
		},
		{
			ID:           "better-ui",
			Version:      "1.10.2",
			Description:  "The fine polish: radius, optical alignment, shadows, icon states and motion.",
			Source:       "github:jakubkrehel/skills",
			Path:         "~/.agents/skills/better-ui/SKILL.md",
			Recommended:  true,
			Dependencies: []string{"npx"},
			ProviderMetadata: map[string]string{
				"install": "npx -y skills add --global --yes jakubkrehel/skills",
				"license": "MIT",
			},
		},
		{
			ID:          "rtk",
			Version:     "1.0",
			Description: "The proxy that cuts the output of the shell before it reaches the context: the same commands, less noise.",
			Source:      "builtin:rtk",
			Path:        "~/.agents/skills/rtk/SKILL.md",
			Recommended: true,
			ProviderMetadata: map[string]string{
				"license": "Apache-2.0",
			},
		},
		{
			ID:          "pandorx",
			Version:     "1.0.0",
			Description: "Usar pandorx como servidor MCP para delegar trabajo a otros agentes con roles trazados.",
			Source:      "builtin:pandorx",
			Path:        "~/.agents/skills/pandorx/SKILL.md",
			Recommended: true,
		},
	}
	return append(skills, ModularSkills()...)
}
