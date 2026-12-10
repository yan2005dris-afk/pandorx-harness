package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/list_agents"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

type stubEnv struct {
	home     string
	paths    map[string]string
	versions map[string]string
	existing map[string]bool
	env      map[string]string
}

func (s *stubEnv) HomeDir() (string, error) { return s.home, nil }

func (s *stubEnv) Env(name string) string { return s.env[name] }

func (s *stubEnv) LookPath(binary string) (string, error) {
	p, ok := s.paths[binary]
	if !ok {
		return "", errors.New("not found")
	}
	return p, nil
}

func (s *stubEnv) PathExists(path string) (bool, error) { return s.existing[path], nil }

func (s *stubEnv) IsDir(string) (bool, error) { return false, nil }

func (s *stubEnv) FileVersion(_ context.Context, p string) (string, error) {
	v, ok := s.versions[p]
	if !ok {
		return "", errors.New("no version")
	}
	return v, nil
}

type stubManifest struct {
	managed map[agents.AgentID]bool
	err     error
}

func (m stubManifest) ManagedAgents(context.Context) (map[agents.AgentID]bool, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.managed, nil
}

func newTestServices() (*list_agents.Service, *detect_agents.Service) {
	descriptors := []agents.Descriptor{
		{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
			Locations: []agents.LocationSpec{
				{
					Path:     "/home/dev/.claude/settings.json",
					Kind:     agents.LocationConfig,
					Writable: true,
					Purpose:  "user settings",
				},
				{
					Path:    "/home/dev/.claude.json",
					Kind:    agents.LocationState,
					Purpose: "session state and credentials",
				},
			},
		},
		{
			ID:          agents.AgentCodex,
			DisplayName: "Codex",
			Binaries:    []string{"codex"},
		},
		{
			ID:          agents.AgentAntigravity,
			DisplayName: "Antigravity",
			Binaries:    []string{"agy"},
		},
	}
	env := &stubEnv{
		home:     "/home/dev",
		paths:    map[string]string{"claude": "/usr/bin/claude", "codex": "/usr/bin/codex"},
		versions: map[string]string{"/usr/bin/claude": "2.1.238 (Claude Code)", "/usr/bin/codex": "codex-cli 0.163.0"},
		existing: map[string]bool{"/home/dev/.claude/settings.json": true},
	}
	lister := list_agents.NewService(descriptors)
	detector := detect_agents.NewService(env, stubManifest{}, descriptors, "/work")
	return lister, detector
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	lister, detector := newTestServices()
	return runCmd(t, lister, detector, args...)
}

