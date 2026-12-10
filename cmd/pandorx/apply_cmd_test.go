package main

import (
	"bytes"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// executeApply runs `pandorx apply` with the given flags and returns what
// it printed.
func executeApply(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	var output bytes.Buffer
	root.SetOut(&output)
	root.SetErr(&output)
	root.SetArgs(append([]string{"apply"}, args...))
	err := root.Execute()
	return output.String(), err
}

// prepareApplyMachine builds a machine with a catalog, a body and the
// choice of the person, and returns the home of the machine.
func prepareApplyMachine(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// The body of the skill.
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := "---\nname: rtk\ndescription: the proxy that cuts the output\n---\n\n# rtk\n"
	if err := os.WriteFile(source, []byte(body), 0o644); err != nil {
		t.Fatalf("write the body: %v", err)
	}

	// The catalog of the machine.
	file := filepath.Join(home, "rtk.yaml")
	entry := "id: rtk\nversion: 1.0\ndescription: the proxy that cuts the output\nsource: local:" + home + "/src/rtk\npath: " + source + "\n"
	if err := os.WriteFile(file, []byte(entry), 0o600); err != nil {
		t.Fatalf("write the entry: %v", err)
	}
	if _, err := executeCapability(t, "capability", "--global", "skill", "register", "--file", file); err != nil {
		t.Fatalf("register the skill: %v", err)
	}

	// The choice of the person.
	manifest := agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents: []agents.AgentID{agents.AgentClaude, agents.AgentCodex},
				Skills: []string{"rtk"},
			},
		},
	}
	adapter := agentsfs.NewManifestStoreFS()
	adapter.HomeDir = home
	if err := adapter.Write(t.Context(), manifest); err != nil {
		t.Fatalf("write the manifest: %v", err)
	}
	return home
}

// TestTheApplyCommandPublishesAndReverts pins the contract of the
// command: it publishes what the setup recorded, and its reverse undoes
// only that.
func TestTheApplyCommandPublishesAndReverts(t *testing.T) {
	home := prepareApplyMachine(t)

	out, err := executeApply(t)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"mechanism": "symlink"`) {
		t.Errorf("the output does not name the link of Claude Code:\n%s", out)
	}
	if !strings.Contains(out, `"mechanism": "native"`) {
		t.Errorf("the output does not name the native body of Codex:\n%s", out)
	}
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	if _, err := os.Stat(canonical); err != nil {
		t.Errorf("the canonical body was not written: %v", err)
	}
	link := filepath.Join(home, ".claude", "skills", "rtk")
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link of Claude Code was not written: %v", err)
	}

	// The second run changes nothing.
	out, err = executeApply(t)
	if err != nil {
		t.Fatalf("the second apply: %v\n%s", err, out)
	}
	if strings.Contains(out, `"action": "written"`) {
		t.Errorf("the second apply wrote something again:\n%s", out)
	}

	// The reverse undoes it.
	out, err = executeApply(t, "--revert")
	if err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"action": "removed"`) {
		t.Errorf("the output does not name what was removed:\n%s", out)
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("the link of Claude Code is still there")
	}
	if _, err := os.Stat(canonical); err == nil {
		t.Error("the canonical body is still there")
	}
}

// TestTheApplyCommandVerifiesWhatItPublished pins the verification: it
// says so when the machine is in the state the manifest describes, and it
// fails when it is not.
func TestTheApplyCommandVerifiesWhatItPublished(t *testing.T) {
	home := prepareApplyMachine(t)

	if _, err := executeApply(t); err != nil {
		t.Fatalf("apply: %v", err)
	}

	out, err := executeApply(t, "--verify")
	if err != nil {
		t.Fatalf("verify: %v\n%s", err, out)
	}
	if strings.Contains(out, `"problems": [`) {
		t.Errorf("the verification found problems in a machine just published:\n%s", out)
	}

	// Somebody takes the link away.
	if err := os.Remove(filepath.Join(home, ".claude", "skills", "rtk")); err != nil {
		t.Fatalf("remove the link: %v", err)
	}
	out, err = executeApply(t, "--verify")
	if err == nil {
		t.Fatalf("the verification passed a machine that drifted:\n%s", out)
	}
	if !strings.Contains(out, `"check": "structural"`) {
		t.Errorf("the verification does not name the check that failed:\n%s", out)
	}
}

