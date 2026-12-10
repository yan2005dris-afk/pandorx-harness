package provisioner

import (
	"context"
	"errors"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// stubRunner records commands and optionally fails on a specific command.
type stubRunner struct {
	calls     []string
	failOn    string
	failError error
}

func (r *stubRunner) Run(_ context.Context, name string, args ...string) error {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if r.failOn != "" && strings.Contains(strings.Join(r.calls, " "), r.failOn) {
		return r.failError
	}
	return nil
}

func TestCheckStatusRemoteServers(t *testing.T) {
	servers := []governance.MCPServer{
		{ID: "context7", Transport: governance.MCPTransportHTTP, URL: "https://mcp.context7.com/mcp"},
	}
	svc := NewService(&stubRunner{})

	statuses := svc.CheckStatus(context.Background(), servers, nil)
	if len(statuses) != 1 {
		t.Fatalf("expected 1 status, got %d", len(statuses))
	}
	if statuses[0].Status != StatusRemote {
		t.Errorf("context7 should be remote, got %q", statuses[0].Status)
	}
}

func TestCheckStatusStdioInstalledAndMissing(t *testing.T) {
	servers := []governance.MCPServer{
		{ID: "codegraph", Transport: governance.MCPTransportStdio, Binary: "codegraph", InstallCommand: "npm install -g @codegraph/cli"},
		{ID: "pandorx", Transport: governance.MCPTransportStdio, Binary: "pandorx-nonexistent", InstallCommand: "go install ./..."},
	}
	svc := NewService(&stubRunner{})

	statuses := svc.CheckStatus(context.Background(), servers, nil)
	if len(statuses) != 2 {
		t.Fatalf("expected 2 statuses, got %d", len(statuses))
	}

	byID := map[string]ToolStatus{}
	for _, st := range statuses {
		byID[st.ID] = st
	}

	// codegraph may or may not be installed; just verify the shape.
	if byID["codegraph"].Kind != "mcp_server" {
		t.Errorf("expected kind mcp_server, got %q", byID["codegraph"].Kind)
	}
	if byID["codegraph"].Binary != "codegraph" {
		t.Errorf("expected binary codegraph, got %q", byID["codegraph"].Binary)
	}
	if byID["codegraph"].InstallCommand != "npm install -g @codegraph/cli" {
		t.Errorf("unexpected install command: %q", byID["codegraph"].InstallCommand)
	}

	// pandorx-nonexistent should be missing (binary not on PATH).
	if byID["pandorx"].Status != StatusMissing {
		t.Errorf("expected missing for pandorx, got %q", byID["pandorx"].Status)
	}
}

func TestCheckStatusSkills(t *testing.T) {
	skills := []governance.Skill{
		{ID: "impeccable", ProviderMetadata: map[string]string{"install": "npx impeccable install"}},
	}
	svc := NewService(&stubRunner{})

	statuses := svc.CheckStatus(context.Background(), nil, skills)
	if len(statuses) != 1 {
		t.Fatalf("expected 1 status, got %d", len(statuses))
	}
	if statuses[0].Kind != "skill" {
		t.Errorf("expected kind skill, got %q", statuses[0].Kind)
	}
	if statuses[0].InstallCommand != "npx impeccable install" {
		t.Errorf("unexpected install command: %q", statuses[0].InstallCommand)
	}
	if statuses[0].Status != StatusMissing {
		t.Errorf("expected missing for skill without path, got %q", statuses[0].Status)
	}
}

func TestInstallToolRunsCommand(t *testing.T) {
	runner := &stubRunner{}
	svc := NewService(runner)

	servers := []governance.MCPServer{
		{ID: "codegraph", Transport: governance.MCPTransportStdio, Binary: "codegraph", InstallCommand: "npm install -g @codegraph/cli"},
	}

	if err := svc.InstallTool(context.Background(), "codegraph", servers, nil); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	if len(runner.calls) != 1 || runner.calls[0] != "npm install -g @codegraph/cli" {
		t.Errorf("unexpected runner calls: %v", runner.calls)
	}
}

func TestInstallToolSkillProviderMetadata(t *testing.T) {
	runner := &stubRunner{}
	svc := NewService(runner)

	skills := []governance.Skill{
		{ID: "impeccable", ProviderMetadata: map[string]string{"install": "npx impeccable install"}},
	}

	if err := svc.InstallTool(context.Background(), "impeccable", nil, skills); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	if len(runner.calls) != 1 || runner.calls[0] != "npx impeccable install" {
		t.Errorf("unexpected runner calls: %v", runner.calls)
	}
}

func TestInstallToolRemoteServerFails(t *testing.T) {
	runner := &stubRunner{}
	svc := NewService(runner)

	servers := []governance.MCPServer{
		{ID: "context7", Transport: governance.MCPTransportHTTP, URL: "https://mcp.context7.com/mcp"},
	}

	if err := svc.InstallTool(context.Background(), "context7", servers, nil); err == nil {
		t.Fatal("expected error installing remote server")
	} else {
		t.Logf("expected error: %v", err)
	}
}

func TestInstallToolNotFound(t *testing.T) {
	runner := &stubRunner{}
	svc := NewService(runner)

	if err := svc.InstallTool(context.Background(), "nonexistent", nil, nil); err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestInstallToolRunnerError(t *testing.T) {
	runner := &stubRunner{failOn: "npm", failError: errors.New("npm not found")}
	svc := NewService(runner)

	servers := []governance.MCPServer{
		{ID: "codegraph", Transport: governance.MCPTransportStdio, Binary: "codegraph", InstallCommand: "npm install -g @codegraph/cli"},
	}

	if err := svc.InstallTool(context.Background(), "codegraph", servers, nil); err == nil {
		t.Fatal("expected error from runner failure")
	} else if !strings.Contains(err.Error(), "npm not found") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCheckStatusRecognizesEmbeddedRTKWithoutBinary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	svc := NewService(&stubRunner{})
	statuses := svc.CheckStatus(context.Background(), nil, []governance.Skill{
		{ID: "rtk", Source: "builtin:rtk", Path: "~/.agents/skills/rtk/SKILL.md"},
		{ID: "rtk", Source: "local:custom", Path: "~/custom/SKILL.md"},
	})
	if statuses[0].Status != StatusInstalled || statuses[1].Status != StatusMissing {
		t.Fatalf("unexpected status: %+v", statuses)
	}
}
