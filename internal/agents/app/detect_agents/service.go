package detect_agents

import (
	"context"
	"fmt"
	"strings"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// Service inspects the machine for the registered external agents.
type Service struct {
	env         Environment
	manifest    ManifestReader
	descriptors []agents.Descriptor
	projectDir  string
}

// NewService builds the detection service.
func NewService(env Environment, manifest ManifestReader, descriptors []agents.Descriptor, projectDir string) *Service {
	return &Service{
		env:         env,
		manifest:    manifest,
		descriptors: descriptors,
		projectDir:  projectDir,
	}
}

// DetectInstalledAgents inspects the selected agents, or every registered agent
// when no id is given. An unknown id is an error; a failing version command is not.
func (s *Service) DetectInstalledAgents(ctx context.Context, ids []agents.AgentID) ([]agents.Detection, error) {
	home, err := s.env.HomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}

	selected, err := s.selectDescriptors(ids)
	if err != nil {
		return nil, err
	}

	managed := map[agents.AgentID]bool{}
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

	out := make([]agents.Detection, 0, len(selected))
	for _, d := range selected {
		out = append(out, s.detectOne(ctx, d, home, managed, manifestErr))
	}
	return out, nil
}

// Detect is an alias for DetectInstalledAgents.
func (s *Service) Detect(ctx context.Context, ids []agents.AgentID) ([]agents.Detection, error) {
	return s.DetectInstalledAgents(ctx, ids)
}

func (s *Service) selectDescriptors(ids []agents.AgentID) ([]agents.Descriptor, error) {
	if len(ids) == 0 {
		return s.descriptors, nil
	}
	byID := make(map[agents.AgentID]agents.Descriptor, len(s.descriptors))
	for _, d := range s.descriptors {
		byID[d.ID] = d
	}
	out := make([]agents.Descriptor, 0, len(ids))
	for _, id := range ids {
		d, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown agent %q; supported agents: %s", id, s.supportedIDs())
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Service) supportedIDs() string {
	ids := make([]string, 0, len(s.descriptors))
	for _, d := range s.descriptors {
		ids = append(ids, string(d.ID))
	}
	return strings.Join(ids, ", ")
}

func (s *Service) detectOne(ctx context.Context, d agents.Descriptor, home string, managed map[agents.AgentID]bool, manifestErr error) agents.Detection {
	detection := agents.Detection{
		ID:          d.ID,
		DisplayName: d.DisplayName,
		Status:      agents.AgentStatusNotInstalled,
		Locations:   s.resolveLocations(d, home),
	}

	for _, binary := range d.Binaries {
		path, err := s.env.LookPath(binary)
		if err != nil || path == "" {
			continue
		}
		detection.Status = agents.AgentStatusInstalled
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

func (s *Service) resolveLocations(d agents.Descriptor, home string) []agents.ConfigLocation {
	envValue := ""
	if d.Root.EnvVar != "" {
		envValue = s.env.Env(d.Root.EnvVar)
	}
	resolved := agents.ResolveLocations(d, home, s.projectDir, envValue)

	out := make([]agents.ConfigLocation, 0, len(resolved))
	for _, loc := range resolved {
		item := agents.ConfigLocation{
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
