package apply_skills

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func retiredMCPManifest(target string) agents.Manifest {
	managed := mcpServerEntry{Command: "dbhub", Args: []string{"serve"}, Type: "stdio"}
	collision := mcpServerEntry{URL: "https://mcp.deepwiki.com/mcp", Type: "http"}
	return agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{Agents: []agents.AgentID{agents.AgentAntigravity}, MCPServers: []string{"dbhub", "deepwiki", "docs-server"}},
			Published: map[agents.AgentID]agents.PublishedAgent{agents.AgentAntigravity: {MCPServers: []agents.PublishedMCPServer{
				publishedMCPRecord("dbhub", target, managed),
				publishedMCPRecord("deepwiki", target, collision),
			}}},
		},
	}
}

func publishedMCPRecord(id, target string, entry mcpServerEntry) agents.PublishedMCPServer {
	digest, _ := entryDigestJSONServers(entry)
	return agents.PublishedMCPServer{ID: id, Target: target, Scope: string(ScopeMachine), Digest: digest}
}

func writeMCPJSONConfig(t *testing.T, path string, servers map[string]any) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"mcpServers": servers, "theme": "dark"})
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func readMCPJSONConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		MCPServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	return document.MCPServers
}

type mutateConfigOnManifestWrite struct {
	*fakeManifest
	target   string
	contents []byte
}

func (m mutateConfigOnManifestWrite) Write(_ context.Context, _ agents.Manifest) error {
	if err := os.WriteFile(m.target, m.contents, 0o600); err != nil {
		return err
	}
	return errors.New("injected manifest write failure")
}

func testApplyAndSyncRetirement(t *testing.T, syncEnabled bool) {
	t.Helper()
	action := "apply"
	if syncEnabled {
		action = "sync"
	}
	home := t.TempDir()
	target := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	own := mcpServerEntry{Command: "pandorx", Args: []string{"mcp", "stdio"}, Type: "stdio"}
	writeMCPJSONConfig(t, target, map[string]any{
		"pandorx":  map[string]any{"command": own.Command, "args": own.Args, "type": own.Type},
		"dbhub":    map[string]any{"command": "dbhub", "args": []string{"serve"}, "type": "stdio"},
		"deepwiki": map[string]any{"url": "https://personal.example/mcp", "type": "http"},
		"personal": map[string]any{"command": "my-tool"},
	})
	manifestValue := retiredMCPManifest(target)
	manifestValue.Global.Targets.MCPServers = append(manifestValue.Global.Targets.MCPServers, "pandorx")
	previous := manifestValue.Global.Published[agents.AgentAntigravity]
	previous.MCPServers = append(previous.MCPServers, publishedMCPRecord("pandorx", target, own))
	projectTarget := filepath.Join(home, "project", ".gemini", "config", "mcp_config.json")
	projectRecord := publishedMCPRecord("docs-server", projectTarget, mcpServerEntry{Command: "docs-server", Type: "stdio"})
	projectRecord.Scope = string(ScopeProject)
	previous.MCPServers = append(previous.MCPServers, projectRecord)
	manifestValue.Global.Published[agents.AgentAntigravity] = previous
	manifest := &fakeManifest{manifest: manifestValue}
	catalog := fakeCatalog{servers: []governance.MCPServer{
		{ID: "docs-server", Transport: governance.MCPTransportStdio, Command: []string{"docs-server", "mcp", "serve"}},
		{ID: "pandorx", Transport: governance.MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}},
	}}
	env := fakeEnvironment{home: home}
	var apply func(context.Context, Request) error
	if syncEnabled {
		service := NewSyncService(manifest, catalog, env, agents.Registry())
		apply = func(ctx context.Context, req Request) error {
			_, err := service.Sync(ctx, req)
			return err
		}
	} else {
		service := NewService(manifest, catalog, env, agents.Registry())
		apply = func(ctx context.Context, req Request) error {
			_, err := service.Apply(ctx, req)
			return err
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		if err := apply(context.Background(), Request{}); err != nil {
			t.Fatalf("%s %d: %v", action, attempt+1, err)
		}
		servers := readMCPJSONConfig(t, target)
		for id, wantPresent := range map[string]bool{"pandorx": false, "dbhub": true, "deepwiki": true, "personal": true, "docs-server": true} {
			_, present := servers[id]
			if present != wantPresent {
				t.Errorf("%s %d: %s present = %t, want %t", action, attempt+1, id, present, wantPresent)
			}
		}
		if !slices.ContainsFunc(manifest.manifest.Global.Published[agents.AgentAntigravity].MCPServers, func(record agents.PublishedMCPServer) bool {
			return record.ID == "docs-server" && record.Target == projectTarget
		}) {
			t.Fatalf("project-scope ownership was lost on %s %d", action, attempt+1)
		}
	}
}

func TestApplyRetiresOnlyUnchangedManagedMCPEntries(t *testing.T) {
	testApplyAndSyncRetirement(t, false)
}

func TestSyncRetiresOnlyUnchangedManagedMCPEntries(t *testing.T) {
	testApplyAndSyncRetirement(t, true)
}

