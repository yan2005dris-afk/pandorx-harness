package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// fakeOpencode installs a fake that records its arguments (one per line) and
// its environment into dir, then emits a minimal NDJSON response.
func fakeOpencode(t *testing.T, dir string) string {
	t.Helper()
	argsFile := filepath.Join(dir, "args.txt")
	envFile := filepath.Join(dir, "env.txt")
	return testfake.Install(t, dir, "opencode", testfake.Spec{
		RecordArgsTo: argsFile,
		RecordEnvTo:  envFile,
		Stdout:       `{"type":"text","sessionID":"ses_test","part":{"type":"text","text":"ok"}}` + "\n",
	})
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	trimmed := strings.TrimRight(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func envValue(lines []string, key string) (string, bool) {
	for _, line := range lines {
		name, value, ok := strings.Cut(line, "=")
		if ok && name == key {
			return value, true
		}
	}
	return "", false
}

func sampleRecords(t *testing.T) *run_flow.CapabilityRecords {
	t.Helper()
	skillFile := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(skillFile, []byte("# test-skill\n\nDo the thing.\n"), 0o600); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	return &run_flow.CapabilityRecords{
		Skills: []governance.Skill{
			{ID: "test-skill", Version: "1.0.0", Path: skillFile},
		},
		MCPServers: []governance.MCPServer{
			{ID: "local-mcp", Version: "1.0.0", Transport: governance.MCPTransportStdio,
				Command: []string{"codegraph", "serve", "--mcp"},
				EnvRefs: map[string]string{"LOCAL_TOKEN": "env://LOCAL_TOKEN_SECRET"}},
			{ID: "remote-mcp", Version: "1.0.0", Transport: governance.MCPTransportHTTP,
				URL:     "https://mcp.example.com/mcp",
				EnvRefs: map[string]string{"REMOTE_TOKEN": "env://REMOTE_TOKEN_SECRET"}},
		},
	}
}

func TestCompleteCLIWithRecordsUsesStandaloneAndIsolatedConfig(t *testing.T) {
	workspace := t.TempDir()
	fakeDir := t.TempDir()
	bin := fakeOpencode(t, fakeDir)

	// t.Setenv registers the restore of the variable; the Unsetenv after it
	// leaves it unset for this test only.
	for _, key := range []string{"XDG_CONFIG_HOME", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}

	p := NewWithBinary(bin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:             "opencode/big-pickle",
		Prompt:            "ping",
		WorkspaceDir:      workspace,
		CapabilityRecords: sampleRecords(t),
	})
	if err != nil {
		t.Fatalf("Complete CLI error: %v", err)
	}

	args := readLines(t, filepath.Join(fakeDir, "args.txt"))
	wantArgs := []string{"run", "--standalone", "--agent", "build", "--format", "json", "--model", "opencode/big-pickle", "ping"}
	if strings.Join(args, "\x00") != strings.Join(wantArgs, "\x00") {
		t.Errorf("args = %q, want %q", args, wantArgs)
	}

	env := readLines(t, filepath.Join(fakeDir, "env.txt"))
	xdg, ok := envValue(env, "XDG_CONFIG_HOME")
	if !ok {
		t.Fatal("XDG_CONFIG_HOME not set in the worker environment")
	}
	wantPrefix := filepath.Join(workspace, ".pandorx", "materialized", "opencode") + string(os.PathSeparator)
	if !strings.HasPrefix(xdg, wantPrefix) {
		t.Errorf("XDG_CONFIG_HOME = %q, want a directory under %q", xdg, wantPrefix)
	}
	if v, ok := envValue(env, "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"); !ok || v != "1" {
		t.Errorf("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS = %q (set=%t), want 1", v, ok)
	}
	// The home of the machine reaches the worker untouched. The variable that
	// carries it depends on the operating system.
	homeKey := "HOME"
	if runtime.GOOS == "windows" {
		homeKey = "USERPROFILE"
	}
	wantHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("home of the machine: %v", err)
	}
	if v, ok := envValue(env, homeKey); !ok || v != wantHome {
		t.Errorf("%s = %q, want the untouched %q", homeKey, v, wantHome)
	}

	// The materialized directory is discarded when the execution ends.
	if _, err := os.Stat(xdg); !os.IsNotExist(err) {
		t.Errorf("materialized directory %q still exists after the run", xdg)
	}
}

