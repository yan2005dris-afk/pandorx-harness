package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	profilefs "github.com/yan2005dris-afk/pandorx/internal/project/adapters/fs"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	wizardterminal "github.com/yan2005dris-afk/pandorx/internal/project/adapters/terminal"
	projectwizard "github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type scriptedPrompter struct {
	asked []string
}

func (p *scriptedPrompter) Ask(_ context.Context, question project.Question) (jobs.Answer, error) {
	p.asked = append(p.asked, question.ID)
	return firstPlainAnswer(question), nil
}

func (p *scriptedPrompter) Confirm(_ context.Context, _ project.StageProposal, question project.Question) (jobs.Answer, error) {
	p.asked = append(p.asked, question.ID)
	return firstPlainAnswer(question), nil
}

func firstPlainAnswer(question project.Question) jobs.Answer {
	for _, option := range question.Options {
		if !option.FreeText {
			return jobs.Answer{Option: option.Letter}
		}
	}
	return jobs.Answer{Option: "A"}
}

func wizardWorkspace(t *testing.T) string {
	t.Helper()
	t.Setenv("PANDORX_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0o700); err != nil {
		t.Fatalf("prepare the workspace: %v", err)
	}
	return dir
}

func storedDecisions(t *testing.T, dir string) []project.Decision {
	t.Helper()
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		t.Fatalf("project db path: %v", err)
	}
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open the memory: %v", err)
	}
	defer sink.Close()
	decisions, err := projectsqlite.NewProjectRepositorySQLite(sink.DB()).ListDecisions(context.Background())
	if err != nil {
		t.Fatalf("list the decisions: %v", err)
	}
	return decisions
}

func storedInspection(t *testing.T, dir string) *project.Inspection {
	t.Helper()
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		t.Fatalf("project db path: %v", err)
	}
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open the project database: %v", err)
	}
	defer sink.Close()
	inspection, err := projectsqlite.NewProjectRepositorySQLite(sink.DB()).GetInspection(context.Background())
	if err != nil {
		t.Fatalf("get stored workspace inspection: %v", err)
	}
	return inspection
}

func TestInitRunnerStoresEightDecisions(t *testing.T) {
	dir := wizardWorkspace(t)
	prompter := &scriptedPrompter{}
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: prompter, out: &bytes.Buffer{}}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("init runner failed: %v", err)
	}
	decisions := storedDecisions(t, dir)
	if len(decisions) != 8 {
		t.Fatalf("the memory holds %d decisions, want 8", len(decisions))
	}
	for _, decision := range decisions {
		if decision.Stage == "" {
			t.Errorf("the decision %q does not answer a stage", decision.ID)
		}
	}
	if len(prompter.asked) < 8 {
		t.Errorf("the prompter was asked %d questions, want at least 8", len(prompter.asked))
	}
}

func TestInitRunnerTwiceKeepsEightDecisions(t *testing.T) {
	dir := wizardWorkspace(t)
	for range 2 {
		runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}}
		if err := runner.Run(context.Background()); err != nil {
			t.Fatalf("init runner failed: %v", err)
		}
	}
	if got := len(storedDecisions(t, dir)); got != 8 {
		t.Fatalf("the memory holds %d decisions after two runs, want 8", got)
	}
}

func TestInitRunnerWritesMirrorInBothPlaces(t *testing.T) {
	dir := wizardWorkspace(t)
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}, exportPDD: true}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("init runner failed: %v", err)
	}
	mirror, err := os.ReadFile(filepath.Join(dir, ".pandorx", "MEMORIES.md"))
	if err != nil {
		t.Fatalf("the mirror was not written: %v", err)
	}
	if !strings.Contains(string(mirror), "# Project memory") {
		t.Errorf("the mirror does not hold the memory:\n%s", mirror)
	}
	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md was not written: %v", err)
	}
	text := string(agents)
	if !strings.Contains(text, profilefs.ManagedBlockStart) || !strings.Contains(text, profilefs.ManagedBlockEnd) {
		t.Fatalf("AGENTS.md has no managed block:\n%s", text)
	}
	if !strings.Contains(text, "# Project profile") || !strings.Contains(text, "Data pipeline / analytics / ML model") {
		t.Errorf("the managed block does not carry the resolved project memory:\n%s", text)
	}
}

func TestInitRunnerDoesNotTouchUnownedAgentsFile(t *testing.T) {
	dir := wizardWorkspace(t)
	path := filepath.Join(dir, "AGENTS.md")
	original := "# My project\n\nthese instructions are mine\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}, exportPDD: true}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("init runner failed: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(content) != original {
		t.Fatalf("the file was modified:\n%s", content)
	}
}

