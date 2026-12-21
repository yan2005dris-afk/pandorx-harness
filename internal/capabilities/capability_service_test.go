package capabilities_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"testing"
)

func TestServiceCatalogLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := capabilities.NewMemoryRepository()
	svc, err := capabilities.NewCapabilityService(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterSkill(ctx, capabilities.Skill{ID: "review", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterMCPServer(ctx, capabilities.MCPServer{ID: "tools", Version: "1", Transport: capabilities.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
		t.Fatal(err)
	}
	profile := capabilities.AgentProfile{ID: "default", Version: "1", Provider: "claude", Model: "sonnet", SkillIDs: []string{"review"}, MCPServerIDs: []string{"tools"}, ToolAllowlist: []string{"search"}}
	if err := svc.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatal(err)
	}
	resolved, err := svc.ResolveProfile(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ProfileID != "default" || len(resolved.Skills) != 1 || len(resolved.MCPServers) != 1 {
		t.Fatalf("unexpected resolution: %#v", resolved)
	}
	profiles, err := svc.ListAgentProfiles(ctx)
	if err != nil || len(profiles) != 1 {
		t.Fatalf("ListAgentProfiles() = %#v, %v", profiles, err)
	}
}

func TestServiceUpdateDeleteReferentialIntegrity(t *testing.T) {
	ctx := context.Background()
	repo := capabilities.NewMemoryRepository()
	svc, _ := capabilities.NewCapabilityService(repo)
	if err := svc.RegisterSkill(ctx, capabilities.Skill{ID: "keep", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterMCPServer(ctx, capabilities.MCPServer{ID: "tools", Version: "1", Transport: capabilities.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: "p", Version: "1", SkillIDs: []string{"keep"}, MCPServerIDs: []string{"tools"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateSkill(ctx, capabilities.Skill{ID: "keep", Version: "2"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSkill(ctx, "keep"); err == nil {
		t.Fatal("expected referenced skill deletion to fail")
	}
	if err := svc.DeleteMCPServer(ctx, "tools"); !errors.Is(err, capabilities.ErrMCPServerReferenced) {
		t.Fatalf("referenced MCP deletion error = %v, want ErrMCPServerReferenced", err)
	}
	if err := svc.UpdateAgentProfile(ctx, capabilities.AgentProfile{ID: "p", Version: "2", SkillIDs: []string{"missing"}}); err == nil {
		t.Fatal("expected missing profile reference to fail")
	}
	if err := svc.DeleteAgentProfile(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSkill(ctx, "keep"); err != nil {
		t.Fatal(err)
	}
}

func TestServiceRejectsAbsentUpdatesAndDeletes(t *testing.T) {
	svc, _ := capabilities.NewCapabilityService(capabilities.NewMemoryRepository())
	ctx := context.Background()
	tests := []struct {
		name string
		run  func() error
	}{
		{"skill update", func() error { return svc.UpdateSkill(ctx, capabilities.Skill{ID: "missing", Version: "1"}) }},
		{"MCP delete", func() error { return svc.DeleteMCPServer(ctx, "missing") }},
		{"profile delete", func() error { return svc.DeleteAgentProfile(ctx, "missing") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil {
				t.Fatal("expected absent operation to fail")
			}
		})
	}
}

func TestServiceRejectsInvalidRegistration(t *testing.T) {
	svc, _ := capabilities.NewCapabilityService(capabilities.NewMemoryRepository())
	tests := []struct {
		name     string
		register func() error
	}{
		{"invalid skill", func() error {
			return svc.RegisterSkill(context.Background(), capabilities.Skill{ID: "bad id", Version: "1"})
		}},
		{"invalid MCP", func() error {
			return svc.RegisterMCPServer(context.Background(), capabilities.MCPServer{ID: "tools", Version: "1", Transport: "ftp"})
		}},
		{"invalid profile", func() error {
			return svc.RegisterAgentProfile(context.Background(), capabilities.AgentProfile{ID: "p", Version: "1", SkillIDs: []string{"bad id"}})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.register(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
