package apply_skills

import (
	"encoding/json"
	"errors"
	"fmt"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	fsadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
	"os"
	"path/filepath"
	"strings"
)

// removeLink removes the link of a published skill.
//
// A path that is not a link anymore is left alone: somebody put a file
// there, and it is not the link pandorx wrote.
func (s *Service) removeLink(req Request, id agents.AgentID, skill agents.PublishedSkill) (Removal, error) {
	removal := Removal{Agent: id, Skill: skill.ID, Target: skill.Target}

	info, err := os.Lstat(skill.Target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			removal.Action = ActionKept
			return removal, nil
		}
		return removal, fmt.Errorf("inspect the link %s: %w", skill.Target, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		removal.Action = ActionKept
		return removal, fmt.Errorf("the path %s is not a link anymore and it is left alone", skill.Target)
	}

	removal.Action = ActionRemoved
	if req.DryRun {
		return removal, nil
	}
	if err := os.Remove(skill.Target); err != nil {
		return removal, fmt.Errorf("remove the link %s: %w", skill.Target, err)
	}
	return removal, nil
}

// removeIndexEntry takes pandorx's entries out of the index of an agent.
//
// The entries of the person are kept, and a file that pandorx created and
// that has nothing else in it goes away with them.
func (s *Service) removeIndexEntry(req Request, id agents.AgentID, index *agents.IndexFile) (Removal, error) {
	removal := Removal{Agent: id, Target: index.Path}

	document, entries, existed, _, err := readIndex(index.Path)
	if err != nil {
		return removal, err
	}
	if !existed {
		removal.Action = ActionKept
		return removal, nil
	}

	kept := make([]json.RawMessage, 0, len(entries))
	for _, raw := range entries {
		var entry indexEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			kept = append(kept, raw)
			continue
		}
		if isOurs(entry, index.Entries) {
			continue
		}
		kept = append(kept, raw)
	}

	removal.Action = ActionRemoved
	if req.DryRun {
		return removal, nil
	}
	if len(kept) == 0 && index.Created {
		if err := os.Remove(index.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removal, fmt.Errorf("remove the index %s: %w", index.Path, err)
		}
		return removal, nil
	}
	if err := writeIndex(index.Path, document, kept); err != nil {
		return removal, fmt.Errorf("write the index %s: %w", index.Path, err)
	}
	return removal, nil
}

