package skills

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// roleTargetDir returns the directory where custom agent / subagent definitions
// are stored for the given agent plan.
// It consults the locations declared in the agent descriptor.
func (s *Service) roleTargetDir(plan agentPlan) (string, bool) {
	// First preference: a writable directory location explicitly for subagents / agents.
	for _, loc := range plan.locations {
		if !loc.Writable || loc.Kind != agents.LocationDirectory {
			continue
		}
		// Match purposeful locations like ~/.claude/agents, ~/.codex/agents, ~/.minimax/agents, ~/.config/opencode/agents
		purpose := strings.ToLower(loc.Purpose)
		if strings.Contains(purpose, "subagent") || strings.Contains(purpose, "custom agent") || strings.Contains(loc.Path, "/agents") {
			return loc.Path, true
		}
	}

	// Fallback for agents like Antigravity whose registry defines plugins or project .agents/agents
	// If root is available, check standard subagent directory conventions.
	if plan.root != "" {
		return filepath.Join(plan.root, "agents"), true
	}

	return "", false
}

// formatRoleFile generates the file content for a role according to the agent's expected format.
func formatRoleFile(agentID agents.AgentID, role capabilities.AgentProfile, nativeProviderRoleModels map[string]map[string]string, nativeRoleModels map[string]string) (filename string, content []byte) {
	expl := string(role.EffectiveExplanation())
	aud := string(role.EffectiveAudience())
	resolvedModel := config.ResolveProviderNativeModel(string(agentID), role.ID, nativeProviderRoleModels, nativeRoleModels)

	switch agentID {
	case agents.AgentCodex:
		filename = role.ID + ".toml"
		var buf bytes.Buffer
		buf.WriteString(fmt.Sprintf("name = %q\n", role.ID))
		buf.WriteString(fmt.Sprintf("description = %q\n", role.Description))
		buf.WriteString("developer_instructions = \"\"\"\n")
		if role.Description != "" {
			buf.WriteString(role.Description)
			buf.WriteString("\n\n")
		}
		buf.WriteString(fmt.Sprintf("Explanation: %s\n", expl))
		buf.WriteString(fmt.Sprintf("Audience: %s\n", aud))
		buf.WriteString("\"\"\"\n")
		return filename, buf.Bytes()

	default:
		// Markdown with YAML frontmatter for Claude, Antigravity, MCode, OpenCode
		filename = role.ID + ".md"
		var buf bytes.Buffer
		buf.WriteString("---\n")
		buf.WriteString(fmt.Sprintf("name: %s\n", role.ID))
		buf.WriteString(fmt.Sprintf("description: %s\n", role.Description))
		if resolvedModel != "" && resolvedModel != config.NativeTierInherit {
			buf.WriteString(fmt.Sprintf("model: %s\n", resolvedModel))
		}
		buf.WriteString("---\n\n")
		buf.WriteString(fmt.Sprintf("# %s\n\n", role.ID))
		if role.Description != "" {
			buf.WriteString(role.Description)
			buf.WriteString("\n\n")
		}
		buf.WriteString(fmt.Sprintf("Explanation: %s\n", expl))
		buf.WriteString(fmt.Sprintf("Audience: %s\n\n", aud))
		return filename, buf.Bytes()
	}
}

