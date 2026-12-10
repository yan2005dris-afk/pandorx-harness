package apply_skills

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	fsadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
)

// antigravityMCPConfig represents the JSON schema of Antigravity's mcp_config.json
// antigravityMCPConfig retained for test compatibility.
type antigravityMCPConfig struct {
	MCPServers map[string]mcpServerEntry `json:"mcpServers"`
}

type antigravityMCPEntry = mcpServerEntry

type mcpServerEntry struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`
	Type    string            `json:"type,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// mcpTarget is where one MCP server is published: the file, the format the
// agent expects in it, and the scope the file belongs to.
type mcpTarget struct {
	// Path is the file the entry is written in.
	Path string

	// Format is the format the agent expects in that file.
	Format mcpFormat

	// Scope says whether the file belongs to the machine or to the project.
	Scope Scope

	// Project is the root of the project the file belongs to. It is empty
	// in the scope of the machine.
	Project string
}

// publishMCPServers publishes the chosen MCP servers into the MCP config
// files of the agent, one file per scope.
//
// The scope of the machine is the file of the agent in the home of the
// person. The scope of the project is the file of the agent in the project:
// the one the client reads with the context of the project, so the server it
// starts is started with the working directory of the project.
func (s *Service) publishMCPServers(req Request, agentID agents.AgentID, plan agentPlan, servers []governance.MCPServer, serverIDs []string, undo *undoList) ([]PublicationMCP, []Skipped, error) {
	if len(serverIDs) == 0 {
		return nil, nil, nil
	}

	targets, skipped := s.mcpTargets(req, plan)
	var pubs []PublicationMCP
	for _, target := range targets {
		published, err := s.publishMCPServersIn(req, agentID, plan, target, servers, serverIDs, undo)
		if err != nil {
			return nil, skipped, err
		}
		pubs = append(pubs, published...)
	}
	return pubs, skipped, nil
}

// mcpTargets returns the files the MCP servers are published in, and the
// scopes that were asked for and could not be served.
func (s *Service) mcpTargets(req Request, plan agentPlan) ([]mcpTarget, []Skipped) {
	scopes := req.Scopes
	if len(scopes) == 0 {
		scopes = []Scope{ScopeMachine}
	}

	var targets []mcpTarget
	var skipped []Skipped
	for _, scope := range scopes {
		switch scope {
		case ScopeMachine:
			if plan.mechanism.mcpConfigFile == "" {
				skipped = append(skipped, Skipped{
					Agent:  plan.id,
					Reason: "the agent has no MCP file in the scope of the machine",
				})
				continue
			}
			targets = append(targets, mcpTarget{
				Path:   filepath.Join(plan.home, filepath.FromSlash(plan.mechanism.mcpConfigFile)),
				Format: plan.mechanism.mcpFormat,
				Scope:  ScopeMachine,
			})
			if plan.id == agents.AgentClaude {
				// Check for Claude Desktop configuration file across platforms
				desktopCandidates := []string{
					filepath.Join(plan.home, "Library", "Application Support", "Claude", "claude_desktop_config.json"),
					filepath.Join(plan.home, "AppData", "Roaming", "Claude", "claude_desktop_config.json"),
					filepath.Join(plan.home, ".config", "Claude", "claude_desktop_config.json"),
				}
				for _, candidate := range desktopCandidates {
					dir := filepath.Dir(candidate)
					if _, err := os.Stat(dir); err == nil {
						targets = append(targets, mcpTarget{
							Path:   candidate,
							Format: mcpFormatJSONServers,
							Scope:  ScopeMachine,
						})
						break
					}
				}
			}
		case ScopeProject:
			if plan.mechanism.mcpProjectConfigFile == "" {
				skipped = append(skipped, Skipped{
					Agent:  plan.id,
					Reason: "the agent has no MCP file in the scope of the project",
				})
				continue
			}
			if strings.TrimSpace(req.ProjectDir) == "" {
				skipped = append(skipped, Skipped{
					Agent:  plan.id,
					Reason: "the scope of the project needs a project directory",
				})
				continue
			}
			targets = append(targets, mcpTarget{
				Path:    filepath.Join(req.ProjectDir, filepath.FromSlash(plan.mechanism.mcpProjectConfigFile)),
				Format:  plan.mechanism.mcpFormat,
				Scope:   ScopeProject,
				Project: req.ProjectDir,
			})
		default:
			skipped = append(skipped, Skipped{
				Agent:  plan.id,
				Reason: "the scope " + string(scope) + " is not known",
			})
		}
	}
	return targets, skipped
}