// removeCanonical removes the body of a published skill.
//
// A body that was already in the shared layer belongs to the person and
// stays, and a body somebody edited after pandorx wrote it stays too: the
// digest is what tells the two apart.
func (s *Service) removeCanonical(req Request, home string, record agents.CanonicalSkill) (Removal, error) {
	removal := Removal{Skill: record.ID, Target: record.Path}
	if !safeCanonicalSkillID(record.ID) {
		return removal, fmt.Errorf("the canonical path for %q is invalid", record.ID)
	}
	root := filepath.Join(home, filepath.FromSlash(canonicalDirName))
	expectedPath := filepath.Join(root, canonicalSkillDirName(record.ID), "SKILL.md")
	if filepath.Clean(record.Path) != filepath.Clean(expectedPath) {
		return removal, fmt.Errorf("the canonical path for %q is outside the shared layer", record.ID)
	}
	if err := assertNoSymlinkPath(home, filepath.Dir(record.Path)); err != nil {
		return removal, fmt.Errorf("the canonical directory for %q is unsafe: %w", record.ID, err)
	}
	if err := s.assertNotState(home, record.Path); err != nil {
		return removal, err
	}
	if record.BackupPath != "" {
		expected := backupPathForDigest(root, record.ID, record.BackupDigest)
		if expected == "" || filepath.Clean(record.BackupPath) != filepath.Clean(expected) {
			return removal, fmt.Errorf("the backup path for %q is invalid", record.ID)
		}
		if err := assertNoSymlinkPath(home, filepath.Dir(record.BackupPath)); err != nil {
			return removal, fmt.Errorf("the backup directory for %q is unsafe: %w", record.ID, err)
		}
		if err := s.assertNotState(home, record.BackupPath); err != nil {
			return removal, err
		}
		current, err := readCanonicalFile(record.Path)
		if err != nil {
			removal.Action = ActionKept
			return removal, fmt.Errorf("read the managed body %s: %w", record.Path, err)
		}
		if digest(current) == record.BackupDigest {
			removal.Action = ActionRestored
			return removal, nil
		}
		if record.Digest == "" || digest(current) != record.Digest {
			removal.Action = ActionKept
			return removal, fmt.Errorf("the body at %s was changed outside pandorx and is left alone", record.Path)
		}
		info, err := os.Lstat(record.BackupPath)
		if err != nil {
			return removal, fmt.Errorf("inspect the backup %s: %w", record.BackupPath, err)
		}
		if !info.Mode().IsRegular() {
			return removal, fmt.Errorf("the backup %s is not a regular file", record.BackupPath)
		}
		backup, err := os.ReadFile(record.BackupPath)
		if err != nil {
			return removal, fmt.Errorf("read the backup %s: %w", record.BackupPath, err)
		}
		if digest(backup) != record.BackupDigest {
			return removal, fmt.Errorf("the backup %s does not match its recorded digest", record.BackupPath)
		}
		removal.Action = ActionRestored
		if req.DryRun {
			return removal, nil
		}
		if err := writeFileAtomic(record.Path, backup); err != nil {
			return removal, fmt.Errorf("restore the body %s from its backup: %w", record.Path, err)
		}
		return removal, removePandorxReferences(home, record)
	}

	if !record.Created {
		removal.Action = ActionKept
		return removal, nil
	}
	content, err := readCanonicalFile(record.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			removal.Action = ActionKept
			return removal, nil
		}
		removal.Action = ActionKept
		return removal, fmt.Errorf("read the body %s: %w", record.Path, err)
	}
	if record.Digest != "" && record.Digest != digest(content) {
		removal.Action = ActionKept
		return removal, fmt.Errorf("the body at %s was changed outside pandorx and it is left alone", record.Path)
	}

	removal.Action = ActionRemoved
	if req.DryRun {
		return removal, nil
	}
	if err := removePandorxReferences(home, record); err != nil {
		return removal, err
	}
	if err := removeFile(record.Path); err != nil {
		return removal, fmt.Errorf("remove the body %s: %w", record.Path, err)
	}
	return removal, nil
}

func readCanonicalFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("the path is not a regular file")
	}
	return os.ReadFile(path)
}

// isOurs says whether an entry of an index file is one pandorx wrote.
func isOurs(entry indexEntry, ours []agents.IndexEntry) bool {
	for _, candidate := range ours {
		if candidate.Path != entry.Path {
			continue
		}
		if sameStrings(candidate.IncludeOnly, entry.IncludeOnly) {
			return true
		}
	}
	return false
}

// removeMCPServers takes the MCP entries pandorx published out of the agent's
// MCP config files. Only the recorded servers go away; every other entry and
// key the person owns stays.
func (s *Service) removeMCPServers(req Request, id agents.AgentID, record agents.PublishedAgent, undo *undoList) ([]Removal, []Skipped, error) {
	mech, ok := mechanisms[id]
	if !ok || mech.mcpConfigFile == "" {
		return nil, nil, fmt.Errorf("the apply does not know the MCP format of %q", id)
	}
	// The servers of one agent share one target file per scope: the file of
	// the machine and the file of the project are two files, and each one
	// is emptied apart.
	groups := map[string][]agents.PublishedMCPServer{}
	var targets []string
	for _, server := range record.MCPServers {
		if _, seen := groups[server.Target]; !seen {
			targets = append(targets, server.Target)
		}
		groups[server.Target] = append(groups[server.Target], server)
	}

	var removals []Removal
	var skipped []Skipped
	for _, target := range targets {
		removed, missed, err := s.removeMCPServersFrom(req, id, mech.mcpFormat, target, groups[target], undo)
		if err != nil {
			return nil, nil, err
		}
		removals = append(removals, removed...)
		skipped = append(skipped, missed...)
	}
	return removals, skipped, nil
}

