package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	fsadapter "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/fs"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

const mcpReportSecret = "fixture-secret-must-not-appear-in-reports"

type legacyJSONMCPEntry struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	URL     string            `json:"url,omitempty"`
	Type    string            `json:"type,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

func executePandorxForMCPTest(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var output bytes.Buffer
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs(args)
	root.SilenceErrors = true
	root.SilenceUsage = true
	err := root.ExecuteContext(context.Background())
	return output.String(), err
}

func enterMCPTestWorkspace(t *testing.T, workspace string) {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
}

// pre460FixturePath is resolved at package init, while the working directory
// is still the package directory: the tests later chdir into a workspace, and
// runtime.Caller returns a module path under -trimpath.
var pre460FixturePath, _ = filepath.Abs(filepath.Join("testdata", "pre-460-mcp-catalog.json"))

func seedPre460MCPFixture(t *testing.T, home string) {
	t.Helper()
	data, err := os.ReadFile(pre460FixturePath)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Servers []governance.MCPServer `json:"servers"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	sink, err := orchsqlite.OpenGlobalCatalog(home)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	service, err := manage_capabilities.NewService(sink)
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range fixture.Servers {
		if err := service.RegisterMCPServer(context.Background(), server); err != nil {
			t.Fatalf("seed pre-#460 MCP %q: %v", server.ID, err)
		}
	}
}

func writeMCPTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mcpTestDigest(contents []byte) string {
	sum := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func legacyJSONPublishedMCP(id, target string, entry legacyJSONMCPEntry) agents.PublishedMCPServer {
	data, _ := json.Marshal(entry)
	return agents.PublishedMCPServer{ID: id, Target: target, Scope: "machine", Digest: mcpTestDigest(data)}
}

func legacyCodexPublishedMCP(id, target string, entries map[string]string) agents.PublishedMCPServer {
	return agents.PublishedMCPServer{
		ID: id, Target: target, Scope: "machine",
		Digest: mcpTestDigest([]byte(fsadapter.FormatBlock(id, entries))),
	}
}

func TestCLIUpgradePreservesRetiredNativeMCPs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent agents.AgentID
	}{
		{name: "antigravity-json", agent: agents.AgentAntigravity},
		{name: "codex-toml", agent: agents.AgentCodex},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("PANDORX_HOME", home)
			workspace := filepath.Join(t.TempDir(), "workspace")

			output, err := executePandorxForMCPTest(t, "init", workspace, "--bare")
			if err != nil {
				t.Fatalf("init: %v\n%s", err, output)
			}
			enterMCPTestWorkspace(t, workspace)
			seedPre460MCPFixture(t, home)

			antigravityPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
			codexPath := filepath.Join(home, ".codex", "config.toml")
			agyManaged := legacyJSONMCPEntry{Command: "npx", Args: []string{"-y", "@bytebase/dbhub@latest", "--transport", "stdio", "--dsn", "${DATABASE_URL}"}, Type: "stdio"}
			agyAmbiguous := legacyJSONMCPEntry{URL: "https://mcp.deepwiki.com/mcp", Type: "http"}
			agyEditedBefore := legacyJSONMCPEntry{Command: "codegraph", Args: []string{"serve", "--mcp"}, Type: "stdio"}
			agyEditedNow := legacyJSONMCPEntry{Command: "personal-codegraph", Type: "stdio"}
			codexManaged := map[string]string{"url": "https://mcp.context7.com/mcp"}
			codexAmbiguous := map[string]string{"command": "npx", "args": `["-y", "@bytebase/dbhub@latest", "--transport", "stdio", "--dsn", "${DATABASE_URL}"]`}
			codexEditedBefore := map[string]string{"command": "codegraph", "args": `["serve", "--mcp"]`}

			var published map[agents.AgentID]agents.PublishedAgent
			var targets agents.ManifestTargets
			if tc.agent == agents.AgentAntigravity {
				writeMCPTestFile(t, antigravityPath, `{
  "mcpServers": {
    "dbhub": {"command":"npx","args":["-y","@bytebase/dbhub@latest","--transport","stdio","--dsn","${DATABASE_URL}"],"type":"stdio"},
    "deepwiki": {"url":"https://mcp.deepwiki.com/mcp","type":"http"},
    "codegraph": {"command":"personal-codegraph","type":"stdio"},
    "personal": {"command":"local-tool","env":{"TOKEN":"`+mcpReportSecret+`"}}
  },
  "theme": "dark"
}`)
				published = map[agents.AgentID]agents.PublishedAgent{tc.agent: {MCPServers: []agents.PublishedMCPServer{
					legacyJSONPublishedMCP("dbhub", antigravityPath, agyManaged),
					legacyJSONPublishedMCP("deepwiki", antigravityPath, agyAmbiguous),
					legacyJSONPublishedMCP("codegraph", antigravityPath, agyEditedBefore),
				}}}
				targets = agents.ManifestTargets{
					Agents: []agents.AgentID{tc.agent}, MCPServers: []string{"dbhub", "pandorx"},
					AgentMCPServers: map[agents.AgentID][]string{tc.agent: {"dbhub", "pandorx"}},
				}
			} else {
				writeMCPTestFile(t, codexPath, `model = "fixture-model"

[mcp_servers.context7]
url = "https://mcp.context7.com/mcp"

[mcp_servers.dbhub]
args = ["-y", "@bytebase/dbhub@latest", "--transport", "stdio", "--dsn", "${DATABASE_URL}"]
command = "npx"

[mcp_servers.codegraph]
command = "personal-codegraph"

[mcp_servers.personal]
command = "local-tool"
`)
				published = map[agents.AgentID]agents.PublishedAgent{tc.agent: {MCPServers: []agents.PublishedMCPServer{
					legacyCodexPublishedMCP("context7", codexPath, codexManaged),
					legacyCodexPublishedMCP("dbhub", codexPath, codexAmbiguous),
					legacyCodexPublishedMCP("codegraph", codexPath, codexEditedBefore),
				}}}
				targets = agents.ManifestTargets{
					Agents: []agents.AgentID{tc.agent}, MCPServers: []string{"context7", "pandorx"},
					AgentMCPServers: map[agents.AgentID][]string{tc.agent: {"context7", "pandorx"}},
				}
			}
			manifest := agents.Manifest{Version: 2, Global: agents.ManifestScope{Targets: targets, Published: published}}
			manifestStore := agentsfs.NewManifestStoreFS()
			manifestStore.HomeDir = home
			if err := manifestStore.Write(t.Context(), manifest); err != nil {
				t.Fatal(err)
			}
			providerConfigPath := antigravityPath
			if tc.agent == agents.AgentCodex {
				providerConfigPath = codexPath
			}
			beforeInit, err := os.ReadFile(providerConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			output, err = executePandorxForMCPTest(t, "init", workspace, "--bare")
			if err != nil {
				t.Fatalf("repeated init: %v\n%s", err, output)
			}
			afterInit, err := os.ReadFile(providerConfigPath)
			if err != nil || !bytes.Equal(beforeInit, afterInit) {
				t.Fatalf("repeated init changed native MCP config: %v", err)
			}

			var outputLog strings.Builder
			run := func(args ...string) string {
				t.Helper()
				output, err := executePandorxForMCPTest(t, args...)
				if err != nil {
					t.Fatalf("pandorx %s: %v\n%s", strings.Join(args, " "), err, output)
				}
				if strings.Contains(output, mcpReportSecret) {
					t.Fatalf("pandorx %s leaked a configuration value in its report", strings.Join(args, " "))
				}
				outputLog.WriteString(output)
				return output
			}
			firstSync := run("sync")
			if !strings.Contains(firstSync, "dbhub") && tc.agent == agents.AgentAntigravity {
				t.Fatalf("sync did not report the retired selection: %s", firstSync)
			}
			if !strings.Contains(firstSync, "context7") && tc.agent == agents.AgentCodex {
				t.Fatalf("sync did not report the retired selection: %s", firstSync)
			}
			run("sync")
			run("apply")
			run("apply")

			stored, _, err := manifestStore.Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			selectedLegacy := "dbhub"
			if tc.agent == agents.AgentCodex {
				selectedLegacy = "context7"
			}
			if !slices.Contains(stored.Global.Targets.MCPServers, selectedLegacy) || !slices.Contains(stored.Global.Targets.MCPServers, "pandorx") {
				t.Fatalf("the explicit selection was lost: %+v", stored.Global.Targets)
			}
			if !slices.Contains(stored.Global.Targets.AgentMCPServers[tc.agent], selectedLegacy) {
				t.Fatalf("the provider-specific explicit selection was lost: %+v", stored.Global.Targets.AgentMCPServers)
			}
			if len(stored.Global.Published[tc.agent].MCPServers) < 3 {
				t.Fatalf("published history was discarded: %+v", stored.Global.Published[tc.agent].MCPServers)
			}

			if tc.agent == agents.AgentAntigravity {
				var config struct {
					MCPServers map[string]legacyJSONMCPEntry `json:"mcpServers"`
				}
				readJSON := func() []byte {
					data, err := os.ReadFile(antigravityPath)
					if err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(data, &config); err != nil {
						t.Fatal(err)
					}
					return data
				}
				before := readJSON()
				for _, id := range []string{"dbhub", "deepwiki", "personal"} {
					if _, ok := config.MCPServers[id]; !ok {
						t.Errorf("Antigravity config lost %s", id)
					}
				}
				if dbhub := config.MCPServers["dbhub"]; dbhub.Command != "npx" || !slices.Equal(dbhub.Args, []string{"-y", "@bytebase/dbhub@latest", "--transport", "stdio", "--dsn", "${DATABASE_URL}"}) {
					t.Errorf("DBHub is not configured through its official package: %+v", dbhub)
				}
				if _, exists := config.MCPServers["pandorx"]; exists {
					t.Errorf("Antigravity config still publishes the retired pandorx server")
				}
				if got := config.MCPServers["codegraph"].Command; got != agyEditedNow.Command {
					t.Errorf("manual edit changed to %q", got)
				}
				run("apply")
				after, err := os.ReadFile(antigravityPath)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("repeated apply changed JSON config: %v", err)
				}
				delete(config.MCPServers, "dbhub")
				data, err := json.MarshalIndent(map[string]any{"mcpServers": config.MCPServers, "theme": "dark"}, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(antigravityPath, append(data, '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				run("sync")
				run("apply")
				readJSON()
				if _, exists := config.MCPServers["dbhub"]; exists {
					t.Fatal("an explicitly removed retired MCP was reinstalled")
				}
			} else {
				before, err := os.ReadFile(codexPath)
				if err != nil {
					t.Fatal(err)
				}
				for _, section := range []string{"[mcp_servers.context7]", "[mcp_servers.dbhub]", "[mcp_servers.personal]"} {
					if !strings.Contains(string(before), section) {
						t.Errorf("Codex config lost %s", section)
					}
				}
				if !strings.Contains(string(before), `command = "npx"`) || !strings.Contains(string(before), `"@bytebase/dbhub@latest"`) {
					t.Errorf("Codex DBHub entry does not use the official package:\n%s", before)
				}
				if strings.Contains(string(before), "[mcp_servers.pandorx]") {
					t.Errorf("Codex config still publishes the retired pandorx server")
				}
				if !strings.Contains(string(before), `command = "personal-codegraph"`) {
					t.Errorf("Codex manual edit was not preserved:\n%s", before)
				}
				run("apply")
				after, err := os.ReadFile(codexPath)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("repeated apply changed TOML config: %v", err)
				}
				contents := strings.Replace(string(before), "[mcp_servers.context7]\nurl = \"https://mcp.context7.com/mcp\"\n", "", 1)
				if contents == string(before) {
					t.Fatal("test could not remove the selected Codex MCP")
				}
				writeMCPTestFile(t, codexPath, contents)
				run("sync")
				run("apply")
				after, err = os.ReadFile(codexPath)
				if err != nil || strings.Contains(string(after), "[mcp_servers.context7]") {
					t.Fatalf("an explicitly removed retired Codex MCP was reinstalled: %v\n%s", err, after)
				}
			}

			run("apply", "--revert")
			if strings.Contains(outputLog.String(), mcpReportSecret) {
				t.Fatal("a CLI report leaked a configuration value")
			}
			if tc.agent == agents.AgentAntigravity {
				data, err := os.ReadFile(antigravityPath)
				if err != nil {
					t.Fatal(err)
				}
				var config struct {
					MCPServers map[string]legacyJSONMCPEntry `json:"mcpServers"`
				}
				if err := json.Unmarshal(data, &config); err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{"dbhub", "deepwiki", "pandorx"} {
					if _, exists := config.MCPServers[id]; exists {
						t.Errorf("explicit revert left unchanged %s published", id)
					}
				}
				for _, id := range []string{"codegraph", "personal"} {
					if _, exists := config.MCPServers[id]; !exists {
						t.Errorf("explicit revert removed protected %s entry", id)
					}
				}
			} else {
				data, err := os.ReadFile(codexPath)
				if err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{"context7", "dbhub", "pandorx"} {
					if strings.Contains(string(data), "[mcp_servers."+id+"]") {
						t.Errorf("explicit revert left unchanged %s published", id)
					}
				}
				for _, section := range []string{"[mcp_servers.codegraph]", "[mcp_servers.personal]"} {
					if !strings.Contains(string(data), section) {
						t.Errorf("explicit revert removed protected %s entry", section)
					}
				}
			}
		})
	}
}

