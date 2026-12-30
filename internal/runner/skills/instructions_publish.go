package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// instructionsTarget describes where operating instructions are written for an agent.
type instructionsTarget struct {
	path     string
	isBlock  bool
	startTag string
	endTag   string
	agentID  agents.AgentID
}

// resolveInstructionsTargets returns the instructions targets applicable for the agent.
func (s *Service) resolveInstructionsTargets(req Request, id agents.AgentID, plan agentPlan, hasPandorxMCP bool) []instructionsTarget {
	var targets []instructionsTarget
	home := plan.home

	switch id {
	case agents.AgentAntigravity:
		// Antigravity MCP instructions: ~/.gemini/antigravity-cli/mcp/pandorx/instructions.md
		if hasPandorxMCP {
			mcpPandorxDir := filepath.Join(home, ".gemini", "antigravity-cli", "mcp", "pandorx")
			// Only publish if antigravity-cli directory or mcp directory exists/is configured
			if _, err := os.Stat(filepath.Join(home, ".gemini", "antigravity-cli")); err == nil {
				targets = append(targets, instructionsTarget{
					path:    filepath.Join(mcpPandorxDir, "instructions.md"),
					isBlock: false,
					agentID: id,
				})
			}
		}
		// Antigravity global rules: ~/.gemini/config/GEMINI.md
		geminiConfigDir := filepath.Join(home, ".gemini", "config")
		if _, err := os.Stat(filepath.Join(home, ".gemini")); err == nil {
			targets = append(targets, instructionsTarget{
				path:     filepath.Join(geminiConfigDir, "GEMINI.md"),
				isBlock:  true,
				startTag: "<!-- pandorx:instructions:start -->",
				endTag:   "<!-- pandorx:instructions:end -->",
				agentID:  id,
			})
		}
	case agents.AgentClaude:
		// Claude user instructions: ~/.claude/CLAUDE.md
		claudeDir := filepath.Join(home, ".claude")
		if _, err := os.Stat(claudeDir); err == nil {
			targets = append(targets, instructionsTarget{
				path:     filepath.Join(claudeDir, "CLAUDE.md"),
				isBlock:  true,
				startTag: "<!-- pandorx:instructions:start -->",
				endTag:   "<!-- pandorx:instructions:end -->",
				agentID:  id,
			})
		}
	case agents.AgentCodex:
		// Codex global instructions: ~/.codex/AGENTS.md
		codexDir := filepath.Join(home, ".codex")
		if _, err := os.Stat(codexDir); err == nil {
			targets = append(targets, instructionsTarget{
				path:     filepath.Join(codexDir, "AGENTS.md"),
				isBlock:  true,
				startTag: "<!-- pandorx:instructions:start -->",
				endTag:   "<!-- pandorx:instructions:end -->",
				agentID:  id,
			})
		}
	case agents.AgentJunie:
		// Junie guidelines: ~/.junie/guidelines.md
		junieDir := filepath.Join(home, ".junie")
		if _, err := os.Stat(junieDir); err == nil {
			targets = append(targets, instructionsTarget{
				path:     filepath.Join(junieDir, "guidelines.md"),
				isBlock:  true,
				startTag: "<!-- pandorx:instructions:start -->",
				endTag:   "<!-- pandorx:instructions:end -->",
				agentID:  id,
			})
		}
	case agents.AgentOpenCode:
		// OpenCode global instructions: <config root>/AGENTS.md
		// (the root honors OPENCODE_CONFIG_DIR through the registry).
		if _, err := os.Stat(plan.root); err == nil {
			targets = append(targets, instructionsTarget{
				path:     filepath.Join(plan.root, "AGENTS.md"),
				isBlock:  true,
				startTag: "<!-- pandorx:instructions:start -->",
				endTag:   "<!-- pandorx:instructions:end -->",
				agentID:  id,
			})
		}
	}

	return targets
}