func TestInitRunnerKeepsWhatIsOutsideManagedMarkers(t *testing.T) {
	dir := wizardWorkspace(t)
	path := filepath.Join(dir, "AGENTS.md")
	original := "# My project\n\nkeep me\n\n" + profilefs.ManagedBlockStart + "\nold profile\n" + profilefs.ManagedBlockEnd + "\n\nkeep me too\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}, exportPDD: true}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("init runner failed: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(content)
	if strings.Contains(text, "old profile") {
		t.Errorf("the old profile survived:\n%s", text)
	}
	if !strings.Contains(text, "keep me") || !strings.Contains(text, "keep me too") {
		t.Errorf("the content outside the block was touched:\n%s", text)
	}
}

func TestFailedInitRunnerMirrorDoesNotLoseDecisions(t *testing.T) {
	dir := wizardWorkspace(t)
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx", "MEMORIES.md"), 0o700); err != nil {
		t.Fatalf("prepare the failure: %v", err)
	}
	out := &bytes.Buffer{}
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: out, exportPDD: true}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatalf("init runner failed because the mirror failed: %v", err)
	}
	if got := len(storedDecisions(t, dir)); got != 8 {
		t.Fatalf("the memory holds %d decisions, want 8", got)
	}
	if !strings.Contains(out.String(), "no se pudo escribir") {
		t.Errorf("the mirror failure was not reported:\n%s", out.String())
	}
}

func TestInitRunnerNeedsAnInitializedWorkspace(t *testing.T) {
	dir := t.TempDir()
	runner := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}}
	err := runner.Run(context.Background())
	if err == nil {
		t.Fatal("the init runner ran in a workspace that was never initialized")
	}
	if !strings.Contains(err.Error(), "init") {
		t.Errorf("the error does not say how to fix it: %v", err)
	}
}

func TestInitRunnerRejectsAnEmptyWorkspace(t *testing.T) {
	if err := (wizardRunner{out: &bytes.Buffer{}}).Run(context.Background()); err == nil {
		t.Fatal("the init runner ran without a workspace")
	}
}

func TestInitRunnerWithAllStagesResolvedDoesNotRequireATerminal(t *testing.T) {
	dir := wizardWorkspace(t)
	first := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: &scriptedPrompter{}, out: &bytes.Buffer{}, exportPDD: true}
	if err := first.Run(context.Background()); err != nil {
		t.Fatalf("first init runner failed: %v", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	_ = w.Close()
	t.Cleanup(func() { _ = r.Close() })
	out := &bytes.Buffer{}
	second := wizardRunner{workspace: dir, dbPath: setupFlowDBPath(dir), prompter: wizardterminal.NewPrompterTerminal(r, out), out: out, exportPDD: true}
	if err := second.Run(context.Background()); err != nil {
		t.Fatalf("second init runner failed with all stages resolved: %v", err)
	}
}

func TestInitCommandBareCreatesWorkspaceOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	workspace := filepath.Join(t.TempDir(), "project")
	cmd := newInitCmd()
	cmd.SetArgs([]string{workspace, "--bare"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(workspace, ".pandorx"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf(".pandorx is not a directory: %s", info.Mode())
	}
}

func TestInitCommandRunsWizardByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	cmd := newInitCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace})

	// This pipe must be ignored in favor of deterministic non-TTY defaults.
	input := strings.NewReader("A\nD\nA\nA\nMVP core features\nA\nD\nA\nB\nA\nA\n")
	cmd.SetIn(input)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}

	if got := len(storedDecisions(t, workspace)); got != 8 {
		t.Fatalf("SQLite holds %d decisions, want 8", got)
	}
	inspection := storedInspection(t, workspace)
	if inspection == nil || !inspection.Greenfield {
		t.Fatalf("SQLite does not hold the detected greenfield profile: %#v", inspection)
	}
	if _, err := os.Stat(filepath.Join(workspace, "pdd", "context")); !os.IsNotExist(err) {
		t.Fatalf("pdd/context should not be written by default (stat error: %v)", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".pandorx", "MEMORIES.md")); !os.IsNotExist(err) {
		t.Fatalf("memory mirror should not be written by default (stat error: %v)", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("AGENTS.md should not be written by default (stat error: %v)", err)
	}
	if !strings.Contains(buf.String(), "Non-interactive mode:") {
		t.Fatalf("non-TTY summary missing from output:\n%s", buf.String())
	}
}

