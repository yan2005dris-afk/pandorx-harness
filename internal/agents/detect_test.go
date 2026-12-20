package agents_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
)

// fakeEnv is a scripted Environment for table-driven detection tests.
type fakeEnv struct {
	home       string
	homeErr    error
	paths      map[string]string // binary -> resolved path
	lookErr    map[string]error
	existing   map[string]bool
	dirs       map[string]bool
	pathErr    map[string]error
	versions   map[string]string
	versionErr map[string]error
	env        map[string]string
}

func newFakeEnv(home string) *fakeEnv {
	return &fakeEnv{
		home:       home,
		paths:      map[string]string{},
		lookErr:    map[string]error{},
		existing:   map[string]bool{},
		dirs:       map[string]bool{},
		pathErr:    map[string]error{},
		versions:   map[string]string{},
		versionErr: map[string]error{},
		env:        map[string]string{},
	}
}

func (f *fakeEnv) Env(name string) string { return f.env[name] }

func (f *fakeEnv) HomeDir() (string, error) { return f.home, f.homeErr }

func (f *fakeEnv) LookPath(binary string) (string, error) {
	if err, ok := f.lookErr[binary]; ok {
		return "", err
	}
	p, ok := f.paths[binary]
	if !ok {
		return "", errors.New("executable not found in $PATH")
	}
	return p, nil
}

func (f *fakeEnv) PathExists(path string) (bool, error) {
	if err, ok := f.pathErr[path]; ok {
		return false, err
	}
	return f.existing[path], nil
}

func (f *fakeEnv) IsDir(path string) (bool, error) { return f.dirs[path], nil }

func (f *fakeEnv) FileVersion(_ context.Context, binaryPath string) (string, error) {
	if err, ok := f.versionErr[binaryPath]; ok {
		return "", err
	}
	v, ok := f.versions[binaryPath]
	if !ok {
		return "", errors.New("no version recorded")
	}
	return v, nil
}

// fakeManifest reports a fixed managed set.
type fakeManifest struct {
	managed map[agents.AgentID]bool
	err     error
}

func (m fakeManifest) ManagedAgents(context.Context) (map[agents.AgentID]bool, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.managed, nil
}

