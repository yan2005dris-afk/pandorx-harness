// Package apply_skills publishes the skills of the chosen roles into the
// agents the person chose.
//
// The apply is a layer, not an edit. Pandorx writes the canonical file of
// every skill once — ~/.agents/skills/<id>/SKILL.md — and each agent
// receives the reference its runtime supports: the file itself for the
// agents that scan the shared layer, a link for the ones that insist on
// their own prefix, an entry in an index for the ones that have one.
//
// Everything it writes is recorded in the manifest of the agents, and only
// what the manifest records is undone. A file the person owns is never
// overwritten and never deleted.
package apply_skills

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// SyncReport is what the sync did, or what it would do.
//
// It answers the two questions the person has: which agents were updated
// and which files were written, plus what was left alone and why.
type SyncReport struct {
	// AgentsUpdated are the installed agents processed by this sync.
	AgentsUpdated []string `json:"agents_updated"`

	// FilesWritten are the files pandorx wrote or would write.
	FilesWritten []string `json:"files_written"`

	// Skipped is what was not published, and why.
	Skipped []SyncSkipped `json:"skipped"`

	// DryRun says the report is a plan and not a fact.
	DryRun bool `json:"dry_run"`

	// Skills contains the outcome for each skill considered by the sync.
	Skills []SyncSkillResult `json:"skills,omitempty"`
}

// SyncSkillResult describes the canonical body and references of one skill.
type SyncSkillResult struct {
	ID            string               `json:"id"`
	Status        string               `json:"status"`
	CanonicalPath string               `json:"canonical_path"`
	References    []SyncSkillReference `json:"references,omitempty"`
	BackupPath    string               `json:"backup_path,omitempty"`
}

// SyncSkillReference is one agent's pointer to a canonical skill body.
type SyncSkillReference struct {
	Agent     agents.AgentID `json:"agent"`
	Mechanism string         `json:"mechanism"`
	Target    string         `json:"target"`
}

type syncSkillReference struct {
	skill string
	SyncSkillReference
}

// SyncSkipped is one agent or skill the sync did not publish, and why.
type SyncSkipped struct {
	// Agent is the agent the skip is about, when empty it is a global skip.
	Agent agents.AgentID `json:"agent,omitempty"`

	// Skill is the identifier of the skill, when the skip is about one skill.
	Skill string `json:"skill,omitempty"`

	// Reason says why it was skipped, in words the person can read.
	Reason string `json:"reason"`
}

// SyncService synchronizes the configurations of already-installed agents
// without re-running the full setup flow.
//
// "Installed" means an agent that appears in manifest.Global.Published:
// pandorx already wrote something in its home, so refreshing it is safe and
// expected. Agents not in Published were never chosen by the person and are
// left untouched.
type SyncService struct {
	manifest Manifest
	catalog  Catalog
	env      Environment
	agents   []agents.Descriptor
}

// NewSyncService builds the sync service.
//
// The dependencies are the same ones the apply service uses: the manifest
// records what was chosen and published, the catalog holds the skills and
// MCP servers, the environment resolves the home directory, and the agents
// registry describes where each agent keeps its configuration.
func NewSyncService(manifest Manifest, catalog Catalog, env Environment, agents []agents.Descriptor) *SyncService {
	return &SyncService{
		manifest: manifest,
		catalog:  catalog,
		env:      env,
		agents:   agents,
	}
}