func TestCompleteCLIWithoutRecordsKeepsCurrentArgsAndEnv(t *testing.T) {
	workspace := t.TempDir()
	fakeDir := t.TempDir()
	bin := fakeOpencode(t, fakeDir)

	// t.Setenv registers the restore of the variable; the Unsetenv after it
	// leaves it unset for this test only.
	for _, key := range []string{"XDG_CONFIG_HOME", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}

	p := NewWithBinary(bin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "opencode/big-pickle",
		Prompt:       "ping",
		WorkspaceDir: workspace,
	})
	if err != nil {
		t.Fatalf("Complete CLI error: %v", err)
	}

	args := readLines(t, filepath.Join(fakeDir, "args.txt"))
	wantArgs := []string{"run", "--format", "json", "--model", "opencode/big-pickle", "ping"}
	if strings.Join(args, "\x00") != strings.Join(wantArgs, "\x00") {
		t.Errorf("args = %q, want %q", args, wantArgs)
	}

	env := readLines(t, filepath.Join(fakeDir, "env.txt"))
	if v, ok := envValue(env, "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"); ok {
		t.Errorf("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS unexpectedly set to %q", v)
	}
	// With no records, XDG_CONFIG_HOME is whatever the parent process had
	// (we unset it), never one pointing at a materialized directory.
	if v, ok := envValue(env, "XDG_CONFIG_HOME"); ok {
		t.Errorf("XDG_CONFIG_HOME unexpectedly set to %q", v)
	}
	if entries, err := os.ReadDir(filepath.Join(workspace, ".pandorx", "materialized", "opencode")); err == nil && len(entries) > 0 {
		t.Errorf("materialized directory created without records: %v", entries)
	}
}

// With capability records, --session, --model and --format json keep their
// place and meaning whether or not the request carries a session.
func TestCompleteCLIWithRecordsSessionModelAndFormatAreStable(t *testing.T) {
	cases := []struct {
		name      string
		sessionID string
		wantArgs  []string
	}{
		{
			name:     "without session",
			wantArgs: []string{"run", "--standalone", "--agent", "build", "--format", "json", "--model", "opencode/big-pickle", "ping"},
		},
		{
			name:      "with session",
			sessionID: "ses_123",
			wantArgs:  []string{"run", "--standalone", "--agent", "build", "--format", "json", "--model", "opencode/big-pickle", "--session", "ses_123", "ping"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workspace := t.TempDir()
			fakeDir := t.TempDir()
			bin := fakeOpencode(t, fakeDir)

			// t.Setenv registers the restore of the variable; the Unsetenv after it
			// leaves it unset for this test only.
			for _, key := range []string{"XDG_CONFIG_HOME", "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"} {
				t.Setenv(key, "")
				os.Unsetenv(key)
			}

			p := NewWithBinary(bin)
			_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
				Model:             "opencode/big-pickle",
				Prompt:            "ping",
				WorkspaceDir:      workspace,
				SessionID:         tc.sessionID,
				CapabilityRecords: sampleRecords(t),
			})
			if err != nil {
				t.Fatalf("Complete CLI error: %v", err)
			}

			args := readLines(t, filepath.Join(fakeDir, "args.txt"))
			if strings.Join(args, "\x00") != strings.Join(tc.wantArgs, "\x00") {
				t.Errorf("args = %q, want %q", args, tc.wantArgs)
			}
		})
	}
}