// publishOperatingInstructions writes the standard Pandorx operating instructions for an agent.
func (s *Service) publishOperatingInstructions(
	req Request,
	id agents.AgentID,
	plan agentPlan,
	serverIDs []string,
	undo *undoList,
) error {
	hasPandorx := false
	for _, sid := range serverIDs {
		if sid == "pandorx" {
			hasPandorx = true
			break
		}
	}

	targets := s.resolveInstructionsTargets(req, id, plan, hasPandorx)
	body := capabilities.OperatingInstructionsBody()
	if len(body) == 0 {
		return nil
	}
	if section := config.RenderNativeRoleModelsSectionForProvider(string(id), req.NativeProviderRoleModels, req.NativeRoleModels); section != "" {
		trimmed := strings.TrimRight(string(body), "\n")
		body = []byte(trimmed + "\n\n" + strings.TrimSpace(section))
	}

	for _, target := range targets {
		if req.DryRun {
			continue
		}
		if target.isBlock {
			if err := s.injectInstructionsBlock(target, body, undo); err != nil {
				return err
			}
		} else {
			if err := s.writeInstructionsFile(target, body, undo); err != nil {
				return err
			}
		}
	}
	if id == agents.AgentCodex && !req.DryRun {
		if err := s.ensureCodexSandboxWritableRoot(plan, undo); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ensureCodexSandboxWritableRoot(plan agentPlan, undo *undoList) error {
	if _, err := os.Stat(plan.root); err != nil {
		return nil
	}
	storageRoot := strings.TrimSpace(os.Getenv("PANDORX_HOME"))
	if storageRoot == "" {
		storageRoot = filepath.Join(plan.home, ".pandorx")
	}
	configPath := filepath.Join(plan.root, "config.toml")
	existing, existed, err := readFileIfExists(configPath)
	if err != nil {
		return fmt.Errorf("read codex config %s: %w", configPath, err)
	}
	changed, err := (&CodexTOMLMCPWriter{}).EnsureSandboxWritableRoot(configPath, storageRoot)
	if err != nil {
		return fmt.Errorf("update codex sandbox writable_roots in %s: %w", configPath, err)
	}
	if changed {
		if existed {
			undo.add(func() error { return writeFileAtomicFS(configPath, existing) })
		} else {
			undo.add(func() error { return os.Remove(configPath) })
		}
	}
	return nil
}

func (s *Service) writeInstructionsFile(target instructionsTarget, body []byte, undo *undoList) error {
	dir := filepath.Dir(target.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory for instructions %s: %w", target.path, err)
	}

	existing, err := os.ReadFile(target.path)
	existed := err == nil

	if err := writeFileAtomic(target.path, body); err != nil {
		return fmt.Errorf("write instructions to %s: %w", target.path, err)
	}

	if existed {
		undo.add(func() error {
			return writeFileAtomic(target.path, existing)
		})
	} else {
		undo.add(func() error {
			return os.Remove(target.path)
		})
	}
	return nil
}

func (s *Service) injectInstructionsBlock(target instructionsTarget, body []byte, undo *undoList) error {
	dir := filepath.Dir(target.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory for instructions block %s: %w", target.path, err)
	}

	existing, err := os.ReadFile(target.path)
	existed := err == nil
	existingStr := ""
	if existed {
		existingStr = string(existing)
	}

	blockContent := fmt.Sprintf("\n%s\n%s\n%s\n", target.startTag, string(body), target.endTag)
	var newContent string

	startIdx := strings.Index(existingStr, target.startTag)
	endIdx := strings.Index(existingStr, target.endTag)

	if startIdx != -1 && endIdx != -1 && endIdx > startIdx {
		// Replace existing managed block
		newContent = existingStr[:startIdx] + target.startTag + "\n" + string(body) + "\n" + target.endTag + existingStr[endIdx+len(target.endTag):]
	} else {
		// Append managed block
		if existed && len(strings.TrimSpace(existingStr)) > 0 {
			newContent = existingStr + "\n" + blockContent
		} else {
			newContent = strings.TrimPrefix(blockContent, "\n")
		}
	}

	if err := writeFileAtomic(target.path, []byte(newContent)); err != nil {
		return fmt.Errorf("write instructions block to %s: %w", target.path, err)
	}

	if existed {
		undo.add(func() error {
			return writeFileAtomic(target.path, existing)
		})
	} else {
		undo.add(func() error {
			return os.Remove(target.path)
		})
	}
	return nil
}
