package config_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"testing"
)

func TestServiceCatalogLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := config.NewMemoryRepository()
	svc, err := config.NewCapabilityService(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterSkill(ctx, config.Skill{ID: "review", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterMCPServer(ctx, config.MCPServer{ID: "tools", Version: "1", Transport: config.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
		t.Fatal(err)
	}
	profile := config.AgentProfile{ID: "default", Version: "1", Provider: "claude", Model: "sonnet", SkillIDs: []string{"review"}, MCPServerIDs: []string{"tools"}, ToolAllowlist: []string{"search"}}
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
	repo := config.NewMemoryRepository()
	svc, _ := config.NewCapabilityService(repo)
	if err := svc.RegisterSkill(ctx, config.Skill{ID: "keep", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterMCPServer(ctx, config.MCPServer{ID: "tools", Version: "1", Transport: config.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterAgentProfile(ctx, config.AgentProfile{ID: "p", Version: "1", SkillIDs: []string{"keep"}, MCPServerIDs: []string{"tools"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateSkill(ctx, config.Skill{ID: "keep", Version: "2"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSkill(ctx, "keep"); err == nil {
		t.Fatal("expected referenced skill deletion to fail")
	}
	if err := svc.DeleteMCPServer(ctx, "tools"); !errors.Is(err, config.ErrMCPServerReferenced) {
		t.Fatalf("referenced MCP deletion error = %v, want ErrMCPServerReferenced", err)
	}
	if err := svc.UpdateAgentProfile(ctx, config.AgentProfile{ID: "p", Version: "2", SkillIDs: []string{"missing"}}); err == nil {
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
	svc, _ := config.NewCapabilityService(config.NewMemoryRepository())
	ctx := context.Background()
	tests := []struct {
		name string
		run  func() error
	}{
		{"skill update", func() error { return svc.UpdateSkill(ctx, config.Skill{ID: "missing", Version: "1"}) }},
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
	svc, _ := config.NewCapabilityService(config.NewMemoryRepository())
	tests := []struct {
		name     string
		register func() error
	}{
		{"invalid skill", func() error {
			return svc.RegisterSkill(context.Background(), config.Skill{ID: "bad id", Version: "1"})
		}},
		{"invalid MCP", func() error {
			return svc.RegisterMCPServer(context.Background(), config.MCPServer{ID: "tools", Version: "1", Transport: "ftp"})
		}},
		{"invalid profile", func() error {
			return svc.RegisterAgentProfile(context.Background(), config.AgentProfile{ID: "p", Version: "1", SkillIDs: []string{"bad id"}})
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