func TestCompleteCLIWithRecordsFailsWhenBinaryFailsAndStillCleansUp(t *testing.T) {
	workspace := t.TempDir()
	fakeDir := t.TempDir()
	bin := testfake.Install(t, fakeDir, "opencode", testfake.Spec{ExitCode: 3})

	p := NewWithBinary(bin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:             "opencode/big-pickle",
		Prompt:            "ping",
		WorkspaceDir:      workspace,
		CapabilityRecords: sampleRecords(t),
	})
	if err == nil {
		t.Fatal("expected an error when the binary fails")
	}
	entries, readErr := os.ReadDir(filepath.Join(workspace, ".pandorx", "materialized", "opencode"))
	if readErr == nil && len(entries) > 0 {
		t.Errorf("materialized directory not cleaned up after failure: %v", entries)
	}
}

func TestMaterializedConfigDeclaresOnlyRoleMCPsAsReferences(t *testing.T) {
	workspace := t.TempDir()
	persona := filepath.Join(t.TempDir(), "opencode.json")
	personaConfig := `{"permission": {"bash": {"*": "ask"}}, "mcp": {"persona-mcp": {"type": "local", "command": ["persona"], "enabled": true}}}`
	if err := os.WriteFile(persona, []byte(personaConfig), 0o600); err != nil {
		t.Fatalf("write persona config: %v", err)
	}
	restore := setPersonaConfigPath(persona)
	defer restore()

	m, err := materializeCapabilities(workspace, sampleRecords(t))
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	configPath := filepath.Join(m.Dir, "opencode", "opencode.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("generated config is not valid JSON: %v", err)
	}
	if _, ok := config["$schema"]; !ok {
		t.Error("generated config has no $schema")
	}
	mcp, ok := config["mcp"].(map[string]any)
	if !ok {
		t.Fatalf("generated config has no mcp block: %s", data)
	}
	if len(mcp) != 2 {
		t.Errorf("mcp block declares %d servers, want 2: %v", len(mcp), mcp)
	}
	if _, ok := mcp["persona-mcp"]; ok {
		t.Error("mcp block leaks a server from the persona config")
	}
	local, ok := mcp["local-mcp"].(map[string]any)
	if !ok {
		t.Fatalf("local-mcp missing from mcp block: %v", mcp)
	}
	if local["type"] != "local" || local["enabled"] != true {
		t.Errorf("local-mcp = %v, want type=local enabled=true", local)
	}
	cmd, ok := local["command"].([]any)
	if !ok || len(cmd) != 3 || cmd[0] != "codegraph" {
		t.Errorf("local-mcp command = %v, want [codegraph serve --mcp]", local["command"])
	}
	remote, ok := mcp["remote-mcp"].(map[string]any)
	if !ok {
		t.Fatalf("remote-mcp missing from mcp block: %v", mcp)
	}
	if remote["type"] != "remote" || remote["url"] != "https://mcp.example.com/mcp" || remote["enabled"] != true {
		t.Errorf("remote-mcp = %v, want type=remote url=... enabled=true", remote)
	}
	// opencode reads the variables of a local MCP server from "environment";
	// a block under any other key is silently ignored.
	if _, wrong := local["env"]; wrong {
		t.Errorf("local-mcp declares its variables under \"env\", which opencode ignores: %v", local)
	}
	localEnv, ok := local["environment"].(map[string]any)
	if !ok {
		t.Fatalf("local-mcp has no environment block: %v", local)
	}
	if got := localEnv["LOCAL_TOKEN"]; got != "{env:LOCAL_TOKEN_SECRET}" {
		t.Errorf("local-mcp env LOCAL_TOKEN = %v, want {env:LOCAL_TOKEN_SECRET}", got)
	}
}

func TestMaterializedConfigOmitsMCPBlockWhenNoServers(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	m, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	data, err := os.ReadFile(filepath.Join(m.Dir, "opencode", "opencode.json"))
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("generated config is not valid JSON: %v", err)
	}
	if _, ok := config["mcp"]; ok {
		t.Errorf("mcp block present with no servers: %s", data)
	}
}