func TestRevertPreservesEditedMCPEntry(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	writeMCPJSONConfig(t, target, map[string]any{
		"dbhub":    map[string]any{"command": "personal-dbhub", "type": "stdio"},
		"personal": map[string]any{"command": "my-tool"},
	})
	manifest := retiredMCPManifest(target)
	service := NewService(&fakeManifest{manifest: manifest}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	if _, err := service.Revert(context.Background(), Request{}); err != nil {
		t.Fatalf("revert: %v", err)
	}
	servers := readMCPJSONConfig(t, target)
	if _, exists := servers["dbhub"]; !exists {
		t.Fatal("revert removed the manually edited dbhub entry")
	}
	if _, exists := servers["personal"]; !exists {
		t.Fatal("revert removed the unrelated personal server")
	}
}

func TestRevertMCPManifestFailureRollsBack(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	before := writeMCPJSONConfig(t, target, map[string]any{
		"dbhub": map[string]any{"command": "dbhub", "args": []string{"serve"}, "type": "stdio"},
	})
	store := &fakeManifest{manifest: retiredMCPManifest(target)}
	service := NewService(store, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())
	service.manifest = failingMCPManifest{store}

	if _, err := service.Revert(context.Background(), Request{}); err == nil {
		t.Fatal("revert succeeded despite a manifest write failure")
	}
	after, err := os.ReadFile(target)
	if err != nil || string(after) != string(before) {
		t.Fatalf("config after failed manifest write = %q, err %v; want original", after, err)
	}
	if len(store.manifest.Global.Published[agents.AgentAntigravity].MCPServers) != 2 {
		t.Fatalf("manifest ownership changed after failed write: %+v", store.manifest.Global.Published)
	}
}

func TestApplyNoOpRetirementPreservesLaterMCPEdit(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	writeMCPJSONConfig(t, target, map[string]any{
		"deepwiki": map[string]any{"url": "https://personal.example/mcp", "type": "http"},
	})
	manifestValue := retiredMCPManifest(target)
	manifestValue.Global.Targets.MCPServers = []string{"dbhub", "deepwiki"}
	store := &fakeManifest{manifest: manifestValue}
	edited, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"deepwiki": map[string]any{"url": "https://later.example/mcp", "type": "http"},
			"personal": map[string]any{"command": "my-tool"},
		},
		"theme": "later",
	})
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())
	service.manifest = mutateConfigOnManifestWrite{fakeManifest: store, target: target, contents: append(edited, '\n')}

	if _, err := service.Apply(context.Background(), Request{}); err == nil {
		t.Fatal("apply succeeded despite a manifest write failure")
	}
	after, err := os.ReadFile(target)
	if err != nil || string(after) != string(append(edited, '\n')) {
		t.Fatalf("MCP config after failed no-op apply = %q, err %v; want later edit", after, err)
	}
}

func TestRevertMCPPartialFailureCanRetry(t *testing.T) {
	home := t.TempDir()
	first := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	firstBefore := writeMCPJSONConfig(t, first, map[string]any{
		"dbhub": map[string]any{"command": "dbhub", "args": []string{"serve"}, "type": "stdio"},
	})
	second := filepath.Join(home, "blocked-target")
	if err := os.Mkdir(second, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := retiredMCPManifest(first)
	secondRecord := publishedMCPRecord("codegraph", second, mcpServerEntry{URL: "https://codegraph.example/mcp", Type: "http"})
	previous := manifest.Global.Published[agents.AgentAntigravity]
	previous.MCPServers = append(previous.MCPServers, secondRecord)
	manifest.Global.Published[agents.AgentAntigravity] = previous
	store := &fakeManifest{manifest: manifest}
	service := NewService(store, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	if _, err := service.Revert(context.Background(), Request{}); err == nil {
		t.Fatal("revert succeeded despite a directory used as the second config file")
	}
	afterFailure, err := os.ReadFile(first)
	if err != nil || string(afterFailure) != string(firstBefore) {
		t.Fatalf("first config after failed partial revert = %q, err %v; want original", afterFailure, err)
	}
	if len(store.manifest.Global.Published[agents.AgentAntigravity].MCPServers) != 3 {
		t.Fatalf("manifest ownership changed after failed revert: %+v", store.manifest.Global.Published)
	}

	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	writeMCPJSONConfig(t, second, map[string]any{
		"codegraph": map[string]any{"url": "https://codegraph.example/mcp", "type": "http"},
	})
	if _, err := service.Revert(context.Background(), Request{}); err != nil {
		t.Fatalf("retry revert: %v", err)
	}
	for path, id := range map[string]string{first: "dbhub", second: "codegraph"} {
		if _, exists := readMCPJSONConfig(t, path)[id]; exists {
			t.Errorf("retry left managed %s entry in %s", id, path)
		}
	}
	if len(store.manifest.Global.Published) != 0 {
		t.Fatalf("manifest still reports published agents after retry: %+v", store.manifest.Global.Published)
	}
}
