package agents

import (
	"context"
	"fmt"
	"strings"
)

// Environment is the port used to inspect the host machine.
type Environment interface {
	// HomeDir returns the current user's home directory.
	HomeDir() (string, error)
	// LookPath resolves a binary name against PATH.
	LookPath(binary string) (string, error)
	// PathExists reports whether a path exists.
	PathExists(path string) (bool, error)
	// IsDir reports whether a path is a directory.
	IsDir(path string) (bool, error)
	// FileVersion runs the resolved binary with --version and returns the
	// first line of its output.
	FileVersion(ctx context.Context, binaryPath string) (string, error)
	// Env returns the value of an environment variable, or an empty string
	// when it is unset.
	Env(name string) string
}

// ManifestReader reports which agents pandorx already manages.
type ManifestReader interface {
	// ManagedAgents returns the managed flag per agent id.
	ManagedAgents(ctx context.Context) (map[AgentID]bool, error)
}

// DetectService inspects the machine for the registered external agents.
type DetectService struct {
	env         Environment
	manifest    ManifestReader
	descriptors []Descriptor
	projectDir  string
}

// NewDetectService builds the detection service.
func NewDetectService(env Environment, manifest ManifestReader, descriptors []Descriptor, projectDir string) *DetectService {
	return &DetectService{
		env:         env,
		manifest:    manifest,
		descriptors: descriptors,
		projectDir:  projectDir,
	}
}

// DetectInstalledAgents inspects the selected agents, or every registered agent
// when no id is given. An unknown id is an error; a failing version command is not.
func (s *DetectService) DetectInstalledAgents(ctx context.Context, ids []AgentID) ([]Detection, error) {
	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	selected, err := s.selectDescriptors(ids)
	if err != nil {
		return nil, err
	}

	managed := map[AgentID]bool{}
	var manifestErr error
	if s.manifest != nil {
		m, err := s.manifest.ManagedAgents(ctx)
		if err != nil {
			// A manifest that cannot be read leaves the managed state
			// unknown. Reporting "not managed" would be a false negative
			// about pandorx's own ownership, and a later apply step could
			// act on it.
			manifestErr = err
		} else {
			managed = m
		}
	}

	out := make([]Detection, 0, len(selected))
	for _, d := range selected {
		out = append(out, s.detectOne(ctx, d, home, managed, manifestErr))
	}
	return out, nil
}

// Detect is an alias for DetectInstalledAgents.
func (s *DetectService) Detect(ctx context.Context, ids []AgentID) ([]Detection, error) {
	return s.DetectInstalledAgents(ctx, ids)
}

func (s *DetectService) selectDescriptors(ids []AgentID) ([]Descriptor, error) {
	if len(ids) == 0 {
		return s.descriptors, nil
	}
	byID := make(map[AgentID]Descriptor, len(s.descriptors))
	for _, d := range s.descriptors {
		byID[d.ID] = d
	}
	out := make([]Descriptor, 0, len(ids))
	for _, id := range ids {
		d, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown agent %q; supported agents: %s", id, s.supportedIDs())
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *DetectService) supportedIDs() string {
	ids := make([]string, 0, len(s.descriptors))
	for _, d := range s.descriptors {
		ids = append(ids, string(d.ID))
	}
	return strings.Join(ids, ", ")
}

func (s *DetectService) detectOne(ctx context.Context, d Descriptor, home string, managed map[AgentID]bool, manifestErr error) Detection {
	detection := Detection{
		ID:          d.ID,
		DisplayName: d.DisplayName,
		Status:      AgentStatusNotInstalled,
		Locations:   s.resolveLocations(d, home),
	}

	for _, binary := range d.Binaries {
		path, err := s.env.LookPath(binary)
		if err != nil || path == "" {
			continue
		}
		detection.Status = AgentStatusInstalled
		detection.ExecutablePath = path
		version, err := s.env.FileVersion(ctx, path)
		if err != nil {
			detection.VersionError = err.Error()
		} else {
			detection.Version = version
		}
		break
	}

	if manifestErr != nil {
		// The managed state is unknown. Reporting false would be a false
		// negative about pandorx's own ownership, and a later apply step
		// could act on it.
		detection.ManifestError = manifestErr.Error()
	} else {
		managedValue := managed[d.ID]
		detection.Managed = &managedValue
		if managedValue {
			detection.ManagedNote = "pandorx has applied configuration to this agent"
		}
	}

	return detection
}

func (s *DetectService) resolveLocations(d Descriptor, home string) []ConfigLocation {
	envValue := ""
	if d.Root.EnvVar != "" {
		envValue = s.env.Env(d.Root.EnvVar)
	}
	resolved := ResolveLocations(d, home, s.projectDir, envValue)

	out := make([]ConfigLocation, 0, len(resolved))
	for _, loc := range resolved {
		item := ConfigLocation{
			Path:     loc.Path,
			Kind:     loc.Kind,
			Writable: loc.Writable,
			Purpose:  loc.Purpose,
		}
		exists, err := s.env.PathExists(item.Path)
		switch {
		case err != nil:
			// The path could not be inspected. It is unknown, not absent.
			item.ProbeError = err.Error()
		case exists:
			item.Exists = true
			isDir, dirErr := s.env.IsDir(item.Path)
			if dirErr != nil {
				item.ProbeError = dirErr.Error()
			} else {
				item.IsDir = isDir
			}
		}
		out = append(out, item)
	}
	return out
}
