package capabilities

import (
	"strings"
	"testing"
)

// TestTheMenuHasNoDeepWiki also pins that pandorx itself is the only offer.
func TestTheMenuHasNoDeepWiki(t *testing.T) {
	want := map[string]bool{
		"pandorx":  true, // Pandorx is CLI-only: its own MCP server is retired too.
		"context7": true, "engram": true, "codegraph": true,
		"codebase-memory": true, "dbhub": true, "deepwiki": true,
	}
	seen := map[string]bool{}
	preRecommended := map[string]bool{}
	for _, server := range RetiredMCPServers() {
		if !want[server.ID] {
			t.Errorf("unexpected retired MCP server %q", server.ID)
		}
		seen[server.ID] = true
		if server.ID == "deepwiki" && server.Recommended {
			t.Error("deepwiki was never a recommended offer")
		}
		if !server.Recommended && server.Binary == "" && server.InstallCommand == "" && server.Dependencies == nil {
			preRecommended[server.ID] = true
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("previous offer %q is missing from the retirement catalog", id)
		}
	}
	for _, id := range []string{"deepwiki", "engram", "codegraph", "codebase-memory"} {
		if !preRecommended[id] {
			t.Errorf("pre-Recommended definition for %q is missing", id)
		}
	}
}

// TestTheShippedServersAreValid pins that the menu pandorx ships can be
// registered as it is.
func TestTheShippedServersAreValid(t *testing.T) {
	for _, server := range RetiredMCPServers() {
		if err := server.Validate(); err != nil {
			t.Errorf("the shipped server %q is not valid: %v", server.ID, err)
		}
	}
}

// TestCodegraphInstallCommand points at the verified npm package.
//
// The old value "@codegraph/cli" was never published; the real package is
// "@colbymchenry/codegraph". This test pins the correction so it never
// regresses.
func TestCodegraphInstallCommand(t *testing.T) {
	servers := RetiredMCPServers()
	var found *MCPServer
	for i, s := range servers {
		if s.ID == "codegraph" {
			found = &servers[i]
			break
		}
	}
	if found == nil {
		t.Fatal("codegraph is not in the retirement catalog")
	}
	if found.InstallCommand == "" {
		t.Error("codegraph has no InstallCommand")
	}
	if found.InstallCommand == "npm install -g @codegraph/cli" {
		t.Error("current codegraph still points at the unverified package @codegraph/cli")
	}
	if len(found.Dependencies) == 0 {
		t.Error("codegraph has no Dependencies listed")
	}
	legacyInstaller := false
	for _, server := range servers {
		if server.ID == "codegraph" && server.InstallCommand == "npm install -g @codegraph/cli" {
			legacyInstaller = true
		}
	}
	if !legacyInstaller {
		t.Error("the CodeGraph installer distributed before 984ace5 is missing")
	}
}

// TestEngramInstallCommand pins that engram has a Go-based install recipe.
//
// Engram is a Go binary from the Gentleman ecosystem; the official install
// path is `go install github.com/Gentleman-Programming/engram/v3/cmd/engram@latest`.
func TestEngramInstallCommand(t *testing.T) {
	servers := RetiredMCPServers()
	var found *MCPServer
	for i, s := range servers {
		if s.ID == "engram" {
			found = &servers[i]
			break
		}
	}
	if found == nil {
		t.Fatal("engram is not in the retirement catalog")
	}
	if found.InstallCommand == "" {
		t.Error("engram has no InstallCommand")
	}
	if found.InstallCommand != "" {
		if !strings.Contains(found.InstallCommand, "engram") {
			t.Errorf("engram InstallCommand %q does not mention engram", found.InstallCommand)
		}
		if len(found.Dependencies) == 0 {
			t.Error("engram has an InstallCommand but no Dependencies listed")
		}
	}
	legacyInstaller := false
	for _, server := range servers {
		if server.ID == "engram" && server.Binary == "engram" && server.InstallCommand == "" && server.Dependencies == nil {
			legacyInstaller = true
		}
	}
	if !legacyInstaller {
		t.Error("the Engram definition distributed before 984ace5 is missing")
	}
}

func TestDbhubRetirementRecognizesBothLegacyCommands(t *testing.T) {
	commands := map[string]bool{}
	for _, server := range RetiredMCPServers() {
		if server.ID == "dbhub" {
			commands[strings.Join(server.Command, " ")] = true
		}
	}
	if !commands["dbhub"] || !commands["npx -y @bytebase/dbhub@latest --transport stdio"] {
		t.Fatalf("unexpected DBHub commands: %v", commands)
	}
}
