package skills

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// canonicalDirName is the directory of the shared canonical layer, relative
// to the home of the person.
//
// It is the layer the agents that read it natively scan: ~/.agents/skills
// is the user scope of Codex and of MiniMax Code, and it is where pandorx
// writes the body of every skill it publishes.
const canonicalDirName = ".agents/skills"

// Service publishes the skills of the chosen roles into the agents the
// person chose.
type Service struct {
	manifest Manifest
	catalog  Catalog
	env      Environment
	agents   []agents.Descriptor
}

// NewService builds the apply service.
//
// The agents are the descriptors of the registry: they say where each
// agent keeps its configuration and which of its locations may be written.
func NewService(manifest Manifest, catalog Catalog, env Environment, agents []agents.Descriptor) *Service {
	return &Service{
		manifest: manifest,
		catalog:  catalog,
		env:      env,
		agents:   agents,
	}
}

var manifestMutation sync.Mutex

// Apply publishes the skills and reports what it did.
//
// The order is the one the process decides: the canonical first, then the
// reference of each agent, and the manifest at the end. A manifest that
// says "published" before the work finished would be lying, and a
// reference without a canonical would point at nothing.
func (s *Service) Apply(ctx context.Context, req Request) (*Report, error) {
	manifestMutation.Lock()
	defer manifestMutation.Unlock()
	return s.apply(ctx, req)
}