func TestMaterializedConfigKeepsPersonaPermissionVerbatim(t *testing.T) {
	workspace := t.TempDir()
	persona := filepath.Join(t.TempDir(), "opencode.json")
	permission := `{"bash": {"*": "allow", "git push": "ask"}, "edit": {"*": "deny"}}`
	personaConfig := `{"permission": ` + permission + `, "share": "disabled"}`
	if err := os.WriteFile(persona, []byte(personaConfig), 0o600); err != nil {
		t.Fatalf("write persona config: %v", err)
	}
	restore := setPersonaConfigPath(persona)
	defer restore()

	m, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	data, err := os.ReadFile(filepath.Join(m.Dir, "opencode", "opencode.json"))
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("generated config is not valid JSON: %v", err)
	}
	got, err := json.Marshal(config["permission"])
	if err != nil {
		t.Fatalf("marshal permission: %v", err)
	}
	// Map round-trips cannot preserve key order, so byte-identical is
	// checked through the canonical encoding of both sides instead.
	var wantAny, gotAny any
	if err := json.Unmarshal([]byte(permission), &wantAny); err != nil {
		t.Fatalf("parse want: %v", err)
	}
	if err := json.Unmarshal(got, &gotAny); err != nil {
		t.Fatalf("parse got: %v", err)
	}
	wantBytes, err := json.Marshal(wantAny)
	if err != nil {
		t.Fatalf("marshal want: %v", err)
	}
	gotBytes, err := json.Marshal(gotAny)
	if err != nil {
		t.Fatalf("marshal got: %v", err)
	}
	if !bytes.Equal(wantBytes, gotBytes) {
		t.Errorf("permission = %s, want %s", got, permission)
	}
}

func TestMaterializedConfigFallsBackToEmbeddedPermission(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	m, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	data, err := os.ReadFile(filepath.Join(m.Dir, "opencode", "opencode.json"))
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("generated config is not valid JSON: %v", err)
	}
	permission, ok := config["permission"].(map[string]any)
	if !ok {
		t.Fatalf("embedded config has no permission block: %s", data)
	}
	bash, ok := permission["bash"].(map[string]any)
	if !ok {
		t.Fatalf("embedded permission has no bash block: %v", permission)
	}
	for _, rule := range []string{"git push --force*", "git reset --hard*", "git clean -f*", "chmod -R 777*", "chown -R *"} {
		if bash[rule] != "deny" {
			t.Errorf("embedded policy bash[%q] = %v, want deny", rule, bash[rule])
		}
	}
	if bash["git push"] != "ask" {
		t.Errorf("embedded policy bash[%q] = %v, want ask", "git push", bash["git push"])
	}
}

