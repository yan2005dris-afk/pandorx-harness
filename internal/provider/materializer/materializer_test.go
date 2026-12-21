package materializer_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/materializer"
)

// testRecords builds a CapabilityRecords with the given skills and MCP servers.
func testRecords(skills []capabilities.Skill, servers []capabilities.MCPServer) *provider.CapabilityRecords {
	return &provider.CapabilityRecords{
		Skills:        skills,
		MCPServers:    servers,
		ToolAllowlist: []string{"delegate", "remember_project"},
	}
}

// testSkill returns a capabilities.Skill with the given ID.
func testSkill(id string) capabilities.Skill {
	return capabilities.Skill{
		ID:          id,
		Version:     "1.0.0",
		Description: "Test skill " + id,
		Source:      "test",
	}
}

// testMCPServer returns a capabilities.MCPServer with the given ID.
func testMCPServer(id string) capabilities.MCPServer {
	return capabilities.MCPServer{
		ID:        id,
		Version:   "1.0.0",
		Transport: capabilities.MCPTransportStdio,
		Command:   []string{"echo", "hello"},
	}
}

// -----------------------------------------------------------------------
// Interface contract tests
// -----------------------------------------------------------------------

func TestProviderMaterializer_InterfaceContract(t *testing.T) {
	t.Parallel()
	materializers := []materializer.ProviderMaterializer{
		&materializer.ClaudeMaterializer{},
		&materializer.JunieMaterializer{},
		&materializer.GeminiMaterializer{},
		&materializer.GenericPromptMaterializer{},
	}
	for _, m := range materializers {
		t.Run(m.Provider(), func(t *testing.T) {
			if m.Provider() == "" {
				t.Error("Provider() returned empty string")
			}
			_, err := m.Materialize(context.Background(), materializer.MaterializeRequest{})
			if err != nil {
				t.Errorf("Materialize with empty request: %v", err)
			}
		})
	}
}

// -----------------------------------------------------------------------
// Registry tests
// -----------------------------------------------------------------------

func TestRegistry_RegisterAndGet(t *testing.T) {
	t.Parallel()
	reg := materializer.NewRegistry()
	m := &materializer.ClaudeMaterializer{}
	reg.Register(m)

	got, ok := reg.Get("claude")
	if !ok {
		t.Fatal("Get(claude) returned false")
	}
	if got.Provider() != "claude" {
		t.Errorf("expected provider claude, got %s", got.Provider())
	}
}

func TestRegistry_DefaultFallback(t *testing.T) {
	t.Parallel()
	reg := materializer.NewRegistry()
	reg.SetDefault(&materializer.GenericPromptMaterializer{})

	got, ok := reg.Get("unknown-provider")
	if !ok {
		t.Fatal("Get(unknown-provider) should return default")
	}
	if got.Provider() != "generic" {
		t.Errorf("expected generic fallback, got %s", got.Provider())
	}
}

func TestRegistry_GetMissing(t *testing.T) {
	t.Parallel()
	reg := materializer.NewRegistry()
	_, ok := reg.Get("nonexistent")
	if ok {
		t.Error("Get(nonexistent) should return false when no default is set")
	}
}

func TestRegistry_ThreadSafety(t *testing.T) {
	t.Parallel()
	reg := materializer.NewRegistry()
	reg.SetDefault(&materializer.GenericPromptMaterializer{})
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			provider := &fakeMaterializer{name: "provider-" + string(rune(n))}
			reg.Register(provider)
			_, _ = reg.Get("provider-" + string(rune(n)))
		}(i)
	}
	wg.Wait()
}

type fakeMaterializer struct {
	name string
}

func (f *fakeMaterializer) Provider() string {
	return f.name
}

func (f *fakeMaterializer) Materialize(_ context.Context, _ materializer.MaterializeRequest) (materializer.MaterializeResult, error) {
	return materializer.MaterializeResult{}, nil
}

// -----------------------------------------------------------------------
// ClaudeMaterializer tests
// -----------------------------------------------------------------------

func TestClaudeMaterializer_NilRecords(t *testing.T) {
	t.Parallel()
	m := &materializer.ClaudeMaterializer{}
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: t.TempDir(),
		Records:   nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
}

