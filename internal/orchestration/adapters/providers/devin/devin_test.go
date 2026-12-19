package devin_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// readLines reads back a file the fake binary recorded, one value per line.
func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	trimmed := strings.TrimSuffix(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func TestProviderNameAndWorkspace(t *testing.T) {
	p := devin.New()
	if got := p.Name(); got != "devin" {
		t.Fatalf("Name() = %q, want devin", got)
	}
	if !run_flow.ProviderReadsWorkspace(p) {
		t.Fatal("the Devin CLI runs in the workspace and must report it")
	}
}

func TestProviderCapabilities(t *testing.T) {
	want := run_flow.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
		WorkspaceReading:  true,
	}
	if got := run_flow.CapabilitiesOf(devin.New()); got != want {
		t.Fatalf("CapabilitiesOf() = %#v, want %#v", got, want)
	}
}

func TestCountChangedLines(t *testing.T) {
	p := devin.New()
	if got := p.CountChangedLines("a\nb\nc", "a\nb\nc"); got != 0 {
		t.Fatalf("equal inputs: got %d", got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Fatalf("added lines: got %d, want 2", got)
	}
}

func TestCompleteInvokesPrintModeWithFlags(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{
		Stdout:       "the answer\n",
		RecordArgsTo: argsFile,
	})

	resp, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "devin",
		Model:    "devin/swe-2",
		Prompt:   "list all TODO comments",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "the answer\n" {
		t.Fatalf("Output = %q", resp.Output)
	}
	// The catalog prefix is not a CLI model name.
	want := []string{
		"--model", "swe-2",
		"--permission-mode", "bypass",
		"--respect-workspace-trust", "false",
		"-p", "--", "list all TODO comments",
	}
	if got := readLines(t, argsFile); !slices.Equal(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
	// Print mode does not document structured usage: unknown is not zero.
	if resp.TokensInMeasured == nil || *resp.TokensInMeasured ||
		resp.TokensOutMeasured == nil || *resp.TokensOutMeasured ||
		resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("tokens and cost must be unknown, not measured: %+v", resp)
	}
}

func TestCompleteOmitsModelWhenUnset(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{RecordArgsTo: argsFile})

	if _, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	want := []string{
		"--permission-mode", "bypass",
		"--respect-workspace-trust", "false",
		"-p", "--", "hello",
	}
	if got := readLines(t, argsFile); !slices.Equal(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
}

func TestCompleteHonoursConfiguredPermissionMode(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{RecordArgsTo: argsFile})

	p := devin.NewWithBinary(bin)
	p.PermissionMode = "autonomous"
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	args := readLines(t, argsFile)
	i := slices.Index(args, "--permission-mode")
	if i < 0 || i+1 >= len(args) || args[i+1] != "autonomous" {
		t.Fatalf("args = %q, want --permission-mode autonomous", args)
	}
}

func TestCompleteStreamsLiveOutput(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{Stdout: "working\n"})

	var live bytes.Buffer
	if _, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:     "hello",
		LiveWriter: &live,
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !strings.Contains(live.String(), "working\n") {
		t.Fatalf("live output = %q, want the CLI output", live.String())
	}
}

func TestCompleteCommandError(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{
		Stderr:   "not authenticated: run devin auth login\n",
		ExitCode: 2,
	})

	_, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"})
	if err == nil {
		t.Fatal("expected an error from the failing binary")
	}
	if !strings.Contains(err.Error(), "devin:") || !strings.Contains(err.Error(), "not authenticated") {
		t.Fatalf("error = %v, want the devin prefix and the CLI diagnostic", err)
	}
}

func TestCompleteTimeout(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{SleepSeconds: 2})

	p := devin.NewWithBinary(bin)
	p.Timeout = 100 * time.Millisecond
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("error = %v, want a timeout", err)
	}
}

// TestCompleteKeepsTheEnvironmentClean proves the child receives exactly the
// environment the provider configured: the prompt travels on argv, never in
// the environment, and an explicit marker reaches the process.
func TestCompleteKeepsTheEnvironmentClean(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	envFile := filepath.Join(dir, "env")
	bin := testfake.Install(t, dir, "devin", testfake.Spec{
		RecordArgsTo: argsFile,
		RecordEnvTo:  envFile,
	})

	const promptMarker = "prompt-marker-that-must-not-be-in-the-environment"
	p := devin.NewWithBinary(bin)
	p.ExtraEnv = []string{"DEVIN_TEST_MARKER=configured"}
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{Prompt: promptMarker}); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	env := readLines(t, envFile)
	if !slices.Contains(env, "DEVIN_TEST_MARKER=configured") {
		t.Fatalf("the configured environment did not reach the child: %q", env)
	}
	for _, entry := range env {
		if strings.Contains(entry, promptMarker) {
			t.Fatalf("the prompt leaked into the environment: %q", entry)
		}
	}
	if args := readLines(t, argsFile); !slices.Contains(args, promptMarker) {
		t.Fatalf("the prompt did not reach the child on argv: %q", args)
	}
}

func TestCompleteParsesLensFindings(t *testing.T) {
	finding := `[{"id":"f_a1b2c3d4e5f60718","location":"x.go:1","severity":"major","claim":"bug","evidence":"reproduced","evidence_class":"direct","causal_disposition":"introduced"}]`
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{Stdout: finding})

	resp, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "review",
		Lens:   orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(resp.Findings) != 1 || resp.Findings[0].ID != "f_a1b2c3d4e5f60718" {
		t.Fatalf("Findings = %+v", resp.Findings)
	}
	if resp.FindingsParseError != "" {
		t.Fatalf("FindingsParseError = %q", resp.FindingsParseError)
	}
}

func TestCompleteMaterializesCapabilities(t *testing.T) {
	workspace := t.TempDir()
	bin := testfake.Install(t, t.TempDir(), "devin", testfake.Spec{Stdout: "ok\n"})

	_, err := devin.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:       "hello",
		WorkspaceDir: workspace,
		CapabilityRecords: &run_flow.CapabilityRecords{
			Skills: []governance.Skill{{ID: "review", Description: "Review"}},
			MCPServers: []governance.MCPServer{{
				ID: "tools", Transport: governance.MCPTransportStdio, Command: []string{"mcp-tool"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	root := filepath.Join(workspace, ".pandorx", "materialized", "devin")
	for _, path := range []string{
		filepath.Join(root, "skills", "review", "SKILL.md"),
		filepath.Join(root, "mcp.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("materialized %s: %v", path, err)
		}
	}
	// The .devin projection exists only while the CLI runs.
	if _, err := os.Stat(filepath.Join(workspace, ".devin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".devin after the run: err = %v, want it removed", err)
	}
}

func TestCompleteMissingBinary(t *testing.T) {
	p := devin.NewWithBinary(filepath.Join(t.TempDir(), "missing-devin"))
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hello"})
	if err == nil {
		t.Fatal("expected an error for the missing binary")
	}
	if !strings.Contains(err.Error(), "pinned binary") {
		t.Fatalf("error = %v, want the pinned-binary message", err)
	}
}
