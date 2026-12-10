package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestAssignAgentMCPOnlyChangesSelectedAgent(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	manifest := &fakeManifest{manifest: testManifest([]agents.AgentID{agents.AgentClaude, agents.AgentCodex}, nil, nil)}
	manifest.manifest.Global.Targets.MCPServers = []string{"example"}
	server := governance.MCPServer{ID: "example", Transport: governance.MCPTransportStdio, Command: []string{"example"}}
	svc := NewService(manifest, fakeCatalog{servers: []governance.MCPServer{server}}, fakeEnvironment{home: home}, agents.Registry())
	claude := filepath.Join(home, ".claude.json")
	unrelated := `{"mcpServers":{"third-party":{"command":"other","extra":{"keep":1}}},"theme":"dark"}`
	if err := os.WriteFile(claude, []byte(unrelated), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(ctx, Request{}); err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(home, ".codex", "config.toml")
	before, err := os.ReadFile(codex)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignAgentMCP(ctx, agents.AgentClaude, nil, Request{}); err != nil {
		t.Fatal(err)
	}
	if ids := manifest.manifest.Global.Targets.MCPServersForAgent(agents.AgentClaude); len(ids) != 0 {
		t.Fatalf("override must remain empty: %v", ids)
	}
	content, err := os.ReadFile(claude)
	if err != nil || strings.Contains(string(content), "example") || !strings.Contains(string(content), "extra") {
		t.Fatalf("unexpected Claude config: %s, %v", content, err)
	}
	if _, err := svc.Apply(ctx, Request{}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(codex)
	if err != nil || string(before) != string(after) {
		t.Fatalf("Codex config changed: %s, %v", after, err)
	}
	content, err = os.ReadFile(claude)
	if err != nil || strings.Contains(string(content), "example") {
		t.Fatalf("apply restored a disabled server: %s, %v", content, err)
	}
}

type failingMCPManifest struct{ *fakeManifest }

func (f failingMCPManifest) Write(context.Context, agents.Manifest) error { return os.ErrPermission }

func TestAssignAgentMCPRollsBackWhenManifestWriteFails(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	memory := &fakeManifest{manifest: testManifest([]agents.AgentID{agents.AgentClaude}, nil, nil)}
	memory.manifest.Global.Targets.MCPServers = []string{"example"}
	catalog := fakeCatalog{servers: []governance.MCPServer{{ID: "example", Transport: governance.MCPTransportStdio, Command: []string{"example"}}}}
	svc := NewService(memory, catalog, fakeEnvironment{home: home}, agents.Registry())
	if _, err := svc.Apply(ctx, Request{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	svc.manifest = failingMCPManifest{memory}
	if err := svc.AssignAgentMCP(ctx, agents.AgentClaude, nil, Request{}); err == nil {
		t.Fatal("expected manifest write failure")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) || memory.manifest.Global.Targets.AgentMCPServers != nil {
		t.Fatalf("failed save changed file or targets: %s, %v", after, err)
	}
}
