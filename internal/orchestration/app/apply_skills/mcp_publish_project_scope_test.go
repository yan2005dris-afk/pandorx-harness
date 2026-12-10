package apply_skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// projectScopeCase describes one agent and the file of the project it reads.
type projectScopeCase struct {
	name        string
	agent       agents.AgentID
	projectFile string
}

// projectScopeCases are the agents that read a file of the project, and the
// file each of them reads.
var projectScopeCases = []projectScopeCase{
	{name: "mcode reads .mcp.json", agent: agents.AgentMCode, projectFile: ".mcp.json"},
	{name: "claude reads .mcp.json", agent: agents.AgentClaude, projectFile: ".mcp.json"},
	{name: "codex reads .codex/config.toml", agent: agents.AgentCodex, projectFile: ".codex/config.toml"},
	{name: "opencode reads opencode.json", agent: agents.AgentOpenCode, projectFile: "opencode.json"},
	{name: "junie reads .junie/mcp/mcp.json", agent: agents.AgentJunie, projectFile: ".junie/mcp/mcp.json"},
}

// TestTheMCPIsPublishedInTheScopeOfTheProject covers S2: the file of the
// project is written, the entry in it is the stdio one, and the rest of the
// file survives.
func TestTheMCPIsPublishedInTheScopeOfTheProject(t *testing.T) {
	for _, tc := range projectScopeCases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			project := t.TempDir()

			// The file of the project already holds something else.
			seed := seedOfProjectFile(tc.agent, tc.projectFile)
			path := filepath.Join(project, filepath.FromSlash(tc.projectFile))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
				t.Fatal(err)
			}

			manifest := &fakeManifest{manifest: agents.Manifest{
				Global: agents.ManifestScope{
					Targets: agents.ManifestTargets{
						Agents:     []agents.AgentID{tc.agent},
						MCPServers: []string{"docs-server"},
					},
				},
			}}
			catalog := fakeCatalog{servers: []governance.MCPServer{
				{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
			}}
			service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

			report, err := service.Apply(context.Background(), Request{
				Scopes:     []Scope{ScopeProject},
				ProjectDir: project,
			})
			if err != nil {
				t.Fatalf("Apply failed: %v", err)
			}
			if len(report.PublishedMCP) != 1 {
				t.Fatalf("published = %+v, want one publication", report.PublishedMCP)
			}
			if report.PublishedMCP[0].Scope != ScopeProject {
				t.Errorf("scope = %q, want %q", report.PublishedMCP[0].Scope, ScopeProject)
			}
			if report.PublishedMCP[0].Target != path {
				t.Errorf("target = %q, want %q", report.PublishedMCP[0].Target, path)
			}

			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("the file of the project was not written: %v", err)
			}
			command := publishedCommand(t, tc.agent, data, "docs-server")
			if len(command) != 3 || command[0] != "docs-server" || command[1] != "mcp" || command[2] != "stdio" {
				t.Fatalf("the entry of the project is %v, want the stdio one", command)
			}
			if !strings.Contains(string(data), "by-hand") {
				t.Fatalf("the rest of the file did not survive:\n%s", data)
			}
		})
	}
}

// TestTheEntryOfTheProjectCarriesNoAbsolutePath covers S2: the file of the
// project travels with the repository, so the command is published by its
// name and not by the path it has on this machine.
func TestTheEntryOfTheProjectCarriesNoAbsolutePath(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents:     []agents.AgentID{agents.AgentMCode},
				MCPServers: []string{"docs-server"},
			},
		},
	}}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"/opt/pandorx/bin/pandorx", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

	if _, err := service.Apply(context.Background(), Request{
		Scopes:     []Scope{ScopeProject},
		ProjectDir: project,
	}); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(project, ".mcp.json"))
	if err != nil {
		t.Fatalf("the file of the project was not written: %v", err)
	}
	if strings.Contains(string(data), "/opt/pandorx") {
		t.Fatalf("the file of the project leaks the path of the machine:\n%s", data)
	}
	command := publishedCommand(t, agents.AgentMCode, data, "docs-server")
	if len(command) != 3 || command[0] != "pandorx" {
		t.Fatalf("the command is %v, want the name of the binary", command)
	}
}

// TestTheReportSaysTheFileOfEveryScope covers S2: the report names the file
// that was written in each scope.
func TestTheReportSaysTheFileOfEveryScope(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents:     []agents.AgentID{agents.AgentMCode},
				MCPServers: []string{"docs-server"},
			},
		},
	}}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Apply(context.Background(), Request{
		Scopes:     []Scope{ScopeMachine, ScopeProject},
		ProjectDir: project,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if len(report.PublishedMCP) != 2 {
		t.Fatalf("published = %+v, want one publication per scope", report.PublishedMCP)
	}

	byScope := map[Scope]string{}
	for _, pub := range report.PublishedMCP {
		byScope[pub.Scope] = pub.Target
	}
	machineFile := filepath.Join(home, ".minimax", "mcp.json")
	projectFile := filepath.Join(project, ".mcp.json")
	if byScope[ScopeMachine] != machineFile {
		t.Errorf("the target of the machine is %q, want %q", byScope[ScopeMachine], machineFile)
	}
	if byScope[ScopeProject] != projectFile {
		t.Errorf("the target of the project is %q, want %q", byScope[ScopeProject], projectFile)
	}
	for _, path := range []string{machineFile, projectFile} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("the file %s was not written: %v", path, err)
		}
	}
}

