package junie

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func init() {
	testfake.ExitIfFake()
}

func TestProviderIdentityAndWorkspaceReader(t *testing.T) {
	p := New()
	if p.Name() != ProviderName {
		t.Fatalf("Name() = %q, want %q", p.Name(), ProviderName)
	}
	if !p.ReadsWorkspace() {
		t.Fatal("ReadsWorkspace() = false, want true")
	}
}

func TestResolveBinaryStandardLocations(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())

	if _, err := New().ResolveBinary(); err == nil {
		t.Fatal("expected ResolveBinary to fail when binary is absent")
	}

	localBin := filepath.Join(home, ".local", "bin")
	installed := testfake.Install(t, localBin, "junie", testfake.Spec{})
	got, err := New().ResolveBinary()
	if err != nil {
		t.Fatalf("ResolveBinary in ~/.local/bin: %v", err)
	}
	if got != installed {
		t.Errorf("ResolveBinary() = %q, want %q", got, installed)
	}
}

func TestCompleteParsesBannerAndJSONEnvelope(t *testing.T) {
	dir := t.TempDir()
	workspace := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	envFile := filepath.Join(dir, "env.txt")

	bin := testfake.Install(t, dir, "junie", testfake.Spec{
		RecordArgsTo: argsFile,
		RecordEnvTo:  envFile,
		Stdout: "Junie 26.11.1 (4020.10) (pid=42): log file: /tmp/junie.log\n" +
			`{"result":"IMPLEMENTED_OK","session_id":"jun-ses-1","usage":{"input_tokens":0,"output_tokens":42},"total_cost_usd":0}`,
	})

	p := NewWithConfig("junie-secret-token")
	p.BinaryPath = bin

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider:     ProviderName,
		Model:        "junie/gemini-3.7-flash",
		Prompt:       "implement feature X",
		WorkspaceDir: workspace,
		CapabilityRecords: &run_flow.CapabilityRecords{
			Profile:       governance.AgentProfile{ID: "implementer", Version: "1.0.0"},
			ToolAllowlist: []string{"search_memory"},
			Skills: []governance.Skill{
				{ID: "go-testing", Description: "Go tests", Source: "builtin"},
			},
			MCPServers: []governance.MCPServer{
				{ID: "pandorx", Transport: governance.MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("Complete error: %v", err)
	}
	if resp.Output != "IMPLEMENTED_OK" {
		t.Errorf("Output = %q, want IMPLEMENTED_OK", resp.Output)
	}
	if resp.SessionID != "jun-ses-1" || resp.SessionResumed {
		t.Errorf("Session = (%q, resumed=%v), want (jun-ses-1, false)", resp.SessionID, resp.SessionResumed)
	}
	if resp.TokensIn != 0 || resp.TokensOut != 42 || resp.CostUSD != 0 {
		t.Errorf("usage = (%d, %d, %f), want (0, 42, 0)", resp.TokensIn, resp.TokensOut, resp.CostUSD)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured ||
		resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured ||
		resp.CostMeasured == nil || !*resp.CostMeasured {
		t.Errorf("measured flags must preserve measured zero values: %+v", resp)
	}

	recordedArgsRaw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	recordedArgs := string(recordedArgsRaw)
	for _, expected := range []string{
		"--skip-update-check",
		"--output-format",
		"json",
		"--model",
		"gemini-3.7-flash",
		"--project",
		workspace,
		"--skill-location",
		"--mcp-location",
		"--task",
		"implement feature X",
	} {
		if !strings.Contains(recordedArgs, expected) {
			t.Errorf("CLI args missing %q:\n%s", expected, recordedArgs)
		}
	}
	// The token reaches the child through the environment only; this avoids
	// exposing it in argv, without promising same-user process isolation.
	if strings.Contains(recordedArgs, "junie-secret-token") {
		t.Errorf("the token reached argv:\n%s", recordedArgs)
	}

	recordedEnvRaw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read recorded env: %v", err)
	}
	if !strings.Contains(string(recordedEnvRaw), "JUNIE_API_KEY=junie-secret-token") {
		t.Errorf("child env missing JUNIE_API_KEY:\n%s", string(recordedEnvRaw))
	}

	// Materialized run dir must be cleaned up after Complete returns.
	matRoot := filepath.Join(workspace, ".pandorx", "materialized", ProviderName)
	entries, err := os.ReadDir(matRoot)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read materialized dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected materialized runs cleaned up, remaining: %v", entries)
	}
}

func TestCompleteSessionResumeFlagsAndCamelCaseUsage(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	bin := testfake.Install(t, dir, "junie", testfake.Spec{
		RecordArgsTo: argsFile,
		Stdout:       `{"response":"resumed answer","sessionId":"ses-abc","usage":{"inputTokens":15,"outputTokens":25},"cost_usd":0.01}`,
	})

	p := NewWithBinary(bin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:     "",
		Prompt:    "continue",
		SessionID: "ses-abc",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !resp.SessionResumed || resp.SessionID != "ses-abc" {
		t.Errorf("Session = (%q, resumed=%v), want (ses-abc, true)", resp.SessionID, resp.SessionResumed)
	}
	if resp.TokensIn != 15 || resp.TokensOut != 25 || resp.CostUSD != 0.01 {
		t.Errorf("metrics = (%d, %d, %f), want (15, 25, 0.01)", resp.TokensIn, resp.TokensOut, resp.CostUSD)
	}

	argsBytes, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	argsStr := string(argsBytes)
	if !strings.Contains(argsStr, "--session-id") || !strings.Contains(argsStr, "ses-abc") || !strings.Contains(argsStr, "--resume") {
		t.Errorf("missing session resume flags:\n%s", argsStr)
	}
	if !strings.Contains(argsStr, defaultModel) {
		t.Errorf("missing default model %q:\n%s", defaultModel, argsStr)
	}
}

func TestCompletePlainTextFallbackAndLensParsing(t *testing.T) {
	dir := t.TempDir()
	finding := `[{"id":"f_a1b2c3d4e5f60718","location":"main.go:10","severity":"major","claim":"bug","evidence":"observed","evidence_class":"direct","causal_disposition":"introduced"}]`
	bin := testfake.Install(t, dir, "junie", testfake.Spec{
		Stdout: "Junie 26.11.1 (4020.10) (pid=99): log file: /tmp/j.log\n" + finding,
	})

	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "junie/junie-lite",
		Prompt: "review code",
		Lens:   orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(resp.Findings) != 1 || resp.Findings[0].ID != "f_a1b2c3d4e5f60718" {
		t.Fatalf("expected 1 parsed finding, got %+v (parseErr=%q, output=%q)", resp.Findings, resp.FindingsParseError, resp.Output)
	}
	if resp.TokensInMeasured == nil || *resp.TokensInMeasured {
		t.Errorf("plain-text fallback must mark metrics unmeasured: %+v", resp.TokensInMeasured)
	}
}

func TestCompleteSurfacesErrorOnNonZeroOrEmptyStderr(t *testing.T) {
	t.Run("non-zero exit classifies rejected auth token", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "junie", testfake.Spec{
			Stderr:   "auth token rejected",
			ExitCode: 1,
		})
		_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hi"})
		if err == nil || !strings.Contains(err.Error(), run_flow.ProviderAuthFailed) {
			t.Fatalf("err = %v, want stderr diagnostic", err)
		}
	})

	t.Run("empty stdout with stderr fails", func(t *testing.T) {
		bin := testfake.Install(t, t.TempDir(), "junie", testfake.Spec{
			Stdout: "Junie 26.11.1 (4020.10) (pid=99): log file: /tmp/j.log\n",
			Stderr: "failed to reach backend",
		})
		_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Prompt: "hi"})
		if err == nil || !strings.Contains(err.Error(), "failed to reach backend") {
			t.Fatalf("err = %v, want empty output error", err)
		}
	})
}

func TestCompleteClassifiesStartupRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec testfake.Spec
		code string
	}{
		{"auth on stdout with exit zero", testfake.Spec{Stdout: "Cannot find authorization. Please authenticate before running Junie.\n"}, "provider_auth_failed"},
		{"auth in Junie 26.11.3 envelope", testfake.Spec{Stdout: `{"errors":["Cannot find authorization. Please authenticate before running Junie."]}`}, "provider_auth_failed"},
		{"auth in JSON error", testfake.Spec{Stdout: `{"error":{"message":"Cannot find authorization. Please authenticate before running Junie."}}`}, "provider_auth_failed"},
		{"trust on stderr", testfake.Spec{Stderr: "Project is not trusted.\ncredential-marker\n", ExitCode: 1}, "provider_project_trust_required"},
		{"quoted diagnostic in a successful answer", testfake.Spec{Stdout: `{"result":"Cannot find authorization. Please authenticate before running Junie."}`}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := New()
			p.BinaryPath = testfake.Install(t, t.TempDir(), "junie", tc.spec)
			var live strings.Builder
			_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
				WorkspaceDir: t.TempDir(), Prompt: "OK", LiveWriter: &live,
			})
			if tc.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("expected %s, got %v", tc.code, err)
			}
			if strings.Contains(err.Error(), "credential-marker") || strings.Contains(live.String(), "credential-marker") {
				t.Fatal("startup diagnostic leaked into the result or live stream")
			}
		})
	}
}

func TestBuildEnvExplicitAPIKeyOverridesExtraEnv(t *testing.T) {
	provider := &Provider{
		APIKey:   "explicit-token",
		ExtraEnv: []string{"OTHER=value", "JUNIE_API_KEY=stale-token"},
	}
	env := provider.buildEnv()
	var junieKeys []string
	for _, entry := range env {
		if strings.HasPrefix(entry, "JUNIE_API_KEY=") {
			junieKeys = append(junieKeys, entry)
		}
	}
	if len(junieKeys) != 1 || junieKeys[0] != "JUNIE_API_KEY=explicit-token" {
		t.Fatalf("Junie API key environment entries = %v, want only the explicit key", junieKeys)
	}
	if !strings.Contains(strings.Join(env, "\n"), "OTHER=value") {
		t.Fatalf("unrelated environment entry was dropped: %v", env)
	}
}
