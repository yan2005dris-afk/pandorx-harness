package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

func executeCapability(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var output bytes.Buffer
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs(args)
	err := root.Execute()
	return output.String(), err
}

func TestCapabilityRegisterListAndShow(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "catalog.db")
	file := filepath.Join(dir, "skill.yaml")
	if err := os.WriteFile(file, []byte("id: lint\nversion: 1.0.0\ndescription: Check code\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := executeCapability(t, "capability", "--db", db, "skill", "register", "--file", file)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if !strings.Contains(out, `"id": "lint"`) {
		t.Fatalf("register output = %s", out)
	}

	out, err = executeCapability(t, "capability", "--db", db, "skill", "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, `"version": "1.0.0"`) {
		t.Fatalf("list output = %s", out)
	}

	out, err = executeCapability(t, "capability", "--db", db, "skill", "show", "lint")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, `"description": "Check code"`) {
		t.Fatalf("show output = %s", out)
	}
}

func TestCapabilityUpdateAndDelete(t *testing.T) {
	tests := []struct {
		name, kind, initial, updated string
	}{
		{"skill", "skill", "id: lint\nversion: 1\ndescription: old\n", "id: lint\nversion: 2\ndescription: new\n"},
		{"profile", "profile", "id: coder\nversion: 1\n", "id: coder\nversion: 2\nmodel: opus\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			db := filepath.Join(dir, "catalog.db")
			initial, updated := filepath.Join(dir, "initial.yaml"), filepath.Join(dir, "updated.yaml")
			if err := os.WriteFile(initial, []byte(tt.initial), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(updated, []byte(tt.updated), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := executeCapability(t, "capability", "--db", db, tt.kind, "register", "--file", initial); err != nil {
				t.Fatal(err)
			}
			if _, err := executeCapability(t, "capability", "--db", db, tt.kind, "update", "--file", updated); err != nil {
				t.Fatal(err)
			}
			if out, err := executeCapability(t, "capability", "--db", db, tt.kind, "show", strings.Split(tt.updated, "\n")[0][4:]); err != nil || !strings.Contains(out, `"version": "2"`) {
				t.Fatalf("show after update = %s, %v", out, err)
			}
			id := strings.Split(tt.updated, "\n")[0][4:]
			if _, err := executeCapability(t, "capability", "--db", db, tt.kind, "delete", id); err != nil {
				t.Fatal(err)
			}
			if _, err := executeCapability(t, "capability", "--db", db, tt.kind, "show", id); err == nil {
				t.Fatal("expected deleted capability to be absent")
			}
		})
	}
}

func TestCapabilityDoesNotRegisterMCPServerCommands(t *testing.T) {
	for _, command := range newCapabilityCmd().Commands() {
		if command.Name() == "mcp-server" {
			t.Fatal("capability still exposes MCP server CRUD")
		}
	}
}

func TestCapabilityHelpHidesExternalMCPManagement(t *testing.T) {
	capabilityHelp, err := executeCapability(t, "capability", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"mcp-server", "probe"} {
		if strings.Contains(capabilityHelp, forbidden) {
			t.Errorf("capability help still advertises %q:\n%s", forbidden, capabilityHelp)
		}
	}
	for _, retained := range []string{"skill", "profile"} {
		if !strings.Contains(capabilityHelp, retained) {
			t.Errorf("capability help lost %q:\n%s", retained, capabilityHelp)
		}
	}

	checkHelp, err := executeCapability(t, "capability", "check", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(checkHelp, "--probe") || strings.Contains(checkHelp, "MCP") {
		t.Errorf("capability check still exposes external MCP diagnostics:\n%s", checkHelp)
	}

	installHelp, err := executeCapability(t, "capability", "install", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(installHelp, "MCP") || !strings.Contains(installHelp, "skill") {
		t.Errorf("capability install is not clearly limited to skills:\n%s", installHelp)
	}

	seedHelp, err := executeCapability(t, "capability", "seed-catalog", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seedHelp, "MCP servers") || !strings.Contains(seedHelp, "Retires the legacy Pandorx MCP entry") {
		t.Errorf("seed-catalog help does not describe the legacy retirement:\n%s", seedHelp)
	}

}

func TestPandorxDoesNotShipAnMCPCommand(t *testing.T) {
	for _, command := range newRootCmd().Commands() {
		if command.Name() == "mcp" {
			t.Fatal("pandorx still ships the MCP command group; configure external servers in the agent directly")
		}
	}
}

type fakeHarvester struct {
	req    apply_skills.HarvestRequest
	report *apply_skills.HarvestReport
	err    error
}

func (f *fakeHarvester) Harvest(_ context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	f.req = req
	return f.report, f.err
}

type fakeTargetsStore struct {
	targets agents.ManifestTargets
	saved   int
}

func (f *fakeTargetsStore) LoadTargets(context.Context) (agents.ManifestTargets, error) {
	return f.targets, nil
}

func (f *fakeTargetsStore) SaveTargets(_ context.Context, t agents.ManifestTargets) error {
	f.targets = t
	f.saved++
	return nil
}

func withSkillSeams(t *testing.T, h *fakeHarvester, store *fakeTargetsStore, catalog []string) {
	t.Helper()
	oh, os, ol := buildSkillHarvester, buildSkillTargets, listCatalogSkillIDs
	buildSkillHarvester = func() (skillHarvester, error) { return h, nil }
	buildSkillTargets = func() (skillTargetsStore, error) { return store, nil }
	listCatalogSkillIDs = func(context.Context) ([]string, error) { return catalog, nil }
	t.Cleanup(func() { buildSkillHarvester, buildSkillTargets, listCatalogSkillIDs = oh, os, ol })
}

func TestSkillHarvestPrintsTheReport(t *testing.T) {
	h := &fakeHarvester{report: &apply_skills.HarvestReport{
		Centralized: []apply_skills.HarvestedSkill{{ID: "rtk", Action: "copied"}},
	}}
	withSkillSeams(t, h, &fakeTargetsStore{}, nil)
	out, err := executeCapability(t, "capability", "skill", "harvest", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if !h.req.DryRun || !strings.Contains(out, `"ID": "rtk"`) {
		t.Fatalf("dry=%v out=%s", h.req.DryRun, out)
	}
}

func TestSkillHarvestReportsErrors(t *testing.T) {
	withSkillSeams(t, &fakeHarvester{err: errors.New("boom")}, &fakeTargetsStore{}, nil)
	if _, err := executeCapability(t, "capability", "skill", "harvest"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestTheOldTopLevelHarvestAliasIsGone(t *testing.T) {
	for _, c := range newCapabilityCmd().Commands() {
		if c.Name() == "harvest" {
			t.Fatal("the placeholder `capability harvest` still exists")
		}
	}
}

func TestSkillAssignAndUnassign(t *testing.T) {
	store := &fakeTargetsStore{targets: agents.ManifestTargets{Skills: []string{"base"}}}
	withSkillSeams(t, &fakeHarvester{}, store, []string{"base", "rtk"})
	withStubSyncService(t, &apply_skills.SyncReport{AgentsUpdated: []string{"claude"}}, nil)

	out, err := executeCapability(t, "capability", "skill", "assign", "rtk", "--agent", "claude")
	if err != nil {
		t.Fatal(err)
	}
	got := store.targets.AgentSkills[agents.AgentClaude]
	if len(got) != 2 || got[0] != "base" || got[1] != "rtk" {
		t.Fatalf("assigned = %v", got)
	}
	if len(store.targets.Agents) != 1 || store.targets.Agents[0] != agents.AgentClaude {
		t.Fatalf("agent not added: %v", store.targets.Agents)
	}
	if !strings.Contains(out, "claude") {
		t.Fatalf("sync report not printed: %s", out)
	}

	if _, err := executeCapability(t, "capability", "skill", "unassign", "rtk", "--agent", "claude"); err != nil {
		t.Fatal(err)
	}
	got = store.targets.AgentSkills[agents.AgentClaude]
	if len(got) != 1 || got[0] != "base" || store.saved != 2 {
		t.Fatalf("after unassign = %v saved=%d", got, store.saved)
	}
}

func TestSkillAssignRejectsBadInput(t *testing.T) {
	store := &fakeTargetsStore{}
	withSkillSeams(t, &fakeHarvester{}, store, []string{"rtk"})
	withStubSyncService(t, &apply_skills.SyncReport{}, nil)
	cases := map[string][]string{
		"unknown agent": {"capability", "skill", "assign", "rtk", "--agent", "nope"},
		"unknown skill": {"capability", "skill", "assign", "ghost", "--agent", "claude"},
		"missing agent": {"capability", "skill", "assign", "rtk"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := executeCapability(t, args...); err == nil {
				t.Fatal("expected an error")
			}
			if store.saved != 0 {
				t.Fatal("manifest written despite the error")
			}
		})
	}
}

func TestCapabilityCheckOnlyReportsSkills(t *testing.T) {
	if flag := newCapabilityCheckCmd().Flags().Lookup("probe"); flag != nil {
		t.Fatal("capability check still exposes MCP probing")
	}
	statuses := []provisioner.ToolStatus{{ID: "example-skill", Kind: "skill", Status: provisioner.StatusInstalled}}
	cmd := &cobra.Command{}
	var output bytes.Buffer
	cmd.SetOut(&output)
	if err := writeCheckTable(cmd, statuses); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"example-skill", "installed"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("missing %q from report: %s", expected, output.String())
		}
	}
	if strings.Contains(output.String(), "MCP") {
		t.Errorf("skill status report contains MCP entries: %s", output.String())
	}
}

func TestCapabilityAddRegistersLocalSkill(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	source := filepath.Join(t.TempDir(), "SKILL.md")
	body := "---\nname: example-skill\ndescription: example for import\n---\n\nBody.\n"
	if err := os.WriteFile(source, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := executeCapability(t, "capability", "skill", "add", "local:"+source, "--global"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, ".agents", "skills", "example-skill", "SKILL.md")
	got, err := os.ReadFile(target)
	if err != nil || string(got) != body {
		t.Fatalf("imported body = %q, %v", got, err)
	}
	if _, err := executeCapability(t, "capability", "skill", "add", source, "--global"); err == nil {
		t.Fatal("duplicate import should fail")
	}
}
