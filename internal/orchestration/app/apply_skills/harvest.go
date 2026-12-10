package apply_skills

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// SkillRegistrar defines the contract for reading and writing skills
// from an external catalog or registry.
type SkillRegistrar interface {
	// ListSkills returns the skills the catalog/registry holds.
	ListSkills(ctx context.Context) ([]governance.Skill, error)
	// RegisterSkill registers a new skill in the catalog/registry.
	RegisterSkill(ctx context.Context, skill governance.Skill) error
	// UpdateSkill updates an existing skill in the catalog/registry.
	UpdateSkill(ctx context.Context, skill governance.Skill) error
}

// HarvestRequest is what the person asks the harvest to do.
type HarvestRequest struct {
	// DryRun reports what would happen without writing anything.
	DryRun bool

	// Only is an optional allow-list of skill ids. Empty means every skill.
	Only []string
}

// HarvestedSkill is one skill that was harvested from a user directory.
type HarvestedSkill struct {
	// ID is the identifier of the skill (the directory name).
	ID string
	// FromAgent is the agent this skill was found under, if any.
	FromAgent agents.AgentID
	// SourcePath is the original directory where the skill was found.
	SourcePath string
	// CanonicalPath is the path where the skill was copied/linked in the canonical layer.
	CanonicalPath string
	// Action says what happened: "centralized", "symlinked" or
	// "already_symlinked"; a dry-run says "would_centralize".
	Action string
	// Existed says the canonical copy was already there before this run.
	Existed bool
}

// HarvestReport is what the harvest did, or what it would do.
type HarvestReport struct {
	// Centralized is the list of skills that were centralized into ~/.agents/skills.
	Centralized []HarvestedSkill

	// Skipped is what was not harvested, and why.
	Skipped []Skipped

	// DryRun says the report is a plan and not a fact.
	DryRun bool
}

// normalizeName edits only the name line in SKILL.md frontmatter.
// It returns the modified content byte-for-byte preserving everything else.
// It operates only on the canonical copy, never the source.
func normalizeName(content []byte, id string) []byte {
	// Check if content starts with frontmatter
	if !strings.HasPrefix(string(content), "---\n") {
		return content
	}

	// Find the end of frontmatter: "\n---"
	rest := string(content)[4:] // skip leading "---\n"
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return content
	}

	frontmatter := rest[:idx]
	body := rest[idx+5:] // skip "\n---"

	// Parse frontmatter lines, find and replace name line
	var newFrontmatter strings.Builder
	for _, line := range strings.Split(frontmatter, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			if key == "name" {
				newFrontmatter.WriteString(fmt.Sprintf("name: %s\n", id))
			} else {
				newFrontmatter.WriteString(line + "\n")
			}
		} else {
			newFrontmatter.WriteString(line + "\n")
		}
	}

	// Reconstruct: normalized frontmatter + "\n---" + body
	result := make([]byte, 0, len(newFrontmatter.String())+len(body)+5)
	result = append(result, "---\n"...)
	result = append(result, []byte(newFrontmatter.String())...)
	result = append(result, "\n---"...)
	result = append(result, body...)
	return result
}