func TestCLIRevertMCPPartialFailureRollsBackAndRetriesJSONAndTOML(t *testing.T) {
	cases := []struct {
		name     string
		agent    agents.AgentID
		id       string
		machine  string
		project  string
		contents string
		digest   string
	}{
		{
			name: "antigravity-json", agent: agents.AgentAntigravity, id: "deepwiki",
			machine: ".gemini/config/mcp_config.json", project: ".agents/mcp_config.json",
			contents: `{"mcpServers":{"deepwiki":{"url":"https://mcp.deepwiki.com/mcp","type":"http"},"personal":{"command":"local"}}}` + "\n",
			digest:   legacyJSONPublishedMCP("deepwiki", "", legacyJSONMCPEntry{URL: "https://mcp.deepwiki.com/mcp", Type: "http"}).Digest,
		},
		{
			name: "codex-toml", agent: agents.AgentCodex, id: "context7",
			machine: ".codex/config.toml", project: ".codex/config.toml",
			contents: "[mcp_servers.context7]\nurl = \"https://mcp.context7.com/mcp\"\n\n[other]\nkey = \"value\"\n",
			digest:   legacyCodexPublishedMCP("context7", "", map[string]string{"url": "https://mcp.context7.com/mcp"}).Digest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("PANDORX_HOME", home)
			workspace := filepath.Join(t.TempDir(), "workspace")
			if output, err := executePandorxForMCPTest(t, "init", workspace, "--bare"); err != nil {
				t.Fatalf("init: %v\n%s", err, output)
			}
			enterMCPTestWorkspace(t, workspace)

			machinePath := filepath.Join(home, filepath.FromSlash(tc.machine))
			projectPath := filepath.Join(workspace, filepath.FromSlash(tc.project))
			writeMCPTestFile(t, machinePath, tc.contents)
			if err := os.MkdirAll(projectPath, 0o700); err != nil {
				t.Fatal(err)
			}
			manifest := agents.Manifest{Version: 2, Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{Agents: []agents.AgentID{tc.agent}},
				Published: map[agents.AgentID]agents.PublishedAgent{tc.agent: {MCPServers: []agents.PublishedMCPServer{
					{ID: tc.id, Target: machinePath, Scope: "machine", Digest: tc.digest},
					{ID: tc.id, Target: projectPath, Scope: "project", Digest: tc.digest},
				}}},
			}}
			store := agentsfs.NewManifestStoreFS()
			store.HomeDir = home
			if err := store.Write(t.Context(), manifest); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(machinePath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := executePandorxForMCPTest(t, "apply", "--revert"); err == nil {
				t.Fatal("revert succeeded despite a directory used as the project config")
			}
			afterFailure, err := os.ReadFile(machinePath)
			if err != nil || !bytes.Equal(before, afterFailure) {
				t.Fatalf("partial revert did not roll back machine config: %v\n%s", err, afterFailure)
			}
			stored, _, err := store.Read(t.Context())
			if err != nil || len(stored.Global.Published[tc.agent].MCPServers) != 2 {
				t.Fatalf("failed revert lost ownership needed for retry: %+v, %v", stored.Global.Published, err)
			}

			if err := os.Remove(projectPath); err != nil {
				t.Fatal(err)
			}
			writeMCPTestFile(t, projectPath, tc.contents)
			if output, err := executePandorxForMCPTest(t, "apply", "--revert"); err != nil {
				t.Fatalf("retry revert: %v\n%s", err, output)
			}
			for _, path := range []string{machinePath, projectPath} {
				contents, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(contents), tc.id) {
					t.Errorf("retry left %s in %s", tc.id, path)
				}
			}
			stored, _, err = store.Read(t.Context())
			if err != nil || len(stored.Global.Published) != 0 {
				t.Fatalf("successful retry retained manifest ownership: %+v, %v", stored.Global.Published, err)
			}
		})
	}
}