// Sync refreshes the configurations of every installed agent.
//
// Installed agents are the ones recorded in manifest.Global.Published.
// For each one, the sync re-applies the skills and MCP servers from the
// catalog, using the same idempotent logic as Apply: a file that already
// matches is left unchanged, a file the person owns is never overwritten.
// Agents that were never installed are skipped.
func (s *SyncService) Sync(ctx context.Context, req Request) (*SyncReport, error) {
	manifestMutation.Lock()
	defer manifestMutation.Unlock()
	manifest, _, err := s.manifest.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the manifest: %w", err)
	}

	// Installed agents: the ones pandorx already published to.
	installed := installedAgents(manifest)
	if len(installed) == 0 {
		return &SyncReport{DryRun: req.DryRun}, nil
	}
	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	// Re-apply only to installed agents, without changing what targets the
	// person chose during setup. The wrapper overrides targets for the read
	// that Apply performs, and restores them on write so setup choices survive.
	wrapped := &syncManifest{
		Manifest:  s.manifest,
		installed: installed,
		original:  manifest,
	}
	applyService := NewService(wrapped, s.catalog, s.env, s.agents)
	report, err := applyService.apply(ctx, req)
	if err != nil {
		return nil, err
	}

	syncReport := &SyncReport{
		DryRun:        req.DryRun,
		AgentsUpdated: make([]string, 0, len(installed)),
	}
	for _, id := range installed {
		syncReport.AgentsUpdated = append(syncReport.AgentsUpdated, string(id))
	}
	results := map[string]*SyncSkillResult{}
	files := map[string]bool{}
	addFile := func(path string) {
		if path != "" && !files[path] {
			files[path] = true
			syncReport.FilesWritten = append(syncReport.FilesWritten, path)
		}
	}
	for _, canonical := range report.canonicalSkills {
		result := &SyncSkillResult{
			ID: canonical.ID, Status: syncSkillStatus(canonical.Action),
			CanonicalPath: canonical.Path, BackupPath: canonical.BackupPath,
		}
		results[canonical.ID] = result
		if canonical.Written {
			addFile(canonical.Path)
		}
		if canonical.BackupWritten {
			addFile(canonical.BackupPath)
		}
	}
	for _, publication := range report.Published {
		result := results[publication.Skill]
		if result == nil {
			result = &SyncSkillResult{
				ID:            publication.Skill,
				CanonicalPath: filepath.Join(home, filepath.FromSlash(canonicalDirName), canonicalSkillDirName(publication.Skill), "SKILL.md"),
			}
			results[publication.Skill] = result
		}
		result.References = append(result.References, SyncSkillReference{
			Agent: publication.Agent, Mechanism: publication.Mechanism, Target: publication.Target,
		})
		if publication.Action == ActionWritten {
			addFile(publication.Target)
		}
	}
	for _, mcpPub := range report.PublishedMCP {
		if mcpPub.Action == ActionWritten {
			addFile(mcpPub.Target)
		}
	}
	for _, rolePub := range report.PublishedRoles {
		if rolePub.Action == ActionWritten {
			addFile(rolePub.Target)
		}
	}
	for _, commandPub := range report.PublishedCommands {
		if commandPub.Action == ActionWritten {
			addFile(commandPub.Target)
		}
	}
	for _, skipped := range report.Skipped {
		syncReport.Skipped = append(syncReport.Skipped, SyncSkipped{
			Agent:  skipped.Agent,
			Skill:  skipped.Skill,
			Reason: skipped.Reason,
		})
		if skipped.Skill != "" && results[skipped.Skill] == nil {
			results[skipped.Skill] = &SyncSkillResult{
				ID: skipped.Skill, Status: "conflict",
				CanonicalPath: filepath.Join(home, filepath.FromSlash(canonicalDirName), canonicalSkillDirName(skipped.Skill), "SKILL.md"),
			}
		}
	}
	for _, retained := range report.syncReferences {
		result := results[retained.skill]
		if result == nil {
			continue
		}
		found := false
		for _, reference := range result.References {
			if reference.Agent == retained.Agent {
				found = true
				break
			}
		}
		if !found {
			result.References = append(result.References, retained.SyncSkillReference)
		}
	}
	skillIDs := make([]string, 0, len(results))
	for id := range results {
		skillIDs = append(skillIDs, id)
	}
	sort.Strings(skillIDs)
	for _, id := range skillIDs {
		syncReport.Skills = append(syncReport.Skills, *results[id])
	}

	return syncReport, nil
}

func syncSkillStatus(action string) string {
	switch action {
	case ActionWritten:
		return "updated"
	case ActionUnchanged:
		return "unchanged"
	case ActionAdopted:
		return "adopted"
	default:
		return "conflict"
	}
}

// installedAgents returns the identifiers of the agents pandorx has already
// published to, in stable sorted order. These are the agents that count as
// installed for sync purposes.
func installedAgents(manifest agents.Manifest) []agents.AgentID {
	out := make([]agents.AgentID, 0, len(manifest.Global.Published))
	for id := range manifest.Global.Published {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// syncManifest wraps a manifest so Apply re-publishes only to the installed
// agents, while keeping the person's original setup targets intact on write.
type syncManifest struct {
	Manifest
	installed []agents.AgentID
	original  agents.Manifest
}

// Read returns the manifest with target agents overridden by the installed
// ones, so the apply logic re-publishes exactly where pandorx already wrote.
func (m *syncManifest) Read(ctx context.Context) (agents.Manifest, bool, error) {
	man, exists, err := m.Manifest.Read(ctx)
	if err != nil {
		return man, exists, err
	}
	man.Global.Targets.Agents = m.installed
	// Roles, skills and MCP servers come from the setup choices the person
	// already made; they are preserved so the sync reapplies the same
	// configuration that was originally installed.
	return man, exists, nil
}

// Write restores the original targets before persisting, so a sync never
// changes which agents the person chose during setup.
func (m *syncManifest) Write(ctx context.Context, man agents.Manifest) error {
	man.Global.Targets = m.original.Global.Targets
	return m.Manifest.Write(ctx, man)
}

// Compile-time interface satisfaction.
var _ Manifest = (*syncManifest)(nil)

// Governance bridge: SyncService consumes the same catalog and manifest
// ports as Apply, so no new interfaces are introduced.
var (
	_ = governance.Skill{}
	_ = agents.AgentID("")
)