func TestServiceDetect(t *testing.T) {
	home := "/home/dev"
	claudeSettings := filepath.Join(home, ".claude", "settings.json")

	t.Run("agent not installed is reported as not installed", func(t *testing.T) {
		env := newFakeEnv(home)
		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
			Locations: []agents.LocationSpec{{
				Path:     filepath.Join(home, ".claude", "settings.json"),
				Kind:     agents.LocationConfig,
				Writable: true,
				Purpose:  "user settings",
			}},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("expected 1 detection, got %d", len(got))
		}
		d := got[0]
		if d.Status != agents.AgentStatusNotInstalled {
			t.Errorf("status = %q, want %q", d.Status, agents.AgentStatusNotInstalled)
		}
		if d.ExecutablePath != "" {
			t.Errorf("executable path = %q, want empty", d.ExecutablePath)
		}
		if d.Version != "" {
			t.Errorf("version = %q, want empty", d.Version)
		}
	})

	t.Run("installed agent reports path, version and existing locations", func(t *testing.T) {
		env := newFakeEnv(home)
		env.paths["claude"] = "/usr/bin/claude"
		env.versions["/usr/bin/claude"] = "2.1.238 (Claude Code)"
		env.existing[claudeSettings] = true
		env.dirs[claudeSettings] = false

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
			Locations: []agents.LocationSpec{{
				Path:     claudeSettings,
				Kind:     agents.LocationConfig,
				Writable: true,
				Purpose:  "user settings",
			}},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		d := got[0]
		if d.Status != agents.AgentStatusInstalled {
			t.Errorf("status = %q, want %q", d.Status, agents.AgentStatusInstalled)
		}
		if d.ExecutablePath != "/usr/bin/claude" {
			t.Errorf("executable path = %q, want /usr/bin/claude", d.ExecutablePath)
		}
		if d.Version != "2.1.238 (Claude Code)" {
			t.Errorf("version = %q", d.Version)
		}
		if len(d.Locations) != 1 || !d.Locations[0].Exists {
			t.Fatalf("expected 1 existing location, got %+v", d.Locations)
		}
		if !d.Locations[0].Writable {
			t.Error("expected location to be writable")
		}
	})

	t.Run("version failure degrades the report instead of failing detection", func(t *testing.T) {
		env := newFakeEnv(home)
		env.paths["claude"] = "/usr/bin/claude"
		env.versionErr["/usr/bin/claude"] = errors.New("boom")

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		d := got[0]
		if d.Status != agents.AgentStatusInstalled {
			t.Errorf("status = %q, want installed", d.Status)
		}
		if d.Version != "" {
			t.Errorf("version = %q, want empty", d.Version)
		}
		if d.VersionError == "" {
			t.Error("expected a version error to be reported")
		}
	})

	t.Run("detect filters by agent id", func(t *testing.T) {
		env := newFakeEnv(home)
		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{
			{ID: agents.AgentClaude, DisplayName: "Claude Code", Binaries: []string{"claude"}},
			{ID: agents.AgentCodex, DisplayName: "Codex", Binaries: []string{"codex"}},
		}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), []agents.AgentID{agents.AgentCodex})
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("expected 1 detection, got %d", len(got))
		}
		if got[0].ID != agents.AgentCodex {
			t.Errorf("id = %q, want %q", got[0].ID, agents.AgentCodex)
		}
	})

	t.Run("unknown agent id is reported as an error", func(t *testing.T) {
		env := newFakeEnv(home)
		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{
			{ID: agents.AgentClaude, DisplayName: "Claude Code", Binaries: []string{"claude"}},
		}, "/work")

		if _, err := svc.DetectInstalledAgents(context.Background(), []agents.AgentID{"nope"}); err == nil {
			t.Fatal("expected an error for an unknown agent id")
		}
	})

	t.Run("home directory failure is reported", func(t *testing.T) {
		env := newFakeEnv(home)
		env.homeErr = errors.New("no home")
		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{
			{ID: agents.AgentClaude, DisplayName: "Claude Code", Binaries: []string{"claude"}},
		}, "/work")

		if _, err := svc.DetectInstalledAgents(context.Background(), nil); err == nil {
			t.Fatal("expected an error when the home directory cannot be resolved")
		}
	})

	t.Run("managed state comes from the manifest", func(t *testing.T) {
		env := newFakeEnv(home)
		env.paths["codex"] = "/usr/bin/codex"
		env.versions["/usr/bin/codex"] = "codex-cli 0.163.0"

		svc := agents.NewDetectService(env, fakeManifest{managed: map[agents.AgentID]bool{
			agents.AgentCodex: true,
		}}, []agents.Descriptor{{
			ID:          agents.AgentCodex,
			DisplayName: "Codex",
			Binaries:    []string{"codex"},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		if got[0].Managed == nil || !*got[0].Managed {
			t.Error("expected the agent to be reported as managed")
		}
	})

	t.Run("manifest failure is reported instead of being read as not managed", func(t *testing.T) {
		env := newFakeEnv(home)
		svc := agents.NewDetectService(env, fakeManifest{err: errors.New("manifest unreadable")}, []agents.Descriptor{{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		if got[0].Managed != nil {
			t.Errorf("managed = %v, want an unknown state when the manifest cannot be read", *got[0].Managed)
		}
		if got[0].ManifestError == "" {
			t.Error("expected the manifest failure to be surfaced, not swallowed")
		}
	})

	t.Run("a location that cannot be probed is reported as unknown, not absent", func(t *testing.T) {
		env := newFakeEnv(home)
		locked := filepath.Join(home, ".claude", "settings.json")
		env.pathErr[locked] = errors.New("permission denied")

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{{
			ID:          agents.AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
			Locations: []agents.LocationSpec{{
				Path:     locked,
				Kind:     agents.LocationConfig,
				Writable: true,
				Purpose:  "user settings",
			}},
		}}, "/work")

		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}
		loc := got[0].Locations[0]
		if loc.Exists {
			t.Error("a path that could not be probed must not be reported as existing")
		}
		if loc.ProbeError == "" {
			t.Error("expected the probe failure to be surfaced")
		}
	})
}

func TestServiceDetectRelocatedRoot(t *testing.T) {
	home := "/home/dev"

	descriptor := agents.Descriptor{
		ID:          agents.AgentClaude,
		DisplayName: "Claude Code",
		Binaries:    []string{"claude"},
		Root:        agents.RootSpec{Default: "~/.claude", EnvVar: "CLAUDE_CONFIG_DIR"},
		Locations: []agents.LocationSpec{
			{Path: "~/.claude/settings.json", Kind: agents.LocationConfig, Writable: true, Purpose: "user settings"},
			{Path: "~/.claude.json", Kind: agents.LocationState, Purpose: "session state"},
		},
	}

	t.Run("relocated root is inspected at the relocated path", func(t *testing.T) {
		env := newFakeEnv(home)
		env.env["CLAUDE_CONFIG_DIR"] = "/srv/tenant-a"
		relocated := filepath.Join("/srv", "tenant-a", "settings.json")
		env.existing[relocated] = true

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{descriptor}, "/work")
		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}

		settings := got[0].Locations[0]
		if settings.Path != relocated {
			t.Errorf("settings path = %q, want %q", settings.Path, relocated)
		}
		if !settings.Exists {
			t.Error("expected the relocated settings file to be reported as existing")
		}
	})

	t.Run("a sibling file outside the root is not relocated", func(t *testing.T) {
		env := newFakeEnv(home)
		env.env["CLAUDE_CONFIG_DIR"] = "/srv/tenant-a"

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{descriptor}, "/work")
		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}

		state := got[0].Locations[1]
		want := filepath.Join(home, ".claude.json")
		if state.Path != want {
			t.Errorf("state path = %q, want %q", state.Path, want)
		}
	})

	t.Run("an unset variable leaves the default root in place", func(t *testing.T) {
		env := newFakeEnv(home)
		defaultSettings := filepath.Join(home, ".claude", "settings.json")
		env.existing[defaultSettings] = true

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{descriptor}, "/work")
		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}

		settings := got[0].Locations[0]
		if settings.Path != defaultSettings {
			t.Errorf("settings path = %q, want %q", settings.Path, defaultSettings)
		}
		if !settings.Exists {
			t.Error("expected the default settings file to be reported as existing")
		}
	})

	t.Run("a root with a trailing separator yields a clean path", func(t *testing.T) {
		env := newFakeEnv(home)
		env.env["CLAUDE_CONFIG_DIR"] = "/srv/tenant-a/"

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{descriptor}, "/work")
		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}

		want := filepath.Join("/srv", "tenant-a", "settings.json")
		if got[0].Locations[0].Path != want {
			t.Errorf("settings path = %q, want %q", got[0].Locations[0].Path, want)
		}
	})

	t.Run("a root that is a separator yields a clean path", func(t *testing.T) {
		env := newFakeEnv(home)
		env.env["CLAUDE_CONFIG_DIR"] = "/"

		svc := agents.NewDetectService(env, fakeManifest{}, []agents.Descriptor{descriptor}, "/work")
		got, err := svc.DetectInstalledAgents(context.Background(), nil)
		if err != nil {
			t.Fatalf("DetectInstalledAgents: %v", err)
		}

		want := "/settings.json"
		if got[0].Locations[0].Path != want {
			t.Errorf("settings path = %q, want %q", got[0].Locations[0].Path, want)
		}
	})
}