// publishRoles publishes the chosen roles for an agent.
func (s *Service) publishRoles(
	req Request,
	id agents.AgentID,
	targetDir string,
	hasTargetDir bool,
	allRoles []capabilities.AgentProfile,
	chosenRoleIDs []string,
	previous *agents.PublishedAgent,
	undo *undoList,
) ([]PublicationRole, []Skipped, error) {
	if !hasTargetDir {
		return nil, []Skipped{{
			Agent:  id,
			Reason: fmt.Sprintf("no writable agents directory found for agent %s", id),
		}}, nil
	}

	// Filter down to the targeted roles
	rolesToPublish := rolesOf(chosenRoleIDs, allRoles)
	if len(rolesToPublish) == 0 {
		return nil, nil, nil
	}
	if !filepath.IsAbs(targetDir) {
		if strings.TrimSpace(req.ProjectDir) == "" {
			return nil, nil, fmt.Errorf("project root is required for role destination %q", targetDir)
		}
		targetDir = filepath.Join(req.ProjectDir, targetDir)
	}

	// Index existing published roles from previous manifest run
	prevMap := make(map[string]agents.PublishedRole)
	if previous != nil {
		for _, r := range previous.Roles {
			prevMap[r.ID] = r
		}
	}

	var publications []PublicationRole
	var skipped []Skipped

	for _, role := range rolesToPublish {
		filename, body := formatRoleFile(id, role, req.NativeProviderRoleModels, req.NativeRoleModels)
		targetPath := filepath.Join(targetDir, filename)
		bodyDigest := digest(body)

		// Check if file already exists
		existing, err := os.ReadFile(targetPath)
		if err == nil {
			// File exists. Was it written by pandorx?
			prevRecord, wasPublished := prevMap[role.ID]
			currentDigest := digest(existing)
			if wasPublished {
				if currentDigest == bodyDigest {
					// Unchanged
					publications = append(publications, PublicationRole{
						Agent:   id,
						Role:    role.ID,
						Target:  targetPath,
						Action:  ActionUnchanged,
						Digest:  bodyDigest,
						Created: prevRecord.Created,
					})
					continue
				}
				// If modified outside pandorx
				if prevRecord.Digest != "" && prevRecord.Digest != currentDigest {
					skipped = append(skipped, Skipped{
						Agent:  id,
						Reason: fmt.Sprintf("the role file %s was modified outside pandorx", targetPath),
					})
					continue
				}
			} else {
				// File exists and was not in the manifest. Conflict!
				skipped = append(skipped, Skipped{
					Agent:  id,
					Reason: fmt.Sprintf("the role file %s already exists and is not pandorx's", targetPath),
				})
				continue
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("read role file %s: %w", targetPath, err)
		}

		if req.DryRun {
			publications = append(publications, PublicationRole{
				Agent:   id,
				Role:    role.ID,
				Target:  targetPath,
				Action:  ActionWritten,
				Digest:  bodyDigest,
				Created: true,
			})
			continue
		}

		// Ensure directory exists
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, nil, fmt.Errorf("create role directory %s: %w", targetDir, err)
		}

		if err := writeFileAtomic(targetPath, body); err != nil {
			return nil, nil, fmt.Errorf("write role file %s: %w", targetPath, err)
		}

		undo.add(func() error {
			return removeFile(targetPath)
		})

		publications = append(publications, PublicationRole{
			Agent:   id,
			Role:    role.ID,
			Target:  targetPath,
			Action:  ActionWritten,
			Digest:  bodyDigest,
			Created: true,
		})
	}

	return publications, skipped, nil
}

// removeRoles removes the roles published for an agent during revert.
func (s *Service) removeRoles(req Request, id agents.AgentID, roles []agents.PublishedRole) ([]Removal, error) {
	var removals []Removal
	for _, role := range roles {
		removal := Removal{
			Agent:  id,
			Role:   role.ID,
			Target: role.Target,
		}

		data, err := os.ReadFile(role.Target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				removal.Action = ActionKept
				removals = append(removals, removal)
				continue
			}
			return nil, fmt.Errorf("read role file %s: %w", role.Target, err)
		}

		// Check if file was modified outside pandorx
		if role.Digest != "" && digest(data) != role.Digest {
			removal.Action = ActionKept
			removals = append(removals, removal)
			continue
		}

		removal.Action = ActionRemoved
		if !req.DryRun {
			if err := os.Remove(role.Target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("remove role file %s: %w", role.Target, err)
			}
		}
		removals = append(removals, removal)
	}
	return removals, nil
}
