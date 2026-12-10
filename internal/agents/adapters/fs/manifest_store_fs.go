package fs

import (
	"context"
	"encoding/json"
	"errors"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
	"os"
	"path/filepath"
)

var _ detect_agents.ManifestReader = (*ManifestStoreFS)(nil)

// manifestRelPath is the location of the pandorx manifest, relative to the
// pandorx home directory.
const manifestRelPath = "agents/manifest.json"

// agents.Manifest reads and writes the pandorx-owned manifest that records which
// agents have had pandorx configuration applied to them, and what the person
// chose.
//
// The manifest lives outside every agent's own configuration file, so pandorx
// never writes a foreign key into a third-party format.
type ManifestStoreFS struct {
	// HomeDir overrides the home directory lookup. Empty means os.UserHomeDir.
	HomeDir string
}

// NewManifestStoreFS builds the manifest reader.
func NewManifestStoreFS() *ManifestStoreFS {
	return &ManifestStoreFS{}
}

// Path returns the path of the manifest of the machine.
func (m *ManifestStoreFS) Path() (string, error) {
	home := m.HomeDir
	if home == "" {
		resolved, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = resolved
	}
	return filepath.Join(home, ".pandorx", filepath.FromSlash(manifestRelPath)), nil
}

// Read reads the manifest of the machine.
//
// The second value says whether the manifest exists: a missing manifest is
// not an error, it means that nothing was chosen yet. A manifest that exists
// and cannot be read or parsed IS an error: the caller must not read the
// failure as "nothing is managed".
//
// The first version of the manifest was a map of agent ids to a boolean. It
// is still read: the agents it marks are the ones pandorx published to.
func (m *ManifestStoreFS) Read(_ context.Context) (agents.Manifest, bool, error) {
	path, err := m.Path()
	if err != nil {
		return agents.Manifest{}, false, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return agents.Manifest{}, false, nil
		}
		return agents.Manifest{}, true, err
	}

	var manifest agents.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return agents.Manifest{}, true, err
	}
	if manifest.Version < 2 {
		manifest = legacyManifest(data, manifest)
	}
	return manifest, true, nil
}

// Write writes the manifest of the machine.
//
// The write is atomic: the file is written next to the manifest and renamed
// over it, so a manifest that is half written is never read.
func (m *ManifestStoreFS) Write(_ context.Context, manifest agents.Manifest) error {
	path, err := m.Path()
	if err != nil {
		return err
	}
	if manifest.Version == 0 {
		manifest.Version = 2
	}
	payload, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".manifest-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// SaveTargets records the choice of the person in the manifest of the
// machine, keeping what is already published.
//
// It reads before it writes: the manifest holds two things —what the person
// chose and what pandorx published— and recording the first one must not
// erase the second.
func (m *ManifestStoreFS) SaveTargets(ctx context.Context, targets agents.ManifestTargets) error {
	manifest, _, err := m.Read(ctx)
	if err != nil {
		return err
	}
	manifest.Version = 2
	if targets.AgentMCPServers == nil {
		targets.AgentMCPServers = manifest.Global.Targets.AgentMCPServers
	}
	manifest.Global.Targets = targets
	return m.Write(ctx, manifest)
}

// LoadTargets reads the choice of the person recorded in the manifest. A
// missing manifest yields empty targets, which is not an error.
func (m *ManifestStoreFS) LoadTargets(ctx context.Context) (agents.ManifestTargets, error) {
	manifest, _, err := m.Read(ctx)
	if err != nil {
		return agents.ManifestTargets{}, err
	}
	return manifest.Global.Targets, nil
}

// ManagedAgents returns the managed flag per agent id. A missing manifest
// means no agent is managed, which is not an error. A manifest that exists
// but cannot be read or parsed IS an error: the caller must not read the
// failure as "nothing is managed".
func (m *ManifestStoreFS) ManagedAgents(ctx context.Context) (map[agents.AgentID]bool, error) {
	manifest, _, err := m.Read(ctx)
	if err != nil {
		return nil, err
	}

	out := make(map[agents.AgentID]bool, len(manifest.Global.Published))
	for id := range manifest.Global.Published {
		out[id] = true
	}
	return out, nil
}

// legacyManifest reads the first version of the manifest: a map of agent ids
// to a boolean, with no targets and no published records.
//
// The agents it marks are the ones pandorx published to, and they are read
// back as agents with an empty record: the version says that pandorx touched
// them and not what it wrote, because the first version did not know.
func legacyManifest(data []byte, manifest agents.Manifest) agents.Manifest {
	var legacy struct {
		Agents map[string]bool `json:"agents"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return manifest
	}

	manifest.Version = 2
	manifest.Global.Published = map[agents.AgentID]agents.PublishedAgent{}
	for id, managed := range legacy.Agents {
		if managed {
			manifest.Global.Published[agents.AgentID(id)] = agents.PublishedAgent{}
		}
	}
	return manifest
}