func runCmd(t *testing.T, lister Lister, detector Detector, args ...string) (string, error) {
	t.Helper()
	cmd := NewAgentCmd(lister, detector)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestAgentList(t *testing.T) {
	out, err := run(t, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, id := range []string{"claude", "codex", "antigravity"} {
		if !strings.Contains(out, id) {
			t.Errorf("list output missing agent %q\n%s", id, out)
		}
	}
}

// TestAgentListShowsLocations pins the command's own promise: list describes
// the configuration locations each agent owns, so the paths must be printed.
func TestAgentListShowsLocations(t *testing.T) {
	out, err := run(t, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "/home/dev/.claude/settings.json") {
		t.Errorf("list output missing the user configuration location\n%s", out)
	}
	if !strings.Contains(out, "/home/dev/.claude.json") {
		t.Errorf("list output missing the read-only state location\n%s", out)
	}
}

// TestAgentListShowsTheRootAndItsVariable pins the half of the answer the
// list was missing: where an agent keeps its configuration, and the variable
// that moves that place when the user relocates it. A root without its
// variable is half an answer, because a machine that relocates the root
// would keep its configuration somewhere the list does not name.
//
// The assertion is per agent block and not a search over the whole output:
// a root that belongs to another agent has to be a failure, and a substring
// search over the whole output cannot tell the two apart.
func TestAgentListShowsTheRootAndItsVariable(t *testing.T) {
	registry := agents.Registry()
	lister := list_agents.NewService(registry)
	detector := detect_agents.NewService(&stubEnv{home: "/home/dev"}, stubManifest{}, registry, "/work")
	out, err := runCmd(t, lister, detector, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	blocks := agentBlocks(t, out)

	cases := map[string][]string{
		"claude": {"~/.claude", "CLAUDE_CONFIG_DIR"},
		"codex":  {"~/.codex", "CODEX_HOME"},
		"mcode":  {"~/.minimax", "MINIMAX_DATA_DIR"},
	}
	for id, wants := range cases {
		block, ok := blocks[id]
		if !ok {
			t.Errorf("the list has no block for %q\n%s", id, out)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(block, want) {
				t.Errorf("the block of %q does not name %q\n%s", id, want, block)
			}
		}
		for other, foreign := range cases {
			if other == id {
				continue
			}
			for _, name := range foreign {
				if strings.Contains(block, name) {
					t.Errorf("the block of %q names %q, which belongs to %q\n%s", id, name, other, block)
				}
			}
		}
	}

	// An agent whose root never moves says so by not claiming a variable.
	if block, ok := blocks["antigravity"]; ok && strings.Contains(block, "relocated by") {
		t.Errorf("the block of antigravity claims a relocation variable it does not have\n%s", block)
	}
}

// agentBlocks splits the list output into one block per agent, so a test can
// assert what belongs to an agent and what does not.
func agentBlocks(t *testing.T, out string) map[string]string {
	t.Helper()

	blocks := map[string]string{}
	var id string
	var body strings.Builder

	flush := func() {
		if id != "" {
			blocks[id] = body.String()
		}
		body.Reset()
		id = ""
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, " ") {
			head, _, ok := strings.Cut(line, " — ")
			if ok && head != "" && !strings.ContainsAny(head, " \t") {
				flush()
				id = head
				continue
			}
		}
		body.WriteString(line)
		body.WriteString("\n")
	}
	flush()
	return blocks
}

func TestAgentDetectHuman(t *testing.T) {
	out, err := run(t, "detect")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !strings.Contains(out, "Claude Code") {
		t.Errorf("detect output missing the display name\n%s", out)
	}
	if !strings.Contains(out, "2.1.238") {
		t.Errorf("detect output missing the version\n%s", out)
	}
	if !strings.Contains(out, "Codex") {
		t.Errorf("detect output missing the second agent\n%s", out)
	}
}

// TestAgentDetectShowsManagedState pins that the managed branch is rendered.
func TestAgentDetectShowsManagedState(t *testing.T) {
	descriptors := []agents.Descriptor{{
		ID:          agents.AgentClaude,
		DisplayName: "Claude Code",
		Binaries:    []string{"claude"},
	}}
	lister := list_agents.NewService(descriptors)
	detector := detect_agents.NewService(
		&stubEnv{home: "/home/dev", paths: map[string]string{"claude": "/usr/bin/claude"}},
		stubManifest{managed: map[agents.AgentID]bool{agents.AgentClaude: true}},
		descriptors,
		"/work",
	)

	out, err := runCmd(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !strings.Contains(out, "managed:    yes") {
		t.Errorf("detect output missing the managed branch\n%s", out)
	}
}

// TestAgentDetectShowsUnavailableVersion pins that a failed version probe is
// rendered as an unavailable version rather than silently omitted.
func TestAgentDetectShowsUnavailableVersion(t *testing.T) {
	descriptors := []agents.Descriptor{{
		ID:          agents.AgentClaude,
		DisplayName: "Claude Code",
		Binaries:    []string{"claude"},
	}}
	lister := list_agents.NewService(descriptors)
	detector := detect_agents.NewService(
		&stubEnv{home: "/home/dev", paths: map[string]string{"claude": "/usr/bin/claude"}},
		stubManifest{},
		descriptors,
		"/work",
	)

	out, err := runCmd(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !strings.Contains(out, "unavailable") {
		t.Errorf("detect output missing the unavailable version branch\n%s", out)
	}
}

// TestAgentDetectSanitizesAgentOutput pins that text produced by an external
// binary cannot carry terminal control sequences into the report.
func TestAgentDetectSanitizesAgentOutput(t *testing.T) {
	descriptors := []agents.Descriptor{{
		ID:          agents.AgentClaude,
		DisplayName: "Claude Code",
		Binaries:    []string{"claude"},
	}}
	lister := list_agents.NewService(descriptors)
	detector := detect_agents.NewService(
		&stubEnv{
			home:     "/home/dev",
			paths:    map[string]string{"claude": "/usr/bin/claude"},
			versions: map[string]string{"/usr/bin/claude": "1.0\x1b[31mred\x07"},
		},
		stubManifest{},
		descriptors,
		"/work",
	)

	out, err := runCmd(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "\x07") {
		t.Errorf("detect output carries control characters from the agent binary: %q", out)
	}
}

func TestAgentDetectJSON(t *testing.T) {
	out, err := run(t, "detect", "--json")
	if err != nil {
		t.Fatalf("detect --json: %v", err)
	}

	var got []agents.Detection
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 detections, got %d", len(got))
	}
	if got[0].ID != agents.AgentClaude {
		t.Errorf("first detection id = %q, want %q", got[0].ID, agents.AgentClaude)
	}
	if got[0].Status != agents.AgentStatusInstalled {
		t.Errorf("first detection status = %q, want installed", got[0].Status)
	}
	if got[0].Version != "2.1.238 (Claude Code)" {
		t.Errorf("first detection version = %q", got[0].Version)
	}
	if got[2].ID != agents.AgentAntigravity || got[2].Status != agents.AgentStatusNotInstalled {
		t.Errorf("antigravity detection = %+v", got[2])
	}
}

func TestAgentDetectFiltered(t *testing.T) {
	out, err := run(t, "detect", "codex", "--json")
	if err != nil {
		t.Fatalf("detect codex --json: %v", err)
	}
	var got []agents.Detection
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(got))
	}
	if got[0].ID != agents.AgentCodex {
		t.Errorf("id = %q, want codex", got[0].ID)
	}
}

func TestAgentDetectUnknownID(t *testing.T) {
	if _, err := run(t, "detect", "nope"); err == nil {
		t.Fatal("expected an error for an unknown agent id")
	}
}