// TestTheScopeOfTheMachineIsNotChanged covers S2: the scope of the machine
// keeps writing the file of the agent in the home of the person, and only
// that one.
func TestTheScopeOfTheMachineIsNotChanged(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents:     []agents.AgentID{agents.AgentMCode},
				MCPServers: []string{"docs-server"},
			},
		},
	}}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".minimax", "mcp.json")); err != nil {
		t.Fatalf("the file of the machine was not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".mcp.json")); err == nil {
		t.Fatal("the file of the project was written without being asked for")
	}
}

// TestTheScopeOfTheProjectNeedsAProject covers S2: a request that names the
// scope of the project without naming a project says so instead of writing
// in the working directory of the process.
func TestTheScopeOfTheProjectNeedsAProject(t *testing.T) {
	home := t.TempDir()

	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents:     []agents.AgentID{agents.AgentMCode},
				MCPServers: []string{"docs-server"},
			},
		},
	}}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Apply(context.Background(), Request{Scopes: []Scope{ScopeProject}})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	for _, pub := range report.PublishedMCP {
		if pub.Scope == ScopeProject {
			t.Fatalf("the scope of the project was published without a project: %+v", pub)
		}
	}
	if len(report.Skipped) == 0 {
		t.Fatal("the report does not say that the scope of the project was skipped")
	}
}

// TestTheRevertTakesTheEntriesOfEveryScope covers S2: the manifest records
// the file of every scope, the verification finds them, and the revert
// empties each one of them.
func TestTheRevertTakesTheEntriesOfEveryScope(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()

	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents:     []agents.AgentID{agents.AgentMCode},
				MCPServers: []string{"docs-server"},
			},
		},
	}}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())

	request := Request{
		Scopes:     []Scope{ScopeMachine, ScopeProject},
		ProjectDir: project,
	}
	if _, err := service.Apply(context.Background(), request); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	// The manifest records one entry per scope.
	recorded, _, _ := manifest.Read(context.Background())
	entries := recorded.Global.Published[agents.AgentMCode].MCPServers
	if len(entries) != 2 {
		t.Fatalf("the manifest records %d entries, want one per scope: %+v", len(entries), entries)
	}
	scopes := map[string]bool{}
	for _, entry := range entries {
		scopes[entry.Scope] = true
	}
	if !scopes[string(ScopeMachine)] || !scopes[string(ScopeProject)] {
		t.Fatalf("the manifest does not record both scopes: %+v", entries)
	}

	// The verification finds both entries.
	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if len(verification.Problems) != 0 {
		for _, problem := range verification.Problems {
			t.Logf("problem: %s %s %s", problem.Check, problem.Target, problem.Reason)
		}
		t.Fatal("the verification reported problems after the apply")
	}

	// The revert empties both files.
	if _, err := service.Revert(context.Background(), request); err != nil {
		t.Fatalf("Revert failed: %v", err)
	}
	for _, path := range []string{
		filepath.Join(home, ".minimax", "mcp.json"),
		filepath.Join(project, ".mcp.json"),
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			// A file pandorx created and that became empty goes away.
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.Contains(string(data), "docs-server") {
			t.Fatalf("the entry of %s survived the revert:\n%s", path, data)
		}
	}
}

// seedOfProjectFile returns the content the file of the project holds before
// the publication: something that belongs to the person and must survive.
func seedOfProjectFile(agent agents.AgentID, projectFile string) string {
	switch agent {
	case agents.AgentCodex:
		return "model = \"sonnet\"\n\n[mcp_servers.by-hand]\ncommand = \"by-hand\"\n"
	case agents.AgentOpenCode:
		return `{"agent": "keep-me", "mcp": {"by-hand": {"type": "local", "command": ["by-hand"], "enabled": true}}}`
	default:
		return `{"other": true, "mcpServers": {"by-hand": {"command": "by-hand", "type": "stdio"}}}`
	}
}

// publishedCommand returns the command of a published entry, in the format
// the agent reads.
func publishedCommand(t *testing.T, agent agents.AgentID, data []byte, id string) []string {
	t.Helper()
	switch agent {
	case agents.AgentCodex:
		content := string(data)
		if !strings.Contains(content, "[mcp_servers."+id+"]") {
			t.Fatalf("the section of %s is missing:\n%s", id, content)
		}
		command := ""
		args := ""
		inSection := false
		for _, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(line, "[") {
				inSection = line == "[mcp_servers."+id+"]"
				continue
			}
			if !inSection {
				continue
			}
			if strings.HasPrefix(line, "command = ") {
				command = strings.Trim(strings.TrimPrefix(line, "command = "), `"`)
			}
			if strings.HasPrefix(line, "args = ") {
				args = strings.Trim(strings.TrimPrefix(line, "args = "), "[]")
			}
		}
		out := []string{command}
		for _, part := range strings.Split(args, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			out = append(out, strings.Trim(part, `"`))
		}
		return out
	case agents.AgentOpenCode:
		var document map[string]any
		if err := json.Unmarshal(data, &document); err != nil {
			t.Fatalf("the file does not parse: %v", err)
		}
		servers, _ := document["mcp"].(map[string]any)
		entry, _ := servers[id].(map[string]any)
		raw, _ := entry["command"].([]any)
		out := make([]string, 0, len(raw))
		for _, part := range raw {
			out = append(out, part.(string))
		}
		return out
	default:
		var document map[string]any
		if err := json.Unmarshal(data, &document); err != nil {
			t.Fatalf("the file does not parse: %v", err)
		}
		servers, _ := document["mcpServers"].(map[string]any)
		entry, _ := servers[id].(map[string]any)
		out := []string{}
		if command, ok := entry["command"].(string); ok {
			out = append(out, command)
		}
		raw, _ := entry["args"].([]any)
		for _, part := range raw {
			out = append(out, part.(string))
		}
		return out
	}
}