// publishMCPServersIn publishes the chosen MCP servers in one file, in the
// format the agent expects in it.
func (s *Service) publishMCPServersIn(req Request, agentID agents.AgentID, plan agentPlan, target mcpTarget, servers []governance.MCPServer, serverIDs []string, undo *undoList) ([]PublicationMCP, error) {
	switch target.Format {
	case mcpFormatJSONServers:
		return s.publishMCPServersJSONServers(req, agentID, plan, target, servers, serverIDs, undo)
	case mcpFormatJSONMCP:
		return s.publishMCPServersJSONMCP(req, agentID, plan, target, servers, serverIDs, undo)
	case mcpFormatCodexTOML:
		return s.publishMCPServersCodexTOML(req, agentID, plan, target, servers, serverIDs, undo)
	default:
		return nil, fmt.Errorf("unsupported mcpFormat %q", target.Format)
	}
}

// entryCommand returns the command the entry is published with.
//
// In the scope of the project the file travels with the repository: a
// command that names an absolute path of this machine would break on any
// other one, and it would leak the layout of the machine into a file that is
// shared. The command is published by its name, which is what the agent
// looks up in the PATH.
func entryCommand(srv governance.MCPServer, scope Scope) []string {
	if scope != ScopeProject || len(srv.Command) == 0 {
		return srv.Command
	}
	out := append([]string(nil), srv.Command...)
	out[0] = filepath.Base(out[0])
	return out
}

// assertWritableMCP says whether the apply may write the file of an MCP
// server.
//
// The file of the machine is checked against the locations of the agent, and
// the file of the project against the locations of the project: neither of
// them is ever a location of kind state, where the credentials of the
// person live.
func (s *Service) assertWritableMCP(plan agentPlan, target mcpTarget) error {
	if target.Scope == ScopeProject {
		return s.assertNotStateInProject(plan.home, target.Project, target.Path)
	}
	return s.assertNotStateForMCP(plan.home, target.Path, plan.mechanism.mcpConfigFile)
}

// publishMCPServersJSONServers writes MCP servers as JSON with key "mcpServers",
// where command is a string and type is a discriminant (e.g. "stdio").
// This format is used by Claude Code, Antigravity and mcode.
func (s *Service) publishMCPServersJSONServers(req Request, agentID agents.AgentID, plan agentPlan, target mcpTarget, servers []governance.MCPServer, serverIDs []string, undo *undoList) ([]PublicationMCP, error) {
	targetPath := target.Path
	if err := s.assertWritableMCP(plan, target); err != nil {
		return nil, err
	}

	_, fileErr := os.Stat(targetPath)
	created := os.IsNotExist(fileErr)

	// Read existing config if present as generic map to preserve existing keys/structure
	existingMap := make(map[string]any)
	original, _ := os.ReadFile(targetPath)
	if len(original) > 0 {
		_ = json.Unmarshal(original, &existingMap)
	}

	existingServers, _ := existingMap["mcpServers"].(map[string]any)
	if existingServers == nil {
		existingServers = make(map[string]any)
	}

	serverMap := make(map[string]governance.MCPServer, len(servers))
	for _, srv := range servers {
		serverMap[srv.ID] = srv
	}

	sort.Strings(serverIDs)
	var pubs []PublicationMCP

	for _, srvID := range serverIDs {
		srv, ok := serverMap[srvID]
		if !ok {
			continue
		}

		entry := mcpServerEntry{}
		switch srv.Transport {
		case governance.MCPTransportStdio:
			command := entryCommand(srv, target.Scope)
			if len(command) > 0 {
				entry.Command = command[0]
				if len(command) > 1 {
					entry.Args = command[1:]
				}
				entry.Type = "stdio"
			}
		case governance.MCPTransportHTTP, governance.MCPTransportSSE:
			entry.URL = srv.URL
			entry.Type = string(srv.Transport)
		}

		entryDigest, _ := entryDigestJSONServers(entry)

		action := ActionWritten
		if existing, exists := entryDigestFromJSONServers(existingMap, srv.ID); exists && existing == entryDigest {
			action = ActionUnchanged
		}
		existingServers[srv.ID] = entry

		pubs = append(pubs, PublicationMCP{
			Agent:   agentID,
			Server:  srv.ID,
			Target:  targetPath,
			Action:  action,
			Scope:   target.Scope,
			Digest:  entryDigest,
			Created: created,
		})
	}

	existingMap["mcpServers"] = existingServers

	if !req.DryRun {
		encoded, err := json.MarshalIndent(existingMap, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", targetPath, err)
		}
		if err := writeFileAtomic(targetPath, append(encoded, '\n')); err != nil {
			return nil, fmt.Errorf("write %s: %w", targetPath, err)
		}
		captured := append([]byte(nil), original...)
		wasCreated := created
		undo.add(func() error {
			if wasCreated {
				if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
					return err
				}
				return nil
			}
			return writeFileAtomic(targetPath, captured)
		})
	}
	return pubs, nil
}