func TestClaudeMaterializer_SkillsAndMCP(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.ClaudeMaterializer{}
	records := testRecords(
		[]capabilities.Skill{testSkill("skill-a"), testSkill("skill-b")},
		[]capabilities.MCPServer{testMCPServer("pandorx")},
	)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Role:      "implementer",
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Check skill files exist
	for _, skill := range records.Skills {
		skillPath := filepath.Join(workspace, ".pandorx", "materialized", "claude", "skills", skill.ID, "SKILL.md")
		data, err := os.ReadFile(skillPath)
		if err != nil {
			t.Errorf("skill file not found: %s: %v", skillPath, err)
		}
		if !strings.Contains(string(data), skill.ID) {
			t.Errorf("skill file does not contain skill ID %s", skill.ID)
		}
	}

	// Check MCP config
	mcpPath := filepath.Join(workspace, ".pandorx", "materialized", "claude", "mcp.json")
	mcpData, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("MCP config not found: %v", err)
	}
	var mcpConfig struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(mcpData, &mcpConfig); err != nil {
		t.Fatalf("invalid MCP config JSON: %v", err)
	}
	if _, ok := mcpConfig.MCPServers["pandorx"]; !ok {
		t.Error("MCP config missing pandorx server")
	}

	// Check CLI args
	if !strings.Contains(strings.Join(result.Args, " "), "--add-dir") {
		t.Error("expected --add-dir in args")
	}
	if !strings.Contains(strings.Join(result.Args, " "), "--mcp-config") {
		t.Error("expected --mcp-config in args")
	}
}

func TestClaudeMaterializer_SkillsOnly(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.ClaudeMaterializer{}
	records := testRecords([]capabilities.Skill{testSkill("only-skill")}, nil)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(strings.Join(result.Args, " "), "--add-dir") {
		t.Error("expected --add-dir in args")
	}
	if strings.Contains(strings.Join(result.Args, " "), "--mcp-config") {
		t.Error("should not have --mcp-config when no MCP servers")
	}
}

func TestClaudeMaterializer_DirectoryPermissions(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.ClaudeMaterializer{}
	records := testRecords([]capabilities.Skill{testSkill("perm-test")}, nil)
	_, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	dirPath := filepath.Join(workspace, ".pandorx", "materialized", "claude")
	info, err := os.Stat(dirPath)
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("expected dir permissions 0700, got %o", info.Mode().Perm())
	}
}

// -----------------------------------------------------------------------
// JunieMaterializer tests
// -----------------------------------------------------------------------

func TestJunieMaterializer_NilRecords(t *testing.T) {
	t.Parallel()
	m := &materializer.JunieMaterializer{}
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: t.TempDir(),
		Records:   nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Cleanup == nil {
		t.Error("expected cleanup function")
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
}

func TestJunieMaterializer_SkillsAndCleanup(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.JunieMaterializer{}
	records := testRecords(
		[]capabilities.Skill{testSkill("junie-skill")},
		[]capabilities.MCPServer{testMCPServer("test-mcp")},
	)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Role:      "implementer",
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Check args contain expected flags
	args := strings.Join(result.Args, " ")
	if !strings.Contains(args, "--skill-location") {
		t.Error("expected --skill-location in args")
	}
	if !strings.Contains(args, "--mcp-location") {
		t.Error("expected --mcp-location in args")
	}

	// Extract the run directory from args (it's the value after --skill-location)
	var runDir string
	for i, arg := range result.Args {
		if arg == "--skill-location" && i+1 < len(result.Args) {
			runDir = result.Args[i+1]
			break
		}
	}
	if runDir == "" {
		t.Fatal("could not find run directory in args")
	}

	// Verify skill file exists before cleanup
	// runDir is the skillsRoot (already includes "skills" suffix), so skill is at runDir/junie-skill/SKILL.md
	skillPath := filepath.Join(runDir, "junie-skill", "SKILL.md")
	if _, err := os.Stat(skillPath); err != nil {
		t.Errorf("skill file not found before cleanup: %v", err)
	}

	// Run cleanup
	if result.Cleanup != nil {
		if err := result.Cleanup(); err != nil {
			t.Errorf("cleanup error: %v", err)
		}
	}

	// Verify directory is removed after cleanup
	if _, err := os.Stat(runDir); !os.IsNotExist(err) {
		t.Error("run directory should be removed after cleanup")
	}
}

func TestJunieMaterializer_SafeSkillDirName(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.JunieMaterializer{}
	// Skill with colon in ID should be sanitized
	records := testRecords([]capabilities.Skill{
		{ID: "skill:with:colons", Version: "1.0.0", Description: "test", Source: "test"},
		{ID: "", Version: "1.0.0", Description: "empty id", Source: "test"},             // should be skipped
		{ID: "../escape", Version: "1.0.0", Description: "path escape", Source: "test"}, // should be skipped
	}, nil)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Only the valid skill should be written
	if !strings.Contains(strings.Join(result.Args, " "), "--skill-location") {
		t.Error("expected --skill-location for valid skill")
	}
}

// -----------------------------------------------------------------------
// GeminiMaterializer tests
// -----------------------------------------------------------------------

func TestGeminiMaterializer_NoOp(t *testing.T) {
	t.Parallel()
	m := &materializer.GeminiMaterializer{}
	workspace := t.TempDir()
	records := testRecords(
		[]capabilities.Skill{testSkill("ignored")},
		[]capabilities.MCPServer{testMCPServer("ignored")},
	)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
	if result.Cleanup == nil {
		t.Error("expected cleanup function")
	}
}

func TestGeminiMaterializer_NilRecords(t *testing.T) {
	t.Parallel()
	m := &materializer.GeminiMaterializer{}
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: t.TempDir(),
		Records:   nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
}

// -----------------------------------------------------------------------
// GenericPromptMaterializer tests
// -----------------------------------------------------------------------

func TestGenericPromptMaterializer_Fallback(t *testing.T) {
	t.Parallel()
	m := &materializer.GenericPromptMaterializer{}
	records := testRecords(
		[]capabilities.Skill{testSkill("generic-skill")},
		[]capabilities.MCPServer{testMCPServer("generic-mcp")},
	)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: t.TempDir(),
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
	if result.Cleanup != nil {
		t.Error("expected no cleanup function")
	}
}

func TestGenericPromptMaterializer_NilRecords(t *testing.T) {
	t.Parallel()
	m := &materializer.GenericPromptMaterializer{}
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: t.TempDir(),
		Records:   nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args, got %v", result.Args)
	}
}

