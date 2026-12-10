package apply_skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// Pandorx is CLI-only: the `pandorx mcp stdio` entry it published is taken
// out of the agents' MCP files. An entry the person edited stays; other
// servers are never touched.
func TestRetireOwnMCPServerRemovesOnlyTheUntouchedPandorxEntry(t *testing.T) {
	dir := t.TempDir()
	untouched := filepath.Join(dir, "untouched.json")
	edited := filepath.Join(dir, "edited.json")
	write := func(path string, servers map[string]any) {
		data, _ := json.Marshal(map[string]any{"mcpServers": servers})
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pandorx := map[string]any{"command": "pandorx", "args": []any{"mcp", "stdio"}}
	dbhub := map[string]any{"command": "pandorx", "args": []any{"mcp", "dbhub"}}
	write(untouched, map[string]any{"pandorx": pandorx, "dbhub": dbhub})
	write(edited, map[string]any{"pandorx": pandorx})

	digestOf := func(path string) string {
		data, _ := os.ReadFile(path)
		inspect, err := inspectMCPEntries(mcpFormatJSONServers, data)
		if err != nil {
			t.Fatal(err)
		}
		d, _ := inspect("pandorx")
		return d
	}
	records := []agents.PublishedMCPServer{
		{ID: "pandorx", Target: untouched, Digest: digestOf(untouched)},
		{ID: "pandorx", Target: edited, Digest: digestOf(edited)},
		{ID: "dbhub", Target: untouched, Digest: "kept-as-is"},
	}
	// The person edits the second file after publication.
	write(edited, map[string]any{"pandorx": map[string]any{"command": "pandorx", "args": []any{"mcp", "stdio", "--mine"}}})

	s := &Service{}
	report := &Report{}
	kept, err := s.retireOwnMCPServer(Request{}, agents.AgentClaude, records, report, &undoList{})
	if err != nil {
		t.Fatal(err)
	}

	read := func(path string) map[string]any {
		data, _ := os.ReadFile(path)
		var doc map[string]map[string]any
		_ = json.Unmarshal(data, &doc)
		return doc["mcpServers"]
	}
	if got := read(untouched); got["pandorx"] != nil || got["dbhub"] == nil {
		t.Fatalf("untouched file = %v, want pandorx removed and dbhub kept", got)
	}
	if read(edited)["pandorx"] == nil {
		t.Fatal("an edited pandorx entry must stay")
	}
	if len(kept) != 2 || kept[0].Target != edited || kept[1].ID != "dbhub" {
		t.Fatalf("records kept = %+v, want the edited pandorx and dbhub", kept)
	}
	if len(report.Skipped) != 1 || len(report.Removed) == 0 {
		t.Fatalf("report = skipped %+v removed %+v", report.Skipped, report.Removed)
	}
}

func TestRetireOwnMCPServerRemovesCodexTOMLEntry(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, ".codex", "config.toml")
	contents := []byte("model = \"fixture\"\n\n[mcp_servers.pandorx]\ncommand = \"pandorx\"\nargs = [\"mcp\", \"stdio\"]\n\n[mcp_servers.dbhub]\ncommand = \"dbhub\"\n")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	inspect, err := inspectMCPEntries(mcpFormatCodexTOML, contents)
	if err != nil {
		t.Fatal(err)
	}
	digest, exists := inspect("pandorx")
	if !exists {
		t.Fatal("fixture has no pandorx section")
	}

	service := &Service{}
	report := &Report{}
	_, err = service.retireOwnMCPServer(Request{}, agents.AgentCodex,
		[]agents.PublishedMCPServer{{ID: "pandorx", Target: target, Digest: digest}}, report, &undoList{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), "[mcp_servers.pandorx]") || !strings.Contains(string(after), "[mcp_servers.dbhub]") {
		t.Fatalf("Codex config after retirement = %s, want only pandorx removed", after)
	}
}

func TestPreserveRetiredMCPDoesNotDuplicateOwnServerWarning(t *testing.T) {
	report := &Report{Skipped: []Skipped{{Agent: agents.AgentClaude, Skill: "pandorx", Reason: "edited entry retained"}}}
	service := &Service{}
	previous := []agents.PublishedMCPServer{{ID: "pandorx", Target: filepath.Join(t.TempDir(), ".claude.json")}}
	got := service.preserveRetiredMCP(Request{}, agentPlan{
		id: agents.AgentClaude, home: filepath.Dir(previous[0].Target), mechanism: mechanisms[agents.AgentClaude],
	}, nil, []string{"pandorx"}, previous, report)
	if len(got) != 1 || len(report.Skipped) != 1 {
		t.Fatalf("preserved records = %+v, warnings = %+v; want one record and one warning", got, report.Skipped)
	}
}