func (s *Service) apply(ctx context.Context, req Request) (_ *Report, applyErr error) {
	manifest, _, err := s.manifest.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the manifest: %w", err)
	}
	targets := manifest.Global.Targets
	if len(targets.Agents) == 0 {
		return nil, ErrNoAgentChosen
	}

	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	skills, err := s.catalog.ListSkills(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the skills: %w", err)
	}
	roles, err := s.catalog.ListAgentProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the roles: %w", err)
	}
	mcpServers, err := s.catalog.ListMCPServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the MCP servers: %w", err)
	}

	if req.Preset != "" {
		preset, err := capabilities.ParseCapabilityPreset(string(req.Preset))
		if err != nil {
			return nil, err
		}
		selection := preset.Resolve(mcpServers, skills)
		targets.MCPServers, targets.Skills = selection.MCPServers, selection.Skills
		manifest.Global.Targets = targets
	}

	report := &Report{DryRun: req.DryRun}
	undo := &undoList{}
	defer func() {
		if applyErr != nil {
			applyErr = undo.rollback(applyErr)
		}
	}()

	roleIDs := capabilities.SkillsOfRoles(rolesOf(targets.Roles, roles))

	// The canonical layer: one body per skill, shared by the agents that
	// read it natively and pointed at by the ones that do not.
	canonicalRoot := filepath.Join(home, filepath.FromSlash(canonicalDirName))
	bodies := map[string]*publishedBody{}
	canonical := []agents.CanonicalSkill{}
	for _, id := range skillsToPublish(targets, roles) {
		skill, ok := skillByID(skills, id)
		if !ok {
			report.Skipped = append(report.Skipped, Skipped{Skill: id, Reason: "the catalog does not hold this skill"})
			continue
		}
		body, source, err := s.readBodyForMode(home, skill, req.IsMultiProviderDelegationEnabled(), req.NativeAgents)
		if err != nil {
			report.Skipped = append(report.Skipped, Skipped{Skill: id, Reason: err.Error()})
			continue
		}
		if !matchesSkillName(body.Name, id) {
			report.Skipped = append(report.Skipped, Skipped{
				Skill:  id,
				Reason: fmt.Sprintf("the body names the skill %q and the directory has to be named like it", body.Name),
			})
			continue
		}
		if err := s.assertNotState(home, canonicalRoot); err != nil {
			return nil, err
		}

		previous := previousCanonical(manifest, id)
		published, err := s.publishCanonical(req, canonicalRoot, id, body, source, previous, undo)
		if err != nil {
			if isConflict(err) {
				report.Skipped = append(report.Skipped, Skipped{Skill: id, Reason: err.Error()})
				backupPath := ""
				if previous != nil {
					backupPath = previous.BackupPath
					canonical = append(canonical, *previous)
				}
				report.canonicalSkills = append(report.canonicalSkills, canonicalSyncSkill{
					ID: id, Path: filepath.Join(canonicalRoot, canonicalSkillDirName(id), "SKILL.md"),
					Action: "conflict", BackupPath: backupPath,
				})
				continue
			}
			return nil, fmt.Errorf("publish the body of %q: %w", id, err)
		}
		if previous != nil {
			published.record.References = previous.References
		}
		if id == "pandorx" && source == "builtin:pandorx" && strings.Contains(string(body.Content), "references/") {
			if err := publishPandorxReferences(home, req, published, undo); err != nil {
				return nil, err
			}
		}
		canonical = append(canonical, published.record)
		bodies[id] = published
		report.canonicalSkills = append(report.canonicalSkills, canonicalSyncSkill{
			ID: id, Path: published.record.Path, Action: published.action,
			BackupPath:    published.record.BackupPath,
			Written:       published.action == ActionWritten || (published.action == "adopted" && published.record.BackupPath != ""),
			BackupWritten: published.backupWritten,
		})
	}

	// The reference of every chosen agent.
	publishedAgents := map[agents.AgentID]agents.PublishedAgent{}
	for _, id := range targets.Agents {
		plan, err := s.planFor(id, home)
		if err != nil {
			report.Skipped = append(report.Skipped, Skipped{Agent: id, Reason: err.Error()})
			continue
		}
		record := agents.PublishedAgent{}
		if plan.mechanism.kind == agents.PublishedIndex {
			record.Index = &agents.IndexFile{Path: filepath.Join(plan.home, filepath.FromSlash(plan.mechanism.indexFile))}
		}
		active := make(map[string]bool, len(targets.SkillsForAgent(id, roleIDs)))
		for _, skillID := range targets.SkillsForAgent(id, roleIDs) {
			active[skillID] = true
		}
		if previous := previousAgent(manifest, id); previous != nil {
			reconcileIndex := false
			for _, skill := range previous.Skills {
				if active[skill.ID] {
					continue
				}
				if skill.Kind == agents.PublishedSymlink {
					destination, linkErr := os.Readlink(skill.Target)
					if req.Preset != "" && !presetOwnsLink(skill, destination, linkErr) {
						continue
					}
					removed, err := s.removeLink(req, id, skill)
					if err != nil {
						report.Skipped = append(report.Skipped, Skipped{Agent: id, Skill: skill.ID, Reason: err.Error()})
						continue
					}
					if !req.DryRun && removed.Action == ActionRemoved && linkErr == nil {
						undo.add(func() error { return os.Symlink(destination, skill.Target) })
					}
					report.Removed = append(report.Removed, removed)
				}
				if plan.mechanism.kind == agents.PublishedIndex {
					reconcileIndex = true
				}
			}
			if reconcileIndex {
				reconciled, err := s.reconcileIndexIncludeOnly(req, plan, record.Index, targets.SkillsForAgent(id, roleIDs), undo)
				if err != nil {
					return nil, fmt.Errorf("reconcile the index of %s: %w", id, err)
				}
				record.Index = reconciled
			}
		}
		for _, skillID := range orderedSkills(bodies) {
			if !active[skillID] {
				continue
			}
			body := bodies[skillID]
			publication, err := s.publishForAgent(req, plan, body, previousAgent(manifest, id), record.Index, undo)
			if err != nil {
				if isConflict(err) {
					report.Skipped = append(report.Skipped, Skipped{Agent: id, Skill: skillID, Reason: err.Error()})
					continue
				}
				// A write that failed: the apply stops and undoes
				// what it wrote, so the machine is not left half
				// published.
				return nil, fmt.Errorf("publish %q for %s: %w", skillID, id, err)
			}
			if publication == nil {
				continue
			}
			report.Published = append(report.Published, *publication)
			record.Skills = append(record.Skills, publicationRecord(publication, body))
		}
		if previous := previousAgent(manifest, id); previous != nil {
			for _, skill := range previous.Skills {
				if active[skill.ID] && bodies[skill.ID] == nil {
					record.Skills = append(record.Skills, skill)
					report.syncReferences = append(report.syncReferences, syncSkillReference{
						skill: skill.ID,
						SyncSkillReference: SyncSkillReference{
							Agent: id, Mechanism: skill.Kind, Target: skill.Target,
						},
					})
				}
			}
		}
		previous := manifest.Global.Published[id]
		mcpIDs := targets.MCPServersForAgent(id)
		retired, err := s.retireOwnMCPServer(req, id, previous.MCPServers, report, undo)
		if err != nil {
			return nil, err
		}
		previous.MCPServers = retired
		previous.MCPServers = s.preserveRetiredMCP(req, plan, mcpServers, mcpIDs, previous.MCPServers, report)
		unavailable := unavailableRetiredMCPServerIDs(mcpServers)
		activeMCPIDs := make([]string, 0, len(mcpIDs))
		for _, mcpID := range mcpIDs {
			if mcpID == ownMCPServerID {
				// Never published again, whatever the catalog or a role says:
				// Pandorx is driven through its CLI.
				if !slices.ContainsFunc(report.Skipped, func(item Skipped) bool {
					return item.Agent == id && item.Skill == mcpID
				}) {
					report.Skipped = append(report.Skipped, Skipped{Agent: id, Skill: mcpID,
						Reason: "Pandorx's own MCP server is retired: Pandorx is driven through its CLI"})
				}
				continue
			}
			if unavailable[mcpID] {
				if !slices.ContainsFunc(previous.MCPServers, func(record agents.PublishedMCPServer) bool { return record.ID == mcpID }) {
					report.Skipped = append(report.Skipped, Skipped{
						Agent: id, Skill: mcpID,
						Reason: "the retired MCP server is no longer in the catalog; it was not published and will not be restored automatically",
					})
				}
				continue
			}
			activeMCPIDs = append(activeMCPIDs, mcpID)
		}
		mcpIDs = activeMCPIDs
		_, hasOverride := targets.AgentMCPServers[id]
		switch {
		case !req.IsMultiProviderDelegationEnabled():
			record.MCPServers = previous.MCPServers
			if len(mcpIDs) != 0 {
				report.Skipped = append(report.Skipped, Skipped{Agent: id, Reason: "multi-provider delegation is disabled: MCP server publishing skipped"})
			}
		case hasOverride || req.Preset != "":
			var err error
			record.MCPServers, err = s.reconcileAgentMCP(req, plan, mcpServers, mcpIDs, previous.MCPServers, report, undo)
			if err != nil {
				return nil, err
			}
		case len(mcpIDs) > 0:
			pubs, skipped, err := s.publishMCPServers(req, id, plan, mcpServers, mcpIDs, undo)
			if err != nil {
				return nil, fmt.Errorf("publish MCP servers for %s: %w", id, err)
			}
			report.Skipped = append(report.Skipped, skipped...)
			record.MCPServers = mergeMCPServerRecords(previous.MCPServers, recordMCPPublications(report, pubs))
		default:
			record.MCPServers = previous.MCPServers
		}

		roleDir, hasRoleDir := s.roleTargetDir(plan)
		if len(targets.Roles) > 0 && hasRoleDir && !filepath.IsAbs(roleDir) &&
			strings.TrimSpace(req.ProjectDir) == "" && !slices.Contains(req.Scopes, ScopeProject) {
			report.Skipped = append(report.Skipped, Skipped{
				Agent: id, Reason: "project root is required for project roles",
			})
			record.Roles = previous.Roles
		} else if len(targets.Roles) > 0 {
			rolePubs, skipped, err := s.publishRoles(req, id, roleDir, hasRoleDir, roles, targets.Roles, previousAgent(manifest, id), undo)
			if err != nil {
				return nil, fmt.Errorf("publish roles for %s: %w", id, err)
			}
			report.PublishedRoles = append(report.PublishedRoles, rolePubs...)
			report.Skipped = append(report.Skipped, skipped...)
			for _, pub := range rolePubs {
				record.Roles = append(record.Roles, agents.PublishedRole{
					ID:      pub.Role,
					Target:  pub.Target,
					Digest:  pub.Digest,
					Created: pub.Created,
				})
			}
		}

		cmdPubs, cmdSkipped, err := s.publishCommands(req, id, plan, previousAgent(manifest, id), undo)
		if err != nil {
			return nil, fmt.Errorf("publish slash commands for %s: %w", id, err)
		}
		report.PublishedCommands = append(report.PublishedCommands, cmdPubs...)
		report.Skipped = append(report.Skipped, cmdSkipped...)
		for _, pub := range cmdPubs {
			record.Commands = append(record.Commands, agents.PublishedCommand{
				ID:      pub.Command,
				Name:    pub.Name,
				Target:  pub.Target,
				Digest:  pub.Digest,
				Created: pub.Created,
			})
		}

		if err := s.publishOperatingInstructions(req, id, plan, mcpIDs, undo); err != nil {
			return nil, fmt.Errorf("publish operating instructions for %s: %w", id, err)
		}

		publishedAgents[id] = record
	}

	// The manifest is written at the end: a manifest that says "published"
	// before the work finished would be lying.
	manifest.Version = 2
	manifest.Global.Published = maps.Clone(manifest.Global.Published)
	if manifest.Global.Published == nil {
		manifest.Global.Published = map[agents.AgentID]agents.PublishedAgent{}
	}
	for id, record := range publishedAgents {
		manifest.Global.Published[id] = record
	}
	if req.Preset != "" {
		canonical = s.prunePresetSkills(req, home, manifest, canonicalRoot, canonical, skillsToPublish(targets, roles), report, undo)
	}
	manifest.Global.Canonical = canonical
	if !req.DryRun {
		if err := s.manifest.Write(ctx, manifest); err != nil {
			return nil, fmt.Errorf("write the manifest: %w", err)
		}
	}
	return report, nil
}

