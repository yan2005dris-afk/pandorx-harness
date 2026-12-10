package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// stubSyncService is an in-memory sync service for the command test.
type stubSyncService struct {
	report  *apply_skills.SyncReport
	err     error
	request *apply_skills.Request
}

func (s *stubSyncService) Sync(_ context.Context, request apply_skills.Request) (*apply_skills.SyncReport, error) {
	if s.request != nil {
		*s.request = request
	}
	return s.report, s.err
}

// Harvest harvests skills (stub implementation)
func (s *stubSyncService) Harvest(_ context.Context, _ apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error) {
	return nil, nil
}

// withStubSyncService swaps the command's service builder for a stub and
// restores it after the test.
func withStubSyncService(t *testing.T, report *apply_skills.SyncReport, err error) {
	t.Helper()
	original := buildSyncService
	buildSyncService = func() (syncService, error) {
		return &stubSyncService{report: report, err: err}, nil
	}
	t.Cleanup(func() { buildSyncService = original })
}

// executeSync runs `pandorx sync` with the given args.
func executeSync(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := NewSyncCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	cmd.SilenceUsage = true
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// TestSyncCmdPrintsReport pins the CLI output contract: the sync report is
// printed as JSON to stdout.
func TestSyncCmdPrintsReport(t *testing.T) {
	report := &apply_skills.SyncReport{
		AgentsUpdated: []string{"claude", "codex"},
		FilesWritten: []string{
			"/home/person/.claude/skills/rtk",
			"/home/person/.codex/config.toml",
		},
		Skipped: []apply_skills.SyncSkipped{
			{Agent: agents.AgentAntigravity, Reason: "never installed"},
		},
		DryRun: false,
	}
	withStubSyncService(t, report, nil)

	stdout, stderr, err := executeSync(t)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty on success", stderr)
	}
	if !strings.Contains(stdout, `"claude"`) || !strings.Contains(stdout, `"codex"`) {
		t.Errorf("stdout = %q, want agents_updated to include claude and codex", stdout)
	}
	if !strings.Contains(stdout, `"dry_run": false`) {
		t.Errorf("stdout = %q, want dry_run false", stdout)
	}
	if !strings.Contains(stdout, `"antigravity"`) || !strings.Contains(stdout, `"never installed"`) {
		t.Errorf("stdout = %q, want skipped antigravity with reason", stdout)
	}
}

// TestSyncCmdDryRun pins that --dry-run is a real flag and reaches the
// service as DryRun: true.
func TestSyncCmdDryRun(t *testing.T) {
	report := &apply_skills.SyncReport{DryRun: true}
	withStubSyncService(t, report, nil)

	stdout, _, err := executeSync(t, "--dry-run")
	if err != nil {
		t.Fatalf("Execute with --dry-run: %v", err)
	}
	if !strings.Contains(stdout, `"dry_run": true`) {
		t.Errorf("stdout = %q, want dry_run true", stdout)
	}
}

func TestSyncCmdAdoptPandorxSkillsFlag(t *testing.T) {
	var got apply_skills.Request
	original := buildSyncService
	buildSyncService = func() (syncService, error) {
		return &stubSyncService{report: &apply_skills.SyncReport{}, request: &got}, nil
	}
	t.Cleanup(func() { buildSyncService = original })

	if _, _, err := executeSync(t, "--adopt-pandorx-skills"); err != nil {
		t.Fatalf("Execute with adoption flag: %v", err)
	}
	if !got.AdoptPandorxSkills {
		t.Error("AdoptPandorxSkills = false, want true")
	}
}

// TestSyncCmdNoArgs pins that the command takes no arguments.
func TestSyncCmdNoArgs(t *testing.T) {
	withStubSyncService(t, &apply_skills.SyncReport{}, nil)
	if _, _, err := executeSync(t, "extra"); err == nil {
		t.Fatal("expected an error with extra arguments")
	}
}

func TestSyncCmdPassesNativeRoleModels(t *testing.T) {
	var got apply_skills.Request
	original := buildSyncService
	buildSyncService = func() (syncService, error) {
		return &stubSyncService{report: &apply_skills.SyncReport{}, request: &got}, nil
	}
	t.Cleanup(func() { buildSyncService = original })

	if _, _, err := executeSync(t); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(got.NativeRoleModels) == 0 {
		t.Fatal("expected NativeRoleModels to be populated on sync request")
	}
	if got.NativeRoleModels["reviewer"] == "" {
		t.Fatalf("expected reviewer tier in NativeRoleModels, got %v", got.NativeRoleModels)
	}
}

func TestSyncCmdPassesNativeProviderRoleModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PANDORX_HOME", "")
	t.Chdir(t.TempDir())

	store, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	cfg := governance.NewConfig()
	if err := cfg.SetNativeProviderRoleModel("claude", "implementer", "claude-sonnet-4-6"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}

	var got apply_skills.Request
	original := buildSyncService
	buildSyncService = func() (syncService, error) {
		return &stubSyncService{report: &apply_skills.SyncReport{}, request: &got}, nil
	}
	t.Cleanup(func() { buildSyncService = original })

	if _, _, err := executeSync(t); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.NativeProviderRoleModels["claude"]["implementer"] != "claude-sonnet-4-6" {
		t.Fatalf("expected NativeProviderRoleModels[claude][implementer] = claude-sonnet-4-6, got %v", got.NativeProviderRoleModels)
	}
}