func TestMaterializedDirIs0700UnderWorkspaceAndCleanupRemovesIt(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	m, err := materializeCapabilities(workspace, sampleRecords(t))
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	root := filepath.Join(workspace, ".pandorx", "materialized", "opencode")
	if !strings.HasPrefix(m.Dir, root+string(os.PathSeparator)) {
		t.Errorf("Dir = %q, want under %q", m.Dir, root)
	}
	info, err := os.Stat(m.Dir)
	if err != nil {
		t.Fatalf("stat materialized dir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("materialized dir perm = %o, want 700", perm)
	}
	if err := m.Cleanup(); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if _, err := os.Stat(m.Dir); !os.IsNotExist(err) {
		t.Errorf("materialized dir still exists after cleanup")
	}
	// Cleanup is documented as safe to call more than once.
	if err := m.Cleanup(); err != nil {
		t.Errorf("second Cleanup call: %v", err)
	}
	if _, err := os.Stat(m.Dir); !os.IsNotExist(err) {
		t.Errorf("materialized dir reappeared after second cleanup")
	}
}

func TestMaterializedSkillsCopiesOnlyRoleSkills(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	skillSource := filepath.Join(t.TempDir(), "SKILL.md")
	body := "# role-skill\n\nOnly this one.\n"
	if err := os.WriteFile(skillSource, []byte(body), 0o600); err != nil {
		t.Fatalf("write skill source: %v", err)
	}
	records := &run_flow.CapabilityRecords{
		Skills: []governance.Skill{
			{ID: "role-skill", Version: "1.0.0", Path: skillSource},
			{ID: "pathless-skill", Version: "1.0.0"},
			{ID: "unreadable-skill", Version: "1.0.0", Path: filepath.Join(t.TempDir(), "missing", "SKILL.md")},
		},
	}

	m, err := materializeCapabilities(workspace, records)
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	copied := filepath.Join(m.Dir, "opencode", "skills", "role-skill", "SKILL.md")
	data, err := os.ReadFile(copied)
	if err != nil {
		t.Fatalf("read copied skill: %v", err)
	}
	if string(data) != body {
		t.Errorf("copied skill = %q, want %q", data, body)
	}
	skillsRoot := filepath.Join(m.Dir, "opencode", "skills")
	entries, err := os.ReadDir(skillsRoot)
	if err != nil {
		t.Fatalf("read skills dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "role-skill" {
		t.Errorf("skills dir = %v, want only role-skill", entries)
	}
}

func TestCompleteCLIWithRecordsOverridesInheritedXDGConfigHome(t *testing.T) {
	workspace := t.TempDir()
	fakeDir := t.TempDir()
	bin := fakeOpencode(t, fakeDir)

	// A parent process that already carries the two variables must not
	// shadow the materialized values.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "persona-config"))
	t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", "0")

	p := NewWithBinary(bin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:             "opencode/big-pickle",
		Prompt:            "ping",
		WorkspaceDir:      workspace,
		CapabilityRecords: sampleRecords(t),
	})
	if err != nil {
		t.Fatalf("Complete CLI error: %v", err)
	}

	env := readLines(t, filepath.Join(fakeDir, "env.txt"))
	var xdgEntries, odsEntries []string
	for _, line := range env {
		name, _, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch name {
		case "XDG_CONFIG_HOME":
			xdgEntries = append(xdgEntries, line)
		case "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS":
			odsEntries = append(odsEntries, line)
		}
	}
	if len(xdgEntries) != 1 {
		t.Fatalf("worker env has %d XDG_CONFIG_HOME entries, want 1: %v", len(xdgEntries), xdgEntries)
	}
	wantPrefix := filepath.Join(workspace, ".pandorx", "materialized", "opencode") + string(os.PathSeparator)
	if !strings.HasPrefix(strings.TrimPrefix(xdgEntries[0], "XDG_CONFIG_HOME="), wantPrefix) {
		t.Errorf("XDG_CONFIG_HOME = %q, want a directory under %q", xdgEntries[0], wantPrefix)
	}
	if len(odsEntries) != 1 || odsEntries[0] != "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1" {
		t.Errorf("OPENCODE_DISABLE_CLAUDE_CODE_SKILLS entries = %v, want exactly [OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1]", odsEntries)
	}
}

func TestEnvReferenceFallbacks(t *testing.T) {
	cases := []struct {
		name string
		ref  string
		key  string
		want string
	}{
		{"env scheme uses the ref target", "env://LOCAL_TOKEN_SECRET", "LOCAL_TOKEN", "{env:LOCAL_TOKEN_SECRET}"},
		{"literal value falls back to the whole literal", "literal-value", "TOKEN", "{env:literal-value}"},
		{"non-env scheme falls back to the part after the scheme", "https://example.com/token", "TOKEN", "{env:example.com/token}"},
		{"empty ref falls back to the key", "", "TOKEN", "{env:TOKEN}"},
		{"scheme with empty target falls back to the key", "env://", "TOKEN", "{env:TOKEN}"},
		{"surrounding whitespace is trimmed", "  env://SPACED  ", "TOKEN", "{env:SPACED}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := envReference(tc.ref, tc.key); got != tc.want {
				t.Errorf("envReference(%q, %q) = %q, want %q", tc.ref, tc.key, got, tc.want)
			}
		})
	}
}