// Revert undoes what pandorx published.
//
// Only what the manifest says is pandorx's is undone. A file the person
// owns is left alone, and a file somebody edited after pandorx wrote it is
// left alone too: the digest is what tells the two apart.
func (s *Service) Revert(ctx context.Context, req Request) (_ *Report, revertErr error) {
	manifestMutation.Lock()
	defer manifestMutation.Unlock()
	manifest, _, err := s.manifest.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the manifest: %w", err)
	}
	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	report := &Report{DryRun: req.DryRun}
	undo := &undoList{}
	defer func() {
		if revertErr != nil {
			revertErr = undo.rollback(revertErr)
		}
	}()

	// The agents that lose their references.
	remaining := map[agents.AgentID]agents.PublishedAgent{}
	for id, record := range manifest.Global.Published {
		remaining[id] = record
	}

	for id, record := range manifest.Global.Published {
		for _, skill := range record.Skills {
			switch skill.Kind {
			case agents.PublishedSymlink:
				removed, err := s.removeLink(req, id, skill)
				if err != nil {
					report.Skipped = append(report.Skipped, Skipped{Agent: id, Skill: skill.ID, Reason: err.Error()})
					continue
				}
				report.Removed = append(report.Removed, removed)
			case agents.PublishedIndex:
				// The index file is shared by all the skills of the
				// agent: it goes when the last one goes.
			}
		}
		if record.Index != nil {
			removed, err := s.removeIndexEntry(req, id, record.Index)
			if err != nil {
				report.Skipped = append(report.Skipped, Skipped{Agent: id, Reason: err.Error()})
			} else {
				report.Removed = append(report.Removed, removed)
			}
		}
		if len(record.MCPServers) > 0 {
			removed, skipped, err := s.removeMCPServers(req, id, record, undo)
			if err != nil {
				return nil, fmt.Errorf("remove MCP servers for %s: %w", id, err)
			}
			report.Removed = append(report.Removed, removed...)
			report.Skipped = append(report.Skipped, skipped...)
		}
		if len(record.Roles) > 0 {
			removed, err := s.removeRoles(req, id, record.Roles)
			if err != nil {
				report.Skipped = append(report.Skipped, Skipped{Agent: id, Reason: err.Error()})
			} else {
				report.Removed = append(report.Removed, removed...)
			}
		}
		if len(record.Commands) > 0 {
			removed, err := s.removeCommands(req, id, record.Commands)
			if err != nil {
				report.Skipped = append(report.Skipped, Skipped{Agent: id, Reason: err.Error()})
			} else {
				report.Removed = append(report.Removed, removed...)
			}
		}
		delete(remaining, id)
	}

	// The canonical layer: a body that no agent points at anymore goes
	// away, and one that another agent still points at stays.
	referenced := map[string]bool{}
	for _, record := range remaining {
		for _, skill := range record.Skills {
			referenced[skill.Source] = true
		}
	}
	canonical := make([]agents.CanonicalSkill, 0, len(manifest.Global.Canonical))
	for _, record := range manifest.Global.Canonical {
		if referenced[record.Path] {
			canonical = append(canonical, record)
			continue
		}
		removed, err := s.removeCanonical(req, home, record)
		if err != nil {
			report.Skipped = append(report.Skipped, Skipped{Skill: record.ID, Reason: err.Error()})
			canonical = append(canonical, record)
			continue
		}
		report.Removed = append(report.Removed, removed)
	}

	manifest.Global.Published = remaining
	manifest.Global.Canonical = canonical
	if !req.DryRun {
		if err := s.manifest.Write(ctx, manifest); err != nil {
			return nil, fmt.Errorf("write the manifest: %w", err)
		}
	}
	return report, nil
}

