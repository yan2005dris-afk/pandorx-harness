package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

func TestGlobalCatalogIsIsolatedFromTheWorkspaceCatalog(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	workspacePath := filepath.Join(t.TempDir(), "pandorx.db")

	workspace, err := Open(workspacePath)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	defer workspace.Close()
	if err := workspace.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: "only-workspace", Version: "1.0.0"}); err != nil {
		t.Fatalf("register in the workspace: %v", err)
	}
	before, err := os.ReadFile(workspacePath)
	if err != nil {
		t.Fatalf("read the workspace catalog: %v", err)
	}

	global, err := OpenGlobalCatalog(home)
	if err != nil {
		t.Fatalf("open global catalog: %v", err)
	}
	defer global.Close()
	if err := global.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: "only-global", Version: "1.0.0"}); err != nil {
		t.Fatalf("register in the global catalog: %v", err)
	}

	after, err := os.ReadFile(workspacePath)
	if err != nil {
		t.Fatalf("read the workspace catalog: %v", err)
	}
	if string(before) != string(after) {
		t.Error("the global catalog changed the bytes of the workspace catalog")
	}
	if _, err := workspace.GetAgentProfile(ctx, "only-global"); err == nil {
		t.Error("the workspace catalog sees the global profile")
	}
	if _, err := global.GetAgentProfile(ctx, "only-workspace"); err == nil {
		t.Error("the global catalog sees the workspace profile")
	}
}

func TestGlobalCatalogHasTheSameSchemaForEveryCapabilityKind(t *testing.T) {
	ctx := context.Background()
	sink, err := OpenGlobalCatalog(t.TempDir())
	if err != nil {
		t.Fatalf("open global catalog: %v", err)
	}
	defer sink.Close()
	if err := sink.RegisterSkill(ctx, capabilities.Skill{ID: "a-skill", Version: "1.0.0"}); err != nil {
		t.Fatalf("register skill: %v", err)
	}
	if got, err := sink.GetSkill(ctx, "a-skill"); err != nil || got.ID != "a-skill" {
		t.Fatalf("get skill = %+v, err = %v", got, err)
	}
	mcp := capabilities.MCPServer{ID: "an-mcp", Version: "1.0.0", Transport: capabilities.MCPTransportStdio, Command: []string{"mcp-server"}}
	if err := sink.RegisterMCPServer(ctx, mcp); err != nil {
		t.Fatalf("register MCP server: %v", err)
	}
	if got, err := sink.GetMCPServer(ctx, "an-mcp"); err != nil || got.Transport != capabilities.MCPTransportStdio {
		t.Fatalf("get MCP server = %+v, err = %v", got, err)
	}
	profile := capabilities.AgentProfile{ID: "a-profile", Version: "1.0.0", Provider: "claude", Model: "opus", SkillIDs: []string{"a-skill"}, MCPServerIDs: []string{"an-mcp"}}
	if err := sink.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("register agent profile: %v", err)
	}
	if got, err := sink.GetAgentProfile(ctx, "a-profile"); err != nil || got.Provider != "claude" {
		t.Fatalf("get agent profile = %+v, err = %v", got, err)
	}
	if err := sink.RegisterSkill(ctx, capabilities.Skill{ID: "NOT VALID", Version: "1.0.0"}); err == nil {
		t.Error("the global catalog accepted an invalid skill id")
	}
	if err := sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: "p", Version: "1.0.0", SkillIDs: []string{"missing"}}); err == nil {
		t.Error("the global catalog accepted a profile with a dangling skill reference")
	}
}

func TestGlobalCatalogPathFailsWhenTheHomeCannotBeResolved(t *testing.T) {
	t.Setenv("HOME", "")
	path, err := GlobalCatalogPath("")
	if err == nil {
		t.Fatalf("GlobalCatalogPath(\"\") = %q, want an error", path)
	}
	if path != "" {
		t.Errorf("GlobalCatalogPath(\"\") = %q, want an empty path with the error", path)
	}
	if _, err := OpenGlobalCatalog(""); err == nil {
		t.Error("OpenGlobalCatalog(\"\") succeeded without a home")
	}
}