// TestTheApplyCommandSaysWhenNoAgentWasChosen pins that an apply with no
// agent chosen fails instead of writing anything.
func TestTheApplyCommandSaysWhenNoAgentWasChosen(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	manifest := agents.Manifest{
		Version: 2,
		Global:  agents.ManifestScope{Targets: agents.ManifestTargets{Skills: []string{"rtk"}}},
	}
	adapter := agentsfs.NewManifestStoreFS()
	adapter.HomeDir = home
	if err := adapter.Write(t.Context(), manifest); err != nil {
		t.Fatalf("write the manifest: %v", err)
	}

	out, err := executeApply(t)
	if err == nil {
		t.Fatalf("the apply succeeded without an agent:\n%s", out)
	}
	if !strings.Contains(err.Error(), "no agent was chosen") {
		t.Errorf("the error is %q, want one that says no agent was chosen", err.Error())
	}
}

// TestTheApplyCommandWithDryRunWritesNothing pins that the dry run reports
// what would happen and touches nothing.
func TestTheApplyCommandWithDryRunWritesNothing(t *testing.T) {
	home := prepareApplyMachine(t)

	out, err := executeApply(t, "--dry-run")
	if err != nil {
		t.Fatalf("apply --dry-run: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"dry_run": true`) {
		t.Errorf("the output does not say it is a dry run:\n%s", out)
	}
	if !strings.Contains(out, `"action": "written"`) {
		t.Errorf("the output does not say what would be written:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")); err == nil {
		t.Error("the dry run wrote the canonical body")
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "rtk")); err == nil {
		t.Error("the dry run wrote the link")
	}
}

func TestApplyCapabilityPresetKeepsOverridesAndHonorsDryRun(t *testing.T) {
	home := prepareApplyMachine(t)
	adapter := agentsfs.NewManifestStoreFS()
	manifest, _, err := adapter.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	manifest.Global.Targets.Skills = nil
	manifest.Global.Targets.AgentMCPServers = map[agents.AgentID][]string{agents.AgentClaude: {}}
	if err := adapter.Write(t.Context(), manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := executeApply(t, "--preset", "bogus"); err == nil || !strings.Contains(err.Error(), "unknown capability preset") {
		t.Fatalf("invalid preset: %v", err)
	}
	if _, err := executeApply(t, "--preset", "minimal", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	stored, _, err := adapter.Read(t.Context())
	if err != nil || len(stored.Global.Targets.Skills) != 0 {
		t.Fatalf("dry run changed targets: %+v, %v", stored.Global.Targets, err)
	}
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	if _, err := os.Stat(canonical); !os.IsNotExist(err) {
		t.Fatalf("dry run created a skill: %v", err)
	}
	if _, err := executeApply(t, "--preset", "minimal"); err != nil {
		t.Fatal(err)
	}
	stored, _, err = adapter.Read(t.Context())
	override, exists := stored.Global.Targets.AgentMCPServers[agents.AgentClaude]
	if err != nil || strings.Join(stored.Global.Targets.Skills, ",") != "rtk" || !exists || len(override) != 0 {
		t.Fatalf("wrong persisted selection: %+v, %v", stored.Global.Targets, err)
	}
	if _, err := os.Stat(canonical); err != nil {
		t.Fatal(err)
	}
	if _, err := executeApply(t, "--preset", "recommended"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(canonical); !os.IsNotExist(err) {
		t.Fatalf("deselected managed skill remained discoverable by native agents: %v", err)
	}
}