// skillsToPublish returns the skills the apply publishes: the union, over
// the agents the person chose, of the skills each agent is assigned.
//
// The skills of the chosen roles and the ones the person chose are common
// to every targeted agent; the per-agent skills of AgentSkills add to
// them for the agent they name.
func skillsToPublish(targets agents.ManifestTargets, roles []capabilities.AgentProfile) []string {
	roleIDs := capabilities.SkillsOfRoles(rolesOf(targets.Roles, roles))
	seen := map[string]bool{}
	var order []string
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		order = append(order, id)
	}

	for _, id := range targets.Agents {
		for _, skillID := range targets.SkillsForAgent(id, roleIDs) {
			add(skillID)
		}
	}
	return order
}

// rolesOf returns the roles of the catalog the person chose.
func rolesOf(ids []string, roles []capabilities.AgentProfile) []capabilities.AgentProfile {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	var out []capabilities.AgentProfile
	for _, role := range roles {
		if wanted[role.ID] {
			out = append(out, role)
		}
	}
	return out
}

// skillByID returns the skill of the catalog with this identifier.
func skillByID(skills []capabilities.Skill, id string) (capabilities.Skill, bool) {
	for _, skill := range skills {
		if skill.ID == id {
			return skill, true
		}
	}
	return capabilities.Skill{}, false
}