// removeMCPServersFrom takes the recorded entries out of one file.
func (s *Service) removeMCPServersFrom(req Request, id agents.AgentID, format mcpFormat, target string, entries []agents.PublishedMCPServer, undo *undoList) ([]Removal, []Skipped, error) {
	if len(entries) == 0 {
		return nil, nil, nil
	}
	created := entries[0].Created
	var removals []Removal
	var skipped []Skipped
	data, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			for _, server := range entries {
				removals = append(removals, Removal{Agent: id, Skill: server.ID, Target: target, Action: ActionRemoved})
			}
			return removals, nil, nil
		}
		return nil, nil, fmt.Errorf("read the MCP file %s: %w", target, err)
	}
	inspect, err := inspectMCPEntries(format, data)
	if err != nil {
		return nil, nil, fmt.Errorf("the MCP file %s does not parse: %w", target, err)
	}
	var removeIDs []string
	for _, server := range entries {
		current, exists := inspect(server.ID)
		if !exists {
			removals = append(removals, Removal{Agent: id, Skill: server.ID, Target: target, Action: ActionRemoved})
			continue
		}
		if server.Digest == "" || current != server.Digest {
			reason := fmt.Sprintf("MCP server %q in %s was edited after publication and was left alone", server.ID, target)
			removals = append(removals, Removal{Agent: id, Skill: server.ID, Target: target, Action: ActionKept})
			skipped = append(skipped, Skipped{Agent: id, Skill: server.ID, Reason: reason})
			continue
		}
		removeIDs = append(removeIDs, server.ID)
		removals = append(removals, Removal{Agent: id, Skill: server.ID, Target: target, Action: ActionRemoved})
	}
	if req.DryRun || len(removeIDs) == 0 {
		return removals, skipped, nil
	}
	if undo != nil {
		captured := append([]byte(nil), data...)
		path := target
		undo.add(func() error { return writeFileAtomic(path, captured) })
	}

	switch format {
	case mcpFormatJSONServers:
		var existingMap map[string]any
		if err := json.Unmarshal(data, &existingMap); err != nil {
			return nil, nil, fmt.Errorf("the MCP file %s does not parse: %w", target, err)
		}
		if published, ok := existingMap["mcpServers"].(map[string]any); ok {
			for _, serverID := range removeIDs {
				delete(published, serverID)
			}
			if len(published) == 0 {
				delete(existingMap, "mcpServers")
			}
		}
		if len(existingMap) == 0 && created {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, fmt.Errorf("remove the MCP file %s: %w", target, err)
			}
			return removals, skipped, nil
		}
		encoded, err := json.MarshalIndent(existingMap, "", "  ")
		if err != nil {
			return nil, nil, fmt.Errorf("encode %s: %w", target, err)
		}
		if err := writeFileAtomic(target, append(encoded, '\n')); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", target, err)
		}
	case mcpFormatJSONMCP:
		var existingMap map[string]any
		if err := json.Unmarshal(data, &existingMap); err != nil {
			return nil, nil, fmt.Errorf("the MCP file %s does not parse: %w", target, err)
		}
		if mcp, ok := existingMap["mcp"].(map[string]any); ok {
			for _, serverID := range removeIDs {
				delete(mcp, serverID)
			}
			if len(mcp) == 0 {
				delete(existingMap, "mcp")
			}
		}
		if len(existingMap) == 0 && created {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, fmt.Errorf("remove the MCP file %s: %w", target, err)
			}
			return removals, skipped, nil
		}
		encoded, err := json.MarshalIndent(existingMap, "", "  ")
		if err != nil {
			return nil, nil, fmt.Errorf("encode %s: %w", target, err)
		}
		if err := writeFileAtomic(target, append(encoded, '\n')); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", target, err)
		}
	case mcpFormatCodexTOML:
		writer := &fsadapter.CodexTOMLMCPWriter{}
		for _, serverID := range removeIDs {
			if err := writer.Remove(target, serverID); err != nil {
				return nil, nil, fmt.Errorf("remove the MCP section %s in %s: %w", serverID, target, err)
			}
		}
		rest, err := os.ReadFile(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return removals, skipped, nil
			}
			return nil, nil, fmt.Errorf("read the MCP file %s: %w", target, err)
		}
		if created && strings.TrimSpace(string(rest)) == "" {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, fmt.Errorf("remove the MCP file %s: %w", target, err)
			}
		}
	default:
		return nil, nil, fmt.Errorf("the apply does not know the MCP format %q", format)
	}
	return removals, skipped, nil
}
