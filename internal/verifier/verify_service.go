package verifier

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/project"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

var _ Resolver = (*VerifyService)(nil)

// frontendScriptWhitelist contains the script names that are safe to propose
// as verification steps. Only scripts whose key matches one of these names
// are included; all others are ignored.
var frontendScriptWhitelist = map[string]bool{
	"lint":      true,
	"typecheck": true,
	"tsc":       true,
	"test":      true,
	"build":     true,
}

// frontendScriptOrder defines the order in which whitelisted scripts appear
// in the output. Scripts not in this list are appended at the end.
var frontendScriptOrder = []string{"lint", "typecheck", "tsc", "test", "build"}

// VerifyService resolves verification commands from active profiles.
type VerifyService struct{}

// NewVerifyService returns a Service that implements Resolver.
func NewVerifyService() *VerifyService { return &VerifyService{} }

// Resolve returns the verification steps for the given profiles.
//
// For backend-go profiles the commands come directly from the profile YAML.
// For frontend profiles the commands are auto-detected from package.json
// scripts and the package manager lockfile. If package.json is missing or
// has no matching scripts, the profile's verify commands are used as fallback.
func (s *VerifyService) Resolve(_ context.Context, profiles []orchestration.Profile, _ *project.Inspection, workspaceDir string) ([]VerifyStep, error) {
	if len(profiles) == 0 {
		return nil, fmt.Errorf("verify: no profiles provided")
	}
	var out []VerifyStep
	for _, p := range profiles {
		steps, err := s.resolveProfile(p, workspaceDir)
		if err != nil {
			return nil, fmt.Errorf("verify: profile %q: %w", p.Name, err)
		}
		out = append(out, steps...)
	}
	return out, nil
}

// resolveProfile returns the verification steps for a single profile.
func (s *VerifyService) resolveProfile(p orchestration.Profile, workspaceDir string) ([]VerifyStep, error) {
	switch p.Name {
	case "backend-go":
		return s.resolveBackendGo(p), nil
	case "frontend":
		return s.resolveFrontend(p, workspaceDir)
	default:
		// Unknown profile: use the verify commands as declared, if any.
		if len(p.Verify) == 0 {
			return nil, fmt.Errorf("profile %q has no verify commands and is not a known profile type", p.Name)
		}
		return s.profileCommands(p), nil
	}
}

// resolveBackendGo returns the verify commands declared by the backend-go
// profile directly. No modification is needed.
func (s *VerifyService) resolveBackendGo(p orchestration.Profile) []VerifyStep {
	return s.profileCommands(p)
}

// resolveFrontend auto-detects verification commands from package.json
// scripts and the package manager lockfile. If package.json is missing or
// has no matching scripts, falls back to the profile's verify commands.
func (s *VerifyService) resolveFrontend(p orchestration.Profile, workspaceDir string) ([]VerifyStep, error) {
	pkgManager := detectPackageManager(workspaceDir)
	if pkgManager == "" {
		pkgManager = "npm" // default fallback
	}

	scripts := readPackageJSONScripts(workspaceDir)
	if len(scripts) == 0 {
		// No package.json or no scripts section: fall back to profile commands.
		return s.profileCommands(p), nil
	}

	// Build steps from whitelisted scripts that exist in package.json.
	var steps []VerifyStep
	for _, name := range frontendScriptOrder {
		cmd, ok := scripts[name]
		if !ok || strings.TrimSpace(cmd) == "" {
			continue
		}
		if !frontendScriptWhitelist[name] {
			continue
		}
		steps = append(steps, VerifyStep{
			Name:    name,
			Command: pkgManager + " run " + name,
			Args:    []string{pkgManager, "run", name},
		})
	}

	// If no whitelisted scripts were found, fall back to profile commands.
	if len(steps) == 0 {
		return s.profileCommands(p), nil
	}

	return steps, nil
}

// profileCommands converts the verify commands declared in a profile to
// VerifyStep slices.
func (s *VerifyService) profileCommands(p orchestration.Profile) []VerifyStep {
	steps := make([]VerifyStep, 0, len(p.Verify))
	for _, vc := range p.Verify {
		args := strings.Fields(vc.Command)
		steps = append(steps, VerifyStep{
			Name:    vc.Name,
			Command: vc.Command,
			Args:    args,
		})
	}
	return steps
}

// detectPackageManager inspects the workspace directory for lockfiles and
// returns the detected package manager name. Known lockfiles:
//
//	pnpm-lock.yaml → pnpm
//	package-lock.json → npm
//	yarn.lock → yarn
//	bun.lockb, bun.lock → bun
func detectPackageManager(dir string) string {
	lockfiles := []struct {
		name string
		pm   string
	}{
		{"pnpm-lock.yaml", "pnpm"},
		{"package-lock.json", "npm"},
		{"yarn.lock", "yarn"},
		{"bun.lockb", "bun"},
		{"bun.lock", "bun"},
	}
	for _, lf := range lockfiles {
		if _, err := os.Stat(filepath.Join(dir, lf.name)); err == nil {
			return lf.pm
		}
	}
	return ""
}

// readPackageJSONScripts reads the scripts section from package.json in the
// given directory. Returns nil if the file does not exist or cannot be parsed.
func readPackageJSONScripts(dir string) map[string]string {
	path := filepath.Join(dir, "package.json")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil
	}
	return doc.Scripts
}
