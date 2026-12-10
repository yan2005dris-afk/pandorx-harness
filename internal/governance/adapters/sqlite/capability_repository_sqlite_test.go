package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	govsqlite "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/sqlite"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestCapabilityRepo(t *testing.T) *govsqlite.CapabilityRepositorySQLite {
	t.Helper()
	dir := t.TempDir()
	db, err := platsqlite.Open(filepath.Join(dir, "cap.db"))
	if err != nil {
		t.Fatalf("platsqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return govsqlite.NewCapabilityRepositorySQLite(db)
}

func sampleSkill(id string) governance.Skill {
	return governance.Skill{
		ID:          id,
		Version:     "1.0.0",
		Description: "A skill for testing",
	}
}

func sampleMCPServer(id string) governance.MCPServer {
	return governance.MCPServer{
		ID:        id,
		Version:   "1.0.0",
		Transport: governance.MCPTransportStdio,
		Command:   []string{"node", "server.js"},
	}
}

func sampleProfile(id string, skillIDs, mcpIDs []string) governance.AgentProfile {
	return governance.AgentProfile{
		ID:           id,
		Version:      "1.0.0",
		Description:  "Agent Profile Description",
		SkillIDs:     skillIDs,
		MCPServerIDs: mcpIDs,
	}
}

func TestRegisterAndGetSkill(t *testing.T) {
	repo := newTestCapabilityRepo(t)
	ctx := context.Background()

	skill := sampleSkill("skill-1")
	if err := repo.RegisterSkill(ctx, skill); err != nil {
		t.Fatalf("RegisterSkill: %v", err)
	}

	got, err := repo.GetSkill(ctx, "skill-1")
	if err != nil {
		t.Fatalf("GetSkill: %v", err)
	}
	if got.ID != skill.ID || got.Version != skill.Version {
		t.Fatalf("got %+v, want %+v", got, skill)
	}

	// Duplicate registration fails
	if err := repo.RegisterSkill(ctx, skill); err == nil {
		t.Fatal("expected duplicate registration error")
	}
}

func TestRegisterAndGetMCPServer(t *testing.T) {
	repo := newTestCapabilityRepo(t)
	ctx := context.Background()

	mcp := sampleMCPServer("mcp-1")
	if err := repo.RegisterMCPServer(ctx, mcp); err != nil {
		t.Fatalf("RegisterMCPServer: %v", err)
	}

	got, err := repo.GetMCPServer(ctx, "mcp-1")
	if err != nil {
		t.Fatalf("GetMCPServer: %v", err)
	}
	if got.ID != mcp.ID || got.Transport != mcp.Transport {
		t.Fatalf("got %+v, want %+v", got, mcp)
	}
}

func TestAgentProfileReferencesAndReferentialIntegrity(t *testing.T) {
	repo := newTestCapabilityRepo(t)
	ctx := context.Background()

	// Register profile referencing non-existent skill fails
	p := sampleProfile("profile-1", []string{"skill-missing"}, nil)
	if err := repo.RegisterAgentProfile(ctx, p); err == nil {
		t.Fatal("expected missing skill reference error")
	}

	// Register skill and mcp
	s := sampleSkill("skill-1")
	if err := repo.RegisterSkill(ctx, s); err != nil {
		t.Fatal(err)
	}
	m := sampleMCPServer("mcp-1")
	if err := repo.RegisterMCPServer(ctx, m); err != nil {
		t.Fatal(err)
	}

	pValid := sampleProfile("profile-1", []string{"skill-1"}, []string{"mcp-1"})
	if err := repo.RegisterAgentProfile(ctx, pValid); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}

	// Deleting referenced skill fails
	if err := repo.DeleteSkill(ctx, "skill-1"); err == nil {
		t.Fatal("expected referential integrity error on delete skill")
	}

	// Deleting referenced mcp fails
	if err := repo.DeleteMCPServer(ctx, "mcp-1"); !errors.Is(err, governance.ErrMCPServerReferenced) {
		t.Fatalf("MCP delete error = %v, want ErrMCPServerReferenced", err)
	}

	// Deleting profile succeeds
	if err := repo.DeleteAgentProfile(ctx, "profile-1"); err != nil {
		t.Fatalf("DeleteAgentProfile: %v", err)
	}

	// Now deleting skill and mcp succeeds
	if err := repo.DeleteSkill(ctx, "skill-1"); err != nil {
		t.Fatalf("DeleteSkill: %v", err)
	}
	if err := repo.DeleteMCPServer(ctx, "mcp-1"); err != nil {
		t.Fatalf("DeleteMCPServer: %v", err)
	}
}

func TestListCapabilities(t *testing.T) {
	repo := newTestCapabilityRepo(t)
	ctx := context.Background()

	for _, id := range []string{"s-b", "s-a", "s-c"} {
		if err := repo.RegisterSkill(ctx, sampleSkill(id)); err != nil {
			t.Fatal(err)
		}
	}

	skills, err := repo.ListSkills(ctx)
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	if len(skills) != 3 {
		t.Fatalf("expected 3 skills, got %d", len(skills))
	}
	if skills[0].ID != "s-a" || skills[1].ID != "s-b" || skills[2].ID != "s-c" {
		t.Fatalf("unexpected order: %+v", skills)
	}
}