func TestInitCommandPersistsMultiProviderDecision(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{name: "no", args: []string{workspace, "--bare", "--multi-provider=no"}, want: false},
		{name: "yes", args: []string{workspace, "--bare", "--multi-provider=yes"}, want: true},
		{name: "default auto", args: []string{workspace, "--bare"}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caseHome := filepath.Join(home, tc.name)
			if err := os.MkdirAll(caseHome, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", caseHome)
			cmd := newInitCmd()
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(buf)
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
			}
			data, err := os.ReadFile(filepath.Join(caseHome, ".pandorx", "config.json"))
			if err != nil {
				t.Fatalf("machine config not written: %v", err)
			}
			var raw map[string]any
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatalf("machine config does not parse: %v", err)
			}
			got, ok := raw["multi_provider_delegation"].(bool)
			if !ok {
				t.Fatalf("machine config has no multi_provider_delegation: %s", string(data))
			}
			if got != tc.want {
				t.Errorf("multi_provider_delegation = %v, want %v:\n%s", got, tc.want, string(data))
			}
		})
	}
}

func TestInitCommandBareDoesNotExportGoStackByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	// Create a go.mod so the detector finds a Go project.
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module example.com/foo\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := newInitCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace, "--bare"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}

	if _, err := os.Stat(filepath.Join(workspace, "pdd", "context")); !os.IsNotExist(err) {
		t.Fatalf("pdd/context should not be created by default (stat error: %v)", err)
	}
	if inspection := storedInspection(t, workspace); inspection == nil || inspection.Greenfield {
		t.Fatalf("SQLite does not hold the detected Go workspace profile: %#v", inspection)
	}
}

