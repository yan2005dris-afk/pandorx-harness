package sqlite_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

// TestOpenPreservesMinimalOverride verifies that opening the DB does not
// delete an agent_profile row containing only id/version/provider/model.
func TestOpenPreservesMinimalOverride(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	// First open: insert a minimal override profile.
	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	profile := governance.AgentProfile{
		ID:       "implementer",
		Version:  "1.0.0",
		Provider: "claude",
		Model:    "claude-sonnet-4-6",
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	// Second open: the minimal override must still be present.
	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after reopening, got %d: %+v", len(profiles), profiles)
	}
	if !reflect.DeepEqual(profiles[0], profile) {
		t.Fatalf("profile after reopening = %+v, want %+v", profiles[0], profile)
	}
}

// TestMigrationKeepsProfileWithSkills verifies that a profile with skills
// is kept after migration (only Provider/Model are cleared conceptually,
// but the migration itself does NOT clear them — that is the LayeredCatalog's job).
func TestMigrationKeepsProfileWithSkills(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	// First open: insert a skill, then a profile referencing it.
	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s1.RegisterSkill(ctx, governance.Skill{ID: "skill-find", Version: "1.0.0"}); err != nil {
		t.Fatalf("RegisterSkill: %v", err)
	}
	profile := governance.AgentProfile{
		ID:       "implementer",
		Version:  "1.0.0",
		Provider: "claude",
		Model:    "claude-sonnet-4-6",
		SkillIDs: []string{"skill-find"},
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	// Second open: migration should keep the profile.
	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after migration, got %d: %+v", len(profiles), profiles)
	}
	if profiles[0].ID != "implementer" {
		t.Fatalf("expected profile id implementer, got %q", profiles[0].ID)
	}
}

// TestMigrationKeepsProfileWithMCPServers verifies that a profile with MCP
// servers is kept after migration.
func TestMigrationKeepsProfileWithMCPServers(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s1.RegisterMCPServer(ctx, governance.MCPServer{ID: "mcp-codegraph", Version: "1.0.0", Transport: governance.MCPTransportStdio, Command: []string{"codegraph", "mcp"}}); err != nil {
		t.Fatalf("RegisterMCPServer: %v", err)
	}
	profile := governance.AgentProfile{
		ID:           "implementer",
		Version:      "1.0.0",
		Provider:     "claude",
		Model:        "claude-sonnet-4-6",
		MCPServerIDs: []string{"mcp-codegraph"},
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after migration, got %d: %+v", len(profiles), profiles)
	}
}

// TestMigrationKeepsProfileWithToolAllowlist verifies that a profile with a
// tool allowlist is kept after migration.
func TestMigrationKeepsProfileWithToolAllowlist(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	profile := governance.AgentProfile{
		ID:            "implementer",
		Version:       "1.0.0",
		Provider:      "claude",
		Model:         "claude-sonnet-4-6",
		ToolAllowlist: []string{"bash", "grep_search"},
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after migration, got %d: %+v", len(profiles), profiles)
	}
}

// TestMigrationKeepsProfileWithDescription verifies that a profile with a
// description is kept after migration.
func TestMigrationKeepsProfileWithDescription(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	profile := governance.AgentProfile{
		ID:          "implementer",
		Version:     "1.0.0",
		Provider:    "claude",
		Model:       "claude-sonnet-4-6",
		Description: "Custom implementer for this project",
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after migration, got %d: %+v", len(profiles), profiles)
	}
}

// TestOpenPreservesAllProfiles verifies that reopening the DB multiple times
// does not remove minimal or specialized profiles.
func TestOpenPreservesAllProfiles(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	// First open: insert a minimal override and a profile with skills.
	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	minimal := governance.AgentProfile{
		ID:       "orchestrator",
		Version:  "1.0.0",
		Provider: "claude",
		Model:    "claude-opus-4",
	}
	if err := s1.RegisterAgentProfile(ctx, minimal); err != nil {
		t.Fatalf("RegisterAgentProfile (minimal): %v", err)
	}
	if err := s1.RegisterSkill(ctx, governance.Skill{ID: "skill-find", Version: "1.0.0"}); err != nil {
		t.Fatalf("RegisterSkill: %v", err)
	}
	withSkills := governance.AgentProfile{
		ID:       "implementer",
		Version:  "1.0.0",
		Provider: "claude",
		Model:    "claude-sonnet-4-6",
		SkillIDs: []string{"skill-find"},
	}
	if err := s1.RegisterAgentProfile(ctx, withSkills); err != nil {
		t.Fatalf("RegisterAgentProfile (withSkills): %v", err)
	}
	s1.Close()

	// Second open: both profiles must be preserved.
	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	profiles2, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles (2nd): %v", err)
	}
	s2.Close()

	if len(profiles2) != 2 {
		t.Fatalf("after 2nd open: expected 2 profiles, got %d: %+v", len(profiles2), profiles2)
	}
	if profiles2[0].ID != "implementer" || profiles2[1].ID != "orchestrator" {
		t.Fatalf("after 2nd open: unexpected profiles: %+v", profiles2)
	}

	// Third open: same result, no errors.
	s3, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (3rd): %v", err)
	}
	defer s3.Close()

	profiles3, err := s3.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles (3rd): %v", err)
	}
	if len(profiles3) != 2 {
		t.Fatalf("after 3rd open: expected 2 profiles, got %d: %+v", len(profiles3), profiles3)
	}
	if profiles3[0].ID != "implementer" || profiles3[1].ID != "orchestrator" {
		t.Fatalf("after 3rd open: unexpected profiles: %+v", profiles3)
	}
}

// TestMigrationProfileWithoutProviderIsNotDeleted verifies that a profile
// without a Provider set is NOT treated as a minimal override (the check
// requires Provider != "").
func TestMigrationProfileWithoutProviderIsNotDeleted(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	profile := governance.AgentProfile{
		ID:      "implementer",
		Version: "1.0.0",
		// No Provider, no Model — this is NOT a minimal override.
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	s2, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after migration, got %d: %+v", len(profiles), profiles)
	}
}

// TestOpenCapabilityCatalogPreservesMinimalOverride verifies that opening a
// capability catalog also preserves minimal agent profiles.
func TestOpenCapabilityCatalogPreservesMinimalOverride(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	ctx := context.Background()

	// First open: insert a minimal profile.
	s1, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	profile := governance.AgentProfile{
		ID:       "implementer",
		Version:  "1.0.0",
		Provider: "claude",
		Model:    "claude-sonnet-4-6",
	}
	if err := s1.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("RegisterAgentProfile: %v", err)
	}
	s1.Close()

	// Reopen through the capability-catalog entry point.
	s2, err := orchsqlite.OpenCapabilityCatalog(dbPath)
	if err != nil {
		t.Fatalf("Open (2nd): %v", err)
	}
	defer s2.Close()

	profiles, err := s2.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("ListAgentProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile after reopening, got %d: %+v", len(profiles), profiles)
	}
	if !reflect.DeepEqual(profiles[0], profile) {
		t.Fatalf("profile after reopening = %+v, want %+v", profiles[0], profile)
	}
}
