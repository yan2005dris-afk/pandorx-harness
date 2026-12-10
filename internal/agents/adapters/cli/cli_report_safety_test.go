package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/list_agents"
)

// probeEnv is an Environment whose paths can fail to be inspected, and whose
// agent text can carry terminal control characters.
type probeEnv struct {
	home       string
	path       string
	version    string
	probeError error
}

func (p probeEnv) HomeDir() (string, error) { return p.home, nil }

func (p probeEnv) LookPath(string) (string, error) { return p.path, nil }

func (p probeEnv) PathExists(string) (bool, error) {
	if p.probeError != nil {
		return false, p.probeError
	}
	return true, nil
}

func (p probeEnv) IsDir(string) (bool, error) { return false, nil }

func (p probeEnv) Env(string) string { return "" }

func (p probeEnv) FileVersion(context.Context, string) (string, error) {
	return p.version, nil
}

// probeManifest reports a fixed managed set, or a failure.
type probeManifest struct {
	managed map[agents.AgentID]bool
	err     error
}

func (m probeManifest) ManagedAgents(context.Context) (map[agents.AgentID]bool, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.managed, nil
}

// runProbe executes the agent command family against lister and detector and returns the
// rendered output.
func runProbe(t *testing.T, lister Lister, detector Detector, args ...string) (string, error) {
	t.Helper()
	cmd := NewAgentCmd(lister, detector)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func probeServices(env detect_agents.Environment, manifest detect_agents.ManifestReader) (*list_agents.Service, *detect_agents.Service) {
	descriptors := []agents.Descriptor{{
		ID:          agents.AgentClaude,
		DisplayName: "Claude Code",
		Binaries:    []string{"claude"},
		Locations: []agents.LocationSpec{{
			Path:     "/home/dev/.claude/settings.json",
			Kind:     agents.LocationConfig,
			Writable: true,
			Purpose:  "user settings",
		}},
	}}
	lister := list_agents.NewService(descriptors)
	detector := detect_agents.NewService(env, manifest, descriptors, "/work")
	return lister, detector
}

// TestAgentDetectRendersUnknownManagedState proves a manifest failure is
// reported as an unknown managed state and never as a flat "not managed".
func TestAgentDetectRendersUnknownManagedState(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{home: "/home/dev", path: "/usr/bin/claude", version: "1.0.0"},
		probeManifest{err: errors.New("manifest unreadable")},
	)

	out, err := runProbe(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !strings.Contains(out, "managed:    unknown") {
		t.Errorf("detect output does not report the managed state as unknown\n%s", out)
	}
	if !strings.Contains(out, "manifest unreadable") {
		t.Errorf("detect output does not surface the manifest failure\n%s", out)
	}
	if strings.Contains(out, "managed:    no") {
		t.Errorf("detect output reports a false 'not managed'\n%s", out)
	}
}

// TestAgentDetectJSONReportsUnknownManagedState proves the machine-readable
// payload carries the unknown state as null, so a consumer that reads only
// the managed field cannot conclude that nothing is managed.
func TestAgentDetectJSONReportsUnknownManagedState(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{home: "/home/dev", path: "/usr/bin/claude", version: "1.0.0"},
		probeManifest{err: errors.New("manifest unreadable")},
	)

	out, err := runProbe(t, lister, detector, "detect", "--json")
	if err != nil {
		t.Fatalf("detect --json: %v", err)
	}

	var raw []map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if len(raw) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(raw))
	}
	value, present := raw[0]["managed"]
	if !present {
		t.Fatal("the JSON payload dropped the managed field")
	}
	if value != nil {
		t.Errorf("managed = %v, want null for an unknown managed state", value)
	}
	if _, ok := raw[0]["manifest_error"]; !ok {
		t.Errorf("the JSON payload dropped the manifest_error field\n%s", out)
	}
}

// TestAgentDetectRendersUnprobeableLocation proves a configuration location
// that cannot be inspected is marked unknown, not absent.
func TestAgentDetectRendersUnprobeableLocation(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{home: "/home/dev", path: "/usr/bin/claude", version: "1.0.0", probeError: errors.New("permission denied")},
		probeManifest{},
	)

	out, err := runProbe(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !strings.Contains(out, "[?]") {
		t.Errorf("detect output does not mark the unprobeable location as unknown\n%s", out)
	}
	if !strings.Contains(out, "could not be inspected") {
		t.Errorf("detect output does not surface the probe failure\n%s", out)
	}
	if !strings.Contains(out, "permission denied") {
		t.Errorf("detect output does not name the probe failure\n%s", out)
	}
}

// TestAgentDetectSanitizesEveryAgentText proves no text produced by an
// external agent binary can carry terminal control characters into the
// human-readable report.
func TestAgentDetectSanitizesEveryAgentText(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{
			home:    "/home/dev",
			path:    "/usr/bin/claude\x1b[31m",
			version: "1.0\x1b[31mred\x07",
		},
		probeManifest{},
	)

	out, err := runProbe(t, lister, detector, "detect", "claude")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	for _, bad := range []string{"\x1b", "\x07", "\x1b[31m"} {
		if strings.Contains(out, bad) {
			t.Errorf("detect output carries the control sequence %q from the agent binary: %q", bad, out)
		}
	}
}

// TestAgentListPrintsEveryLocation proves `agent list` prints the
// configuration locations each agent owns, as its own help text promises.
func TestAgentListPrintsEveryLocation(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{home: "/home/dev", path: "/usr/bin/claude", version: "1.0.0"},
		probeManifest{},
	)

	out, err := runProbe(t, lister, detector, "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "/home/dev/.claude/settings.json") {
		t.Errorf("list output does not print the configuration location\n%s", out)
	}
	if !strings.Contains(out, "writable") {
		t.Errorf("list output does not print the write policy\n%s", out)
	}
}

// TestAgentDetectJSONKeepsThePublishedContract pins the JSON field names,
// so a renamed or removed field fails the build.
func TestAgentDetectJSONKeepsThePublishedContract(t *testing.T) {
	lister, detector := probeServices(
		probeEnv{home: "/home/dev", path: "/usr/bin/claude", version: "1.0.0"},
		probeManifest{},
	)

	out, err := runProbe(t, lister, detector, "detect", "--json")
	if err != nil {
		t.Fatalf("detect --json: %v", err)
	}

	var raw []map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if len(raw) != 1 {
		t.Fatalf("expected 1 detection, got %d", len(raw))
	}

	for _, field := range []string{
		"id", "display_name", "status", "executable_path", "version",
		"locations", "managed",
	} {
		if _, ok := raw[0][field]; !ok {
			t.Errorf("the JSON contract lost the field %q\n%s", field, out)
		}
	}

	locations, ok := raw[0]["locations"].([]any)
	if !ok || len(locations) != 1 {
		t.Fatalf("expected 1 location, got %v", raw[0]["locations"])
	}
	loc, ok := locations[0].(map[string]any)
	if !ok {
		t.Fatalf("unexpected location payload: %v", locations[0])
	}
	for _, field := range []string{"path", "kind", "exists", "is_dir", "writable", "purpose"} {
		if _, ok := loc[field]; !ok {
			t.Errorf("the JSON contract lost the location field %q\n%s", field, out)
		}
	}
}