// orderedSkills returns the identifiers of the published skills, in a
// stable order.
//
// The report and the manifest are files: an order that changes from run to
// run is an order nobody can read twice.
func orderedSkills(bodies map[string]*publishedBody) []string {
	out := make([]string, 0, len(bodies))
	for id := range bodies {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// previousCanonical returns what the manifest says about the canonical of
// a skill, when it says something.
func previousCanonical(manifest agents.Manifest, id string) *agents.CanonicalSkill {
	for i, record := range manifest.Global.Canonical {
		if record.ID == id {
			return &manifest.Global.Canonical[i]
		}
	}
	return nil
}

// previousAgent returns what the manifest says about an agent, when it
// says something.
func previousAgent(manifest agents.Manifest, id agents.AgentID) *agents.PublishedAgent {
	record, ok := manifest.Global.Published[id]
	if !ok {
		return nil
	}
	return &record
}

// isConflict says whether an error is a conflict and not a failure.
func isConflict(err error) bool {
	var c conflict
	return errors.As(err, &c)
}

// undoList is the list of things to undo when the apply fails halfway.
//
// The apply writes several files and one of them can fail. What this run
// wrote is undone, in reverse order, and nothing else: a file the person
// owns is not touched by a failure any more than by a success.
type undoList struct {
	actions []func() error
}

// add registers an action to undo.
func (u *undoList) add(action func() error) {
	u.actions = append(u.actions, action)
}

// run undoes everything, in reverse order.
func (u *undoList) run() error {
	var failures []error
	for i := len(u.actions) - 1; i >= 0; i-- {
		if err := u.actions[i](); err != nil {
			failures = append(failures, fmt.Errorf("undo action %d: %w", i+1, err))
		}
	}
	return errors.Join(failures...)
}

func (u *undoList) rollback(cause error) error {
	if err := u.run(); err != nil {
		return errors.Join(cause, fmt.Errorf("rollback failed: %w", err))
	}
	return cause
}

// readBody reads the body of a skill and parses its frontmatter.
func (s *Service) readBody(home string, skill capabilities.Skill) (skillBody, string, error) {
	return s.readBodyForMode(home, skill, true, nil)
}

// readBodyForMode resolves the body of a skill for the delegation mode. In
// native mode the pandorx and delegate skills also carry the configured
// role-to-subagent table, so the orchestrator spawns the right native agent.
func (s *Service) readBodyForMode(home string, skill capabilities.Skill, multiProvider bool, nativeAgents map[string]map[string]string) (skillBody, string, error) {
	localFirst := skill.ID == "rtk" && skill.Source == "builtin:rtk"
	if localFirst && strings.TrimSpace(skill.Path) != "" {
		body, path, err := readSkillFile(home, skill)
		if !errors.Is(err, os.ErrNotExist) {
			return body, path, err
		}
	}

	// A user-defined skill with the rtk ID still resolves from its own path.
	if skill.ID != "rtk" || localFirst {
		if content, ok := capabilities.BuiltinSkillBodyForMode(skill.ID, multiProvider); ok {
			if !multiProvider && isNativeDelegationSkill(skill.ID) {
				if section := config.RenderNativeAgentsSection(nativeAgents); section != "" {
					content = append(append([]byte{}, content...), section...)
				}
			}
			body, err := parseSkill(content)
			if err != nil {
				return skillBody{}, "", fmt.Errorf("the builtin skill %q is not a skill: %w", skill.ID, err)
			}
			return body, skill.Source, nil
		}
	}
	return readSkillFile(home, skill)
}

// isNativeDelegationSkill reports whether the skill tells the orchestrator how
// to spawn native subagents, and so must name them.
func isNativeDelegationSkill(id string) bool {
	switch id {
	case "pandorx", "pandorx:delegate", "pandorx-delegate", "pandorx_delegate":
		return true
	}
	return false
}

func readSkillFile(home string, skill capabilities.Skill) (skillBody, string, error) {
	if strings.TrimSpace(skill.Path) == "" {
		return skillBody{}, "", fmt.Errorf("the skill %q has no body yet", skill.ID)
	}
	path := resolveHome(home, skill.Path)
	content, err := os.ReadFile(path)
	if err != nil {
		return skillBody{}, "", fmt.Errorf("the body of the skill %q is not readable at %s: %w", skill.ID, path, err)
	}
	body, err := parseSkill(content)
	if err != nil {
		return skillBody{}, "", fmt.Errorf("the body of the skill %q is not a skill: %w", skill.ID, err)
	}
	resources, err := capabilities.ReadSkillResources(path)
	if err != nil {
		return skillBody{}, "", fmt.Errorf("the resources of the skill %q are not readable: %w", skill.ID, err)
	}
	body.Resources = resources
	return body, path, nil
}

// resolveHome expands a leading ~ in a path that came from the catalog.
func resolveHome(home, path string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, filepath.FromSlash(path[2:]))
	}
	return filepath.Clean(path)
}

// writeFileAtomic writes a file next to where it belongs and renames it
// over the target.
//
// A file that is half written is a file an agent reads as a broken skill,
// and the rename is atomic: nobody sees the half.
func writeFileAtomic(path string, content []byte) error {
	return writeFileAtomicWithPermissions(path, content, true)
}

func writePrivateFileAtomic(path string, content []byte) error {
	return writeFileAtomicWithPermissions(path, content, false)
}

func writeFileAtomicWithPermissions(path string, content []byte, preserveExistingPermissions bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(path); preserveExistingPermissions && err == nil {
		// A file that was already there keeps the permissions it had:
		// the merge is about its content, not about its mode.
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".pandorx-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// removeFile removes a file and the directory that held it, when the
// directory is left empty.
func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	if len(entries) == 0 {
		_ = os.Remove(dir)
	}
	return nil
}