// harvestOneSkill harvests a single skill from a directory.
// It returns the harvested skill and whether it was skipped.
func harvestOneSkill(dir string, id string, home string, req HarvestRequest) (HarvestedSkill, bool, string) {
	skillDir := filepath.Join(dir, id)
	skillMD := filepath.Join(skillDir, "SKILL.md")
	_, canonicalErr := os.Stat(filepath.Join(home, ".agents", "skills", id, "SKILL.md"))
	existed := canonicalErr == nil

	// Check if SKILL.md exists; if not, skip silently.
	if _, err := os.Stat(skillMD); os.IsNotExist(err) {
		return HarvestedSkill{}, true, ""
	}

	// Read and parse frontmatter: --- key: value ---
	content, err := os.ReadFile(skillMD)
	if err != nil {
		return HarvestedSkill{}, true, ""
	}

	var desc, name string
	rest := string(content)
	if strings.HasPrefix(rest, "---\n") {
		rest = rest[4:]
		if idx := strings.Index(rest, "\n---"); idx >= 0 {
			frontmatter := rest[:idx]
			rest = rest[idx+5:]
			for _, line := range strings.Split(frontmatter, "\n") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					key := strings.TrimSpace(parts[0])
					val := strings.TrimSpace(parts[1])
					switch key {
					case "name":
						name = val
					case "description":
						desc = val
					}
				}
			}
		}
	}

	// If name is missing or differs from id, normalize/accept id as the skill ID.
	// Normalize name in the canonical copy only, never in the source.
	if name == "" || name != id {
		if name != id && desc != "" {
			// Write updated frontmatter preserving the full body in the canonical copy only.
			canonicalDir := filepath.Join(home, ".agents", "skills", id)
			canonicalMD := filepath.Join(canonicalDir, "SKILL.md")

			if !req.DryRun {
				if err := os.MkdirAll(canonicalDir, 0o755); err != nil {
					return HarvestedSkill{}, true, ""
				}
				if _, err := os.Stat(canonicalMD); os.IsNotExist(err) {
					// Copy the entire skill directory recursively preserving structure
					if err := copyDirRecursive(skillDir, canonicalDir); err != nil {
						return HarvestedSkill{}, true, ""
					}
				}
				// Now normalize only the name line in the canonical copy,
				// preserving the full body byte by byte.
				if _, err := os.Stat(canonicalMD); !os.IsNotExist(err) {
					ccontent, err := os.ReadFile(canonicalMD)
					if err != nil {
						return HarvestedSkill{}, true, ""
					}
					normalized := normalizeName(ccontent, id)
					if err := os.WriteFile(canonicalMD, normalized, 0o644); err != nil {
						return HarvestedSkill{}, true, ""
					}
				}
			}
		}
		// Use id as the skill name if name was missing or different.
		if name == "" {
			name = id
		}
	}

	// Determine the canonical path: ~/.agents/skills/<id>/SKILL.md
	canonicalDir := filepath.Join(home, ".agents", "skills", id)
	canonicalMD := filepath.Join(canonicalDir, "SKILL.md")
	canonicalSourcePath := filepath.Join(".agents/skills", id, "SKILL.md")

	// Ensure the canonical directory exists.
	if !req.DryRun {
		if err := os.MkdirAll(canonicalDir, 0o755); err != nil {
			return HarvestedSkill{}, true, ""
		}
	}

	// If the canonical SKILL.md does not exist yet, copy the file AND subdirectories recursively.
	if _, err := os.Stat(canonicalMD); os.IsNotExist(err) {
		if !req.DryRun {
			// Copy the entire skill directory recursively preserving structure
			if err := copyDirRecursive(skillDir, canonicalDir); err != nil {
				return HarvestedSkill{}, true, ""
			}
		}
	}

	// Determine the action.
	action := "centralized"
	if req.DryRun {
		action = "would_centralize"
	}

	return HarvestedSkill{
		ID:            id,
		FromAgent:     agents.AgentID(""), // will be set by the caller
		SourcePath:    skillDir,
		CanonicalPath: canonicalSourcePath,
		Action:        action,
		Existed:       existed,
	}, false, desc
}

// copyDirRecursive copies a directory recursively, preserving all files and subdirectories.
func copyDirRecursive(src, dst string) error {
	// Create destination directory
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}

	// Read source directory entries
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		// If it's a directory, recurse
		if entry.IsDir() {
			if err := copyDirRecursive(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			// Copy file
			content, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			if err := os.WriteFile(dstPath, content, 0o644); err != nil {
				return err
			}
		}
	}

	return nil
}

// inferAgentID infers the AgentID from a skill directory path.
func inferAgentID(dir string) agents.AgentID {
	switch {
	case strings.HasPrefix(dir, ".claude"):
		return agents.AgentClaude
	case strings.HasPrefix(dir, ".codex"):
		return agents.AgentCodex
	case strings.HasPrefix(dir, ".gemini"):
		return agents.AgentAntigravity
	case strings.HasPrefix(dir, ".minimax"):
		return agents.AgentMCode
	case strings.HasPrefix(dir, ".config/opencode"):
		return agents.AgentOpenCode
	case strings.HasPrefix(dir, ".junie"):
		return agents.AgentJunie
	default:
		return agents.AgentID("")
	}
}