// publishMCPServersJSONMCP writes MCP servers as JSON with key "mcp",
// where command is an array and type is "local" or "remote" (e.g. OpenCode).
func (s *Service) publishMCPServersJSONMCP(req Request, agentID agents.AgentID, plan agentPlan, target mcpTarget, servers []governance.MCPServer, serverIDs []string, undo *undoList) ([]PublicationMCP, error) {
	targetPath := target.Path
	if err := s.assertWritableMCP(plan, target); err != nil {
		return nil, err
	}

	_, fileErr := os.Stat(targetPath)
	created := os.IsNotExist(fileErr)

	existingMap := make(map[string]any)
	original, _ := os.ReadFile(targetPath)
	if len(original) > 0 {
		_ = json.Unmarshal(original, &existingMap)
	}

	// "mcp" is a dict keyed by server ID, same model as mcpServers in other formats.
	mcpDict := make(map[string]any)
	if rawMCP, ok := existingMap["mcp"].(map[string]any); ok {
		for k, v := range rawMCP {
			mcpDict[k] = v
		}
	}

	serverMap := make(map[string]governance.MCPServer, len(servers))
	for _, srv := range servers {
		serverMap[srv.ID] = srv
	}

	sort.Strings(serverIDs)
	var pubs []PublicationMCP

	for _, srvID := range serverIDs {
		srv, ok := serverMap[srvID]
		if !ok {
			continue
		}

		entry := map[string]any{}
		switch srv.Transport {
		case governance.MCPTransportStdio:
			command := entryCommand(srv, target.Scope)
			if len(command) > 0 {
				entry["type"] = "local"
				entry["command"] = command
				entry["enabled"] = true
			}
		case governance.MCPTransportHTTP, governance.MCPTransportSSE:
			entry["type"] = "remote"
			entry["url"] = srv.URL
			entry["enabled"] = true
		}

		entryDigest, _ := entryDigestJSONMCP(entry)

		action := ActionWritten
		if existing, ok := mcpDict[srvID].(map[string]any); ok {
			if opencodeMCPEntriesEqual(existing, entry) {
				action = ActionUnchanged
			}
		}
		mcpDict[srvID] = entry

		pubs = append(pubs, PublicationMCP{
			Agent:   agentID,
			Server:  srvID,
			Target:  targetPath,
			Action:  action,
			Scope:   target.Scope,
			Digest:  entryDigest,
			Created: created,
		})
	}

	existingMap["mcp"] = mcpDict

	if !req.DryRun {
		encoded, err := json.MarshalIndent(existingMap, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", targetPath, err)
		}
		if err := writeFileAtomic(targetPath, append(encoded, '\n')); err != nil {
			return nil, fmt.Errorf("write %s: %w", targetPath, err)
		}
		captured := append([]byte(nil), original...)
		wasCreated := created
		undo.add(func() error {
			if wasCreated {
				if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
					return err
				}
				return nil
			}
			return writeFileAtomic(targetPath, captured)
		})
	}
	return pubs, nil
}

// opencodeMCPEntriesEqual reports whether two OpenCode "mcp" dict entries are equal.
// existing comes from JSON parsing ([]any for arrays), new comes from construction ([]string).
func opencodeMCPEntriesEqual(existing, new map[string]any) bool {
	if existing["type"] != new["type"] {
		return false
	}
	if existing["url"] != new["url"] {
		return false
	}
	if existing["enabled"] != new["enabled"] {
		return false
	}
	if existing["command"] == nil && new["command"] == nil {
		return true
	}
	existCmd, _ := existing["command"].([]any)
	newCmd, _ := new["command"].([]string)
	if len(existCmd) != len(newCmd) {
		return false
	}
	for i, v := range newCmd {
		if i >= len(existCmd) || existCmd[i] != v {
			return false
		}
	}
	return true
}