// -----------------------------------------------------------------------
// Edge cases
// -----------------------------------------------------------------------

func TestEdgeCases_EmptyWorkspace(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		materializer materializer.ProviderMaterializer
	}{
		{"Claude", &materializer.ClaudeMaterializer{}},
		{"Junie", &materializer.JunieMaterializer{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			records := testRecords([]capabilities.Skill{testSkill("edge")}, nil)
			_, err := tc.materializer.Materialize(context.Background(), materializer.MaterializeRequest{
				Workspace: "",
				Records:   records,
			})
			if err != nil {
				t.Errorf("empty workspace should not error: %v", err)
			}
		})
	}
}

func TestEdgeCases_EmptySkillsSlice(t *testing.T) {
	t.Parallel()
	m := &materializer.ClaudeMaterializer{}
	workspace := t.TempDir()
	records := testRecords(nil, nil)
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Args) != 0 {
		t.Errorf("expected no args for empty records, got %v", result.Args)
	}
}

func TestEdgeCases_MCPWithEnvRefs(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.ClaudeMaterializer{}
	server := capabilities.MCPServer{
		ID:        "env-server",
		Transport: capabilities.MCPTransportStdio,
		Command:   []string{"my-tool"},
		EnvRefs: map[string]string{
			"API_KEY": "MY_API_KEY",
		},
	}
	records := testRecords(nil, []capabilities.MCPServer{server})
	result, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mcpPath := filepath.Join(workspace, ".pandorx", "materialized", "claude", "mcp.json")
	data, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("MCP config not found: %v", err)
	}
	var config struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	entry, ok := config.MCPServers["env-server"].(map[string]any)
	if !ok {
		t.Fatal("env-server not found in MCP config")
	}
	env, ok := entry["env"].(map[string]any)
	if !ok {
		t.Fatal("env not found in MCP server entry")
	}
	if env["API_KEY"] != "${MY_API_KEY}" {
		t.Errorf("expected ${MY_API_KEY}, got %v", env["API_KEY"])
	}
	_ = result
}

func TestEdgeCases_MCPWithHTTPTransport(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	m := &materializer.ClaudeMaterializer{}
	server := capabilities.MCPServer{
		ID:        "http-server",
		Transport: capabilities.MCPTransportHTTP,
		URL:       "https://example.com/mcp",
	}
	records := testRecords(nil, []capabilities.MCPServer{server})
	_, err := m.Materialize(context.Background(), materializer.MaterializeRequest{
		Workspace: workspace,
		Records:   records,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	mcpPath := filepath.Join(workspace, ".pandorx", "materialized", "claude", "mcp.json")
	data, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("MCP config not found: %v", err)
	}
	var config struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	entry, ok := config.MCPServers["http-server"].(map[string]any)
	if !ok {
		t.Fatal("http-server not found in MCP config")
	}
	if entry["url"] != "https://example.com/mcp" {
		t.Errorf("expected url https://example.com/mcp, got %v", entry["url"])
	}
}