func TestSafeSkillIDEdgeCases(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"role-skill", true},
		{"skill_1-x.y", true},
		{"../escape", false},
		{"..", false},
		{"/abs/path", false},
		{"a/b", false},
		{`a\b`, false},
		{"", false},
		{"   ", false},
		{"./role-skill", false},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("id=%q", tc.id), func(t *testing.T) {
			if got := safeSkillID(tc.id); got != tc.want {
				t.Errorf("safeSkillID(%q) = %t, want %t", tc.id, got, tc.want)
			}
		})
	}
}

func TestMaterializedEnvCarriesConfigHomeAndDisablesClaudeCodeSkills(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	m, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	joined := strings.Join(m.Env, "\x00")
	if !strings.Contains(joined, "XDG_CONFIG_HOME="+m.Dir) {
		t.Errorf("Env = %v, want XDG_CONFIG_HOME=%s", m.Env, m.Dir)
	}
	if !strings.Contains(joined, "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1") {
		t.Errorf("Env = %v, want OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1", m.Env)
	}
	for _, entry := range m.Env {
		if strings.HasPrefix(entry, "HOME=") {
			t.Errorf("Env modifies HOME: %q", entry)
		}
	}
}

// The catalog stores the path of a skill with a literal "~" (for example
// "~/.agents/skills/go-testing/SKILL.md"). A path that is read as it is
// never opens, and the skill would be skipped without a word.
func TestMaterializedSkillsExpandsTheHomeOfACatalogPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	skillDir := filepath.Join(home, ".agents", "skills", "from-home")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# from-home\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing.json"))
	defer restore()

	m, err := materializeCapabilities(t.TempDir(), &run_flow.CapabilityRecords{
		Skills: []governance.Skill{{ID: "from-home", Version: "1.0.0", Path: "~/.agents/skills/from-home/SKILL.md"}},
	})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}
	defer m.Cleanup()

	data, err := os.ReadFile(filepath.Join(m.Dir, "opencode", "skills", "from-home", "SKILL.md"))
	if err != nil {
		t.Fatalf("the skill with a ~ path was not copied: %v", err)
	}
	if string(data) != body {
		t.Errorf("copied skill = %q, want %q", data, body)
	}
}

// A policy of the person that exists but cannot be read must not be replaced
// by the embedded one: the embedded policy allows bash by default, so a
// person with a stricter block would silently get a looser worker.
func TestMaterializeRefusesAPersonaConfigItCannotRead(t *testing.T) {
	cases := map[string]string{
		"comments (jsonc)": "{\n  // my policy\n  \"permission\": {\"bash\": {\"*\": \"ask\"}}\n}\n",
		"broken json":      "{ not json",
		"bad permission":   "{\"permission\": {\"bash\": ",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			path := filepath.Join(t.TempDir(), "opencode.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			restore := setPersonaConfigPath(path)
			defer restore()

			m, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{})
			if err == nil {
				_ = m.Cleanup()
				t.Fatal("an unreadable persona policy was replaced by the embedded one")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("the error does not name the file: %v", err)
			}
			// Nothing is left behind.
			entries, _ := os.ReadDir(filepath.Join(workspace, ".pandorx", "materialized", "opencode"))
			if len(entries) != 0 {
				t.Errorf("a failed materialization left %d entries behind", len(entries))
			}
		})
	}
}

// A person without a policy (no file, or a file without a permission block)
// has nothing the embedded policy could be looser than.
func TestMaterializeUsesTheEmbeddedPolicyWhenThePersonaHasNone(t *testing.T) {
	noBlock := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(noBlock, []byte(`{"mcp": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"missing file":        filepath.Join(t.TempDir(), "missing.json"),
		"no permission block": noBlock,
	} {
		t.Run(name, func(t *testing.T) {
			restore := setPersonaConfigPath(path)
			defer restore()
			m, err := materializeCapabilities(t.TempDir(), &run_flow.CapabilityRecords{})
			if err != nil {
				t.Fatalf("materializeCapabilities: %v", err)
			}
			defer m.Cleanup()
			data, err := os.ReadFile(filepath.Join(m.Dir, "opencode", "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "git push --force*") {
				t.Errorf("the generated config does not carry the embedded policy: %s", data)
			}
		})
	}
}