// publishMCPServersCodexTOML writes MCP servers as TOML with sections "[mcp_servers.<id>]"
// (e.g. Codex) through the block writer in the fs adapter drawer. No new TOML
// library is used: the writer replaces one block and leaves the rest of the
// file byte for byte intact.
func (s *Service) publishMCPServersCodexTOML(req Request, agentID agents.AgentID, plan agentPlan, target mcpTarget, servers []governance.MCPServer, serverIDs []string, undo *undoList) ([]PublicationMCP, error) {
	targetPath := target.Path
	if err := s.assertWritableMCP(plan, target); err != nil {
		return nil, err
	}

	_, fileErr := os.Stat(targetPath)
	created := os.IsNotExist(fileErr)
	original, _ := os.ReadFile(targetPath)

	serverMap := make(map[string]governance.MCPServer, len(servers))
	for _, srv := range servers {
		serverMap[srv.ID] = srv
	}

	sort.Strings(serverIDs)
	// Keep only ids the catalog holds, in stable order.
	var orderedIDs []string
	for _, srvID := range serverIDs {
		if _, ok := serverMap[srvID]; ok {
			orderedIDs = append(orderedIDs, srvID)
		}
	}

	writer := &fsadapter.CodexTOMLMCPWriter{}
	var pubs []PublicationMCP

	if !req.DryRun {
		captured := append([]byte(nil), original...)
		wasCreated := created
		undo.add(func() error {
			if wasCreated {
				if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
					return err
				}
				return nil
			}
			return writeFileAtomic(targetPath, captured)
		})
	}
	for _, srvID := range orderedIDs {
		srv := serverMap[srvID]
		entries := codexTOMLEntries(srv, target.Scope)
		entryDigest := digest([]byte(fsadapter.FormatBlock(srvID, entries)))

		// Decide the action by comparing the bytes before and after the
		// writer runs: identical bytes mean nothing changed.
		var before []byte
		if data, err := os.ReadFile(targetPath); err == nil {
			before = append([]byte(nil), data...)
		}
		if !req.DryRun {
			if err := writer.Write(targetPath, srvID, entries); err != nil {
				return nil, fmt.Errorf("write %s: %w", targetPath, err)
			}
		}
		var after []byte
		if !req.DryRun {
			after, _ = os.ReadFile(targetPath)
		} else {
			after = before
		}
		action := ActionWritten
		if !req.DryRun && string(before) == string(after) && len(before) > 0 {
			action = ActionUnchanged
		}
		pubs = append(pubs, PublicationMCP{
			Agent:   agentID,
			Server:  srvID,
			Target:  targetPath,
			Action:  action,
			Scope:   target.Scope,
			Digest:  entryDigest,
			Created: created,
		})
	}

	return pubs, nil
}

// codexTOMLEntries returns the TOML key/value pairs of one Codex server.
// Stdio is command (string) plus args (array); remote is url only. No token
// or environment secret is ever published (S7): the catalog entry carries no
// secret and EnvRefs are not written to the agent file.
func codexTOMLEntries(srv governance.MCPServer, scope Scope) map[string]string {
	entries := map[string]string{}
	switch srv.Transport {
	case governance.MCPTransportStdio:
		command := entryCommand(srv, scope)
		if len(command) > 0 {
			entries["command"] = command[0]
			if len(command) > 1 {
				entries["args"] = tomlStringArray(command[1:])
			}
		}
	case governance.MCPTransportHTTP, governance.MCPTransportSSE:
		if srv.URL != "" {
			entries["url"] = srv.URL
		}
	}
	return entries
}

// tomlStringArray renders a TOML array of quoted strings.
func tomlStringArray(parts []string) string {
	var b strings.Builder
	b.WriteString("[")
	for i, p := range parts {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(`"`)
		b.WriteString(escapeTOMLString(p))
		b.WriteString(`"`)
	}
	b.WriteString("]")
	return b.String()
}

// escapeTOMLString escapes a string for TOML format.
func escapeTOMLString(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteByte(byte(c))
		}
	}
	return b.String()
}

// entryDigestJSONServers returns the canonical digest of a mcpServers entry.
func entryDigestJSONServers(entry mcpServerEntry) (string, error) {
	data, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	return digest(data), nil
}

// entryDigestJSONMCP returns the canonical digest of an OpenCode mcp entry.
func entryDigestJSONMCP(entry map[string]any) (string, error) {
	data, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	return digest(data), nil
}

// assertNotStateForMCP ensures that targetPath is not a state file, except if it is
// the agent's legitimate configured mcpConfigFile (e.g., ~/.claude.json).
func (s *Service) assertNotStateForMCP(home, targetPath, configuredMCPFile string) error {
	mcpPath := filepath.Join(home, filepath.FromSlash(configuredMCPFile))
	if targetPath == mcpPath {
		return nil
	}
	return s.assertNotState(home, targetPath)
}

// mcpEntriesEqual reports whether two MCP server entries have the same
// command, args, URL, type and environment. Used to decide whether a
// pre-existing entry is truly unchanged or needs to be overwritten.
func mcpEntriesEqual(a, b mcpServerEntry) bool {
	if a.Command != b.Command {
		return false
	}
	if len(a.Args) != len(b.Args) {
		return false
	}
	for i := range a.Args {
		if a.Args[i] != b.Args[i] {
			return false
		}
	}
	if a.URL != b.URL {
		return false
	}
	if a.Type != b.Type {
		return false
	}
	if len(a.Env) != len(b.Env) {
		return false
	}
	for k, v := range a.Env {
		if b.Env[k] != v {
			return false
		}
	}
	return true
}