func TestInitCommandBareDoesNotExportNodeStackByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	// Create a package.json so the detector finds a Node project.
	if err := os.WriteFile(filepath.Join(workspace, "package.json"), []byte(`{"name":"foo","dependencies":{"express":"^4"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := newInitCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace, "--bare"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}

	if _, err := os.Stat(filepath.Join(workspace, "pdd", "context")); !os.IsNotExist(err) {
		t.Fatalf("pdd/context should not be created by default (stat error: %v)", err)
	}
	inspection := storedInspection(t, workspace)
	if inspection == nil || inspection.Greenfield {
		t.Fatalf("SQLite does not hold the detected Node workspace profile: %#v", inspection)
	}
	foundExpress := false
	for _, dependency := range inspection.Dependencies {
		if dependency == "express" {
			foundExpress = true
			break
		}
	}
	if !foundExpress {
		t.Fatalf("SQLite inspection does not list the detected express dependency: %#v", inspection.Dependencies)
	}
}

func TestInitCommandBareAutoDetectsGreenfield(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	// No manifest files — greenfield project.
	cmd := newInitCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace, "--bare"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}

	if _, err := os.Stat(filepath.Join(workspace, "pdd", "context")); !os.IsNotExist(err) {
		t.Fatalf("pdd/context should not be created by default (stat error: %v)", err)
	}
}

func TestInitCommandExportsPDDWhenRequested(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module example.com/export\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := newInitCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace, "--export-pdd"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}
	if _, err := os.Stat(filepath.Join(workspace, "pdd", "context", "project-context.md")); err != nil {
		t.Fatalf("project-context.md was not exported: %v\nOutput: %s", err, buf.String())
	}
	if _, err := os.Stat(filepath.Join(workspace, ".pandorx", "MEMORIES.md")); err != nil {
		t.Fatalf("project memory mirror was not exported: %v\nOutput: %s", err, buf.String())
	}
}

func TestInitCommandReconfigureExistingWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", t.TempDir())
	workspace := filepath.Join(t.TempDir(), "project")
	init := newInitCmd()
	init.SetOut(&bytes.Buffer{})
	init.SetErr(&bytes.Buffer{})
	init.SetArgs([]string{workspace})
	if err := init.Execute(); err != nil {
		t.Fatalf("initial init: %v", err)
	}
	if got := len(storedDecisions(t, workspace)); got != 8 {
		t.Fatalf("initial init stored %d decisions, want 8", got)
	}

	prompter := &scriptedPrompter{}
	reconfigure := newInitCmdWithPrompter(prompter)
	buf := new(bytes.Buffer)
	reconfigure.SetOut(buf)
	reconfigure.SetErr(buf)
	reconfigure.SetArgs([]string{workspace, "--reconfigure"})
	if err := reconfigure.Execute(); err != nil {
		t.Fatalf("reconfigure: %v\nOutput: %s", err, buf.String())
	}
	if len(prompter.asked) < 9 {
		t.Fatalf("reconfigure asked %d questions, want the multi-provider choice and all eight stages", len(prompter.asked))
	}
	if got := len(storedDecisions(t, workspace)); got != 8 {
		t.Fatalf("SQLite holds %d decisions after reconfigure, want 8", got)
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		name     string
		manifest string
		want     string
	}{
		{"go", "go.mod", "Go"},
		{"node", "package.json", "TypeScript / JavaScript"},
		{"rust", "Cargo.toml", "Rust"},
		{"python", "requirements.txt", "Python"},
		{"python-pyproject", "pyproject.toml", "Python"},
		{"java", "pom.xml", "Java"},
		{"ruby", "Gemfile", "Ruby"},
		{"php", "composer.json", "PHP"},
		{"none", "", "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.manifest != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.manifest), []byte(""), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := detectLanguage(dir)
			if got != tc.want {
				t.Errorf("detectLanguage = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInitCommandMultiProviderDelegationOptionNo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PANDORX_HOME", home)
	workspace := filepath.Join(t.TempDir(), "project")
	buf := new(bytes.Buffer)
	prompter := wizardterminal.NewPrompterTerminal(strings.NewReader("B\nD\nA\nA\nMVP core features\nA\nD\nA\nB\nA\nA\n"), buf)
	cmd := newInitCmdWithPrompter(prompter)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{workspace})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
	}
	config, err := os.ReadFile(filepath.Join(home, ".pandorx", "config.json"))
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	if !strings.Contains(string(config), `"multi_provider_delegation": false`) {
		t.Fatalf("expected multi_provider_delegation: false in config.json, got:\n%s", string(config))
	}
}

func TestInitCommandDoesNotRegisterWizard(t *testing.T) {
	for _, command := range newRootCmd().Commands() {
		if command.Name() == "wizard" {
			t.Fatal("root command still registers the deprecated wizard command")
		}
	}
}

func TestInitCommandSyncDocsFlagControlsSync(t *testing.T) {
	cases := []struct {
		name       string
		flag       bool
		syncError  error
		wantCalls  int
		wantOutput string
	}{
		{name: "offline by default"},
		{name: "explicit sync", flag: true, wantCalls: 1},
		{name: "sync errors are fail-soft", flag: true, syncError: errors.New("Context7 unavailable"), wantCalls: 1, wantOutput: "warning: tech docs sync skipped: Context7 unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("PANDORX_HOME", t.TempDir())
			workspace := filepath.Join(t.TempDir(), "project")
			calls := 0
			cmd := newInitCmdWithOptions(initOptions{
				syncDocsFn: func(string) error {
					calls++
					return tc.syncError
				},
			})
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(buf)
			args := []string{workspace, "--bare"}
			if tc.flag {
				args = append(args, "--sync-docs")
			}
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("cmd.Execute: %v\nOutput: %s", err, buf.String())
			}
			if calls != tc.wantCalls {
				t.Errorf("sync-docs called %d times, want %d", calls, tc.wantCalls)
			}
			if tc.wantOutput != "" && !strings.Contains(buf.String(), tc.wantOutput) {
				t.Errorf("warning missing from output:\n%s", buf.String())
			}
		})
	}
}

func TestShouldSyncDocsPromptsOnlyForInteractiveMode(t *testing.T) {
	cases := []struct {
		name        string
		flag        bool
		interactive bool
		answer      string
		want        bool
		wantAsked   bool
	}{
		{name: "explicit flag", flag: true, want: true},
		{name: "non-interactive default", want: false},
		{name: "interactive accept", interactive: true, answer: "A", want: true, wantAsked: true},
		{name: "interactive decline", interactive: true, answer: "B", wantAsked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prompter := &syncDocsPromptStub{answer: jobs.Answer{Option: tc.answer}}
			got, err := shouldSyncDocs(context.Background(), tc.flag, tc.interactive, prompter)
			if err != nil {
				t.Fatalf("shouldSyncDocs: %v", err)
			}
			if got != tc.want {
				t.Errorf("shouldSyncDocs = %v, want %v", got, tc.want)
			}
			if (len(prompter.questions) > 0) != tc.wantAsked {
				t.Errorf("prompted = %v, want %v", len(prompter.questions) > 0, tc.wantAsked)
			}
			if tc.wantAsked && prompter.questions[0].Text != "Sync documentation for detected dependencies into global knowledge DB?" {
				t.Errorf("unexpected prompt text %q", prompter.questions[0].Text)
			}
		})
	}
}

type syncDocsPromptStub struct {
	answer    jobs.Answer
	questions []project.Question
}

func (p *syncDocsPromptStub) Ask(_ context.Context, question project.Question) (jobs.Answer, error) {
	p.questions = append(p.questions, question)
	return p.answer, nil
}

func (p *syncDocsPromptStub) Confirm(_ context.Context, _ project.StageProposal, question project.Question) (jobs.Answer, error) {
	p.questions = append(p.questions, question)
	return p.answer, nil
}

var _ projectwizard.Prompter = (*syncDocsPromptStub)(nil)