// Harvest scans user skill directories, centralizes skills into the canonical
// layer, and returns a report. It uses a SkillRegistrar to upsert skills.
func (s *Service) Harvest(ctx context.Context, registrar SkillRegistrar, req HarvestRequest) (*HarvestReport, error) {
	m, exists, err := s.manifest.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the manifest: %w", err)
	}
	// If manifest does not exist, continue (not an error)
	_ = m
	_ = exists

	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	report := &HarvestReport{DryRun: req.DryRun}

	// Skill directories to scan, in order of preference.
	// Map each scanned directory to its AgentID.
	skillDirs := []struct {
		dir     string
		agentID agents.AgentID
	}{
		{filepath.Join(home, ".agents", "skills"), ""}, // user skills (no specific agent)
		{filepath.Join(home, ".claude", "skills"), agents.AgentClaude},
		{filepath.Join(home, ".codex", "skills"), agents.AgentCodex},
		{filepath.Join(home, ".gemini", "config", "skills"), agents.AgentAntigravity},
		{filepath.Join(home, ".gemini", "skills"), agents.AgentAntigravity},
		{filepath.Join(home, ".minimax", "skills"), agents.AgentMCode},
		{filepath.Join(home, ".config", "opencode", "skills"), agents.AgentOpenCode},
		{filepath.Join(home, ".junie", "skills"), agents.AgentJunie},
	}

	// List skills from registrar once before scanning directories
	skillsFromRegistrar, err := registrar.ListSkills(ctx)
	if err != nil {
		return nil, fmt.Errorf("list skills from registrar: %w", err)
	}

	// Track which skills were centralized.
	var centralized []HarvestedSkill

	allow := make(map[string]bool, len(req.Only))
	for _, id := range req.Only {
		allow[id] = true
	}

	// Scan each directory.
	for _, sd := range skillDirs {
		dir := sd.dir
		agentID := sd.agentID

		entries, err := os.ReadDir(dir)
		if err != nil {
			// Directory may not exist; skip silently.
			continue
		}
		for _, entry := range entries {
			// Skip entries starting with _ or . or anything that is not a
			// directory or a symlink to one.
			if strings.HasPrefix(entry.Name(), "_") || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			entryPath := filepath.Join(dir, entry.Name())
			isDir := entry.IsDir()
			isSymlink := entry.Type()&os.ModeSymlink != 0
			if !isDir && !isSymlink {
				continue
			}
			if isSymlink {
				info, err := os.Stat(entryPath)
				if err != nil {
					report.Skipped = append(report.Skipped, Skipped{
						Agent:  agentID,
						Skill:  entry.Name(),
						Reason: fmt.Sprintf("broken symlink %s: %v", entryPath, err),
					})
					continue
				}
				if !info.IsDir() {
					continue
				}
			}

			id := entry.Name()
			if len(allow) > 0 && !allow[id] {
				continue
			}

			canonicalDir := filepath.Join(home, ".agents", "skills", id)
			skillDirPath := filepath.Join(dir, id)
			if isSymlink {
				target, readErr := os.Readlink(skillDirPath)
				if readErr != nil {
					report.Skipped = append(report.Skipped, Skipped{
						Agent:  agentID,
						Skill:  id,
						Reason: fmt.Sprintf("could not read the link %s: %v", skillDirPath, readErr),
					})
					continue
				}
				resolved := target
				if !filepath.IsAbs(resolved) {
					resolved = filepath.Join(filepath.Dir(skillDirPath), resolved)
				}
				resolved = filepath.Clean(resolved)
				if resolved == filepath.Clean(canonicalDir) {
					centralized = append(centralized, HarvestedSkill{
						ID:            id,
						FromAgent:     agentID,
						SourcePath:    skillDirPath,
						CanonicalPath: filepath.Join(".agents", "skills", id, "SKILL.md"),
						Action:        "already_symlinked",
						Existed:       true,
					})
					continue
				}
				report.Skipped = append(report.Skipped, Skipped{
					Agent:  agentID,
					Skill:  id,
					Reason: fmt.Sprintf("the skill %s is linked to %q", id, resolved),
				})
				continue
			}

			// Harvest the skill.
			hs, skipped, desc := harvestOneSkill(dir, id, home, req)
			if skipped {
				continue
			}
			// Map to the correct AgentID based on the directory
			if agentID == "" {
				// Try to infer from directory path
				hs.FromAgent = inferAgentID(dir)
			} else {
				hs.FromAgent = agentID
			}

			if req.DryRun {
				centralized = append(centralized, hs)
				continue
			}

			// Upsert into the registrar using the parsed frontmatter description (not hs.Action).
			found := false
			for _, sk := range skillsFromRegistrar {
				if sk.ID == id {
					found = true
					// Update existing skill with description from frontmatter
					if err := registrar.UpdateSkill(ctx, governance.Skill{
						ID:          id,
						Version:     "1.0.0",
						Description: desc,
						Source:      "local:~/.agents/skills/" + id,
						Path:        "~/.agents/skills/" + id + "/SKILL.md",
					}); err != nil {
						return nil, fmt.Errorf("update skill %s: %w", id, err)
					}
					break
				}
			}
			if !found {
				if err := registrar.RegisterSkill(ctx, governance.Skill{
					ID:          id,
					Version:     "1.0.0",
					Description: desc,
					Source:      "local:~/.agents/skills/" + id,
					Path:        "~/.agents/skills/" + id + "/SKILL.md",
				}); err != nil {
					return nil, fmt.Errorf("register skill %s: %w", id, err)
				}
			}

			// If the scanned directory belongs to a symlink-mechanism agent
			// (claude or opencode), is NOT already a symlink, and the canonical
			// SKILL.md exists, replace the physical directory with a relative symlink.
			// For claude and opencode physical skill directories, use relative symlink
			// filepath.Rel(dir, canonicalDir) pointing to ~/.agents/skills/<id>.
			isSymlinkMechanism := false
			if agentID == agents.AgentClaude || agentID == agents.AgentOpenCode || agentID == agents.AgentJunie {
				isSymlinkMechanism = true
			}

			if isSymlinkMechanism && !req.DryRun {
				// Check the skill directory path, not SKILL.md
				skillDirPath := filepath.Join(dir, id)
				info, err := os.Lstat(skillDirPath)
				if err != nil {
					// Lstat failed: report in Skipped, don't act
					report.Skipped = append(report.Skipped, Skipped{
						Agent:  agentID,
						Skill:  id,
						Reason: fmt.Sprintf("could not lstat skill %s: %v", id, err),
					})
				} else if info.Mode()&os.ModeSymlink != 0 {
					// Already a symlink: keep as-is, report as already_symlinked
					hs.Action = "already_symlinked"
					centralized = append(centralized, hs)
				} else {
					// Not a symlink (physical directory): replace with relative symlink
					canonicalRel, relErr := filepath.Rel(dir, canonicalDir)
					if relErr != nil {
						report.Skipped = append(report.Skipped, Skipped{
							Agent:  agentID,
							Skill:  id,
							Reason: fmt.Sprintf("could not compute relative path for skill %s: %v", id, relErr),
						})
					} else {
						if _, statErr := os.Stat(filepath.Join(canonicalDir, "SKILL.md")); statErr != nil {
							report.Skipped = append(report.Skipped, Skipped{
								Agent:  agentID,
								Skill:  id,
								Reason: fmt.Sprintf("canonical SKILL.md of %s is missing; kept the original directory", id),
							})
							continue
						}
						// Remove the existing directory/file first
						os.RemoveAll(skillDirPath)
						if err := os.Symlink(canonicalRel, skillDirPath); err != nil {
							report.Skipped = append(report.Skipped, Skipped{
								Agent:  agentID,
								Skill:  id,
								Reason: fmt.Sprintf("could not create symlink for skill %s: %v", id, err),
							})
						} else {
							hs.Action = "symlinked"
							centralized = append(centralized, hs)
						}
					}
				}
			} else {
				centralized = append(centralized, hs)
			}
		}
	}

	report.Centralized = centralized
	return report, nil
}
